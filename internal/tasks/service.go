package tasks

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/k1tesurfen/skuld/internal/config"
	"github.com/k1tesurfen/skuld/internal/handles"
	"github.com/k1tesurfen/skuld/internal/notion"
	"github.com/k1tesurfen/skuld/internal/schema"
	"github.com/k1tesurfen/skuld/internal/store"
)

const (
	cacheVersion = 1
	// SchemaMaxAge is how long the resolved schema is reused before it is fetched again.
	SchemaMaxAge = time.Hour
	// projectsMaxAge is how long project names and harvested users are reused.
	projectsMaxAge = 6 * time.Hour
	// contentDepth is how deep nested blocks (toggles, nested lists) are loaded.
	contentDepth = 3
)

// Cache is cache.json: what was last loaded from Notion.
type Cache struct {
	Version    int                `json:"version"`
	Me         string             `json:"me"`
	Schema     *schema.Schema     `json:"schema,omitempty"`
	SchemaAt   time.Time          `json:"schema_at,omitzero"`
	Open       []Task             `json:"open,omitempty"`
	OpenAt     time.Time          `json:"open_at,omitzero"`
	Done       []Task             `json:"done,omitempty"`
	Projects   map[string]Project `json:"projects,omitempty"`
	ProjectsAt time.Time          `json:"projects_at,omitzero"`
	Users      map[string]string  `json:"users,omitempty"`
	Pages      map[string]Content `json:"pages,omitempty"`
}

// Content is the cached block tree of one page.
type Content struct {
	Edited time.Time      `json:"edited"`
	Blocks []notion.Block `json:"blocks"`
}

// Service gives the CLI, TUI and daemon access to my tasks.
type Service struct {
	Cfg   config.Config
	API   *notion.Client
	Store *store.Store
	Now   func() time.Time
}

// ErrNotLoggedIn means there is no config yet.
var ErrNotLoggedIn = errors.New("not set up yet — run `skuld login`")

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// loadCache reads cache.json; a cache of another data source, user or version is ignored.
func (s *Service) loadCache() Cache {
	var c Cache
	s.Store.LoadCache(&c)
	if !s.cacheValid(c) {
		return Cache{}
	}
	return c
}

func (s *Service) cacheValid(c Cache) bool {
	return c.Version == cacheVersion && c.Me == s.Cfg.Notion.Me &&
		(c.Schema == nil || c.Schema.DataSourceID == s.Cfg.Notion.DataSourceID)
}

// updateCache applies fn to the cache under the store lock.
func (s *Service) updateCache(fn func(c *Cache)) error {
	var c Cache
	return s.Store.UpdateCache(&c, func() error {
		if !s.cacheValid(c) {
			c = Cache{}
		}
		c.Version, c.Me = cacheVersion, s.Cfg.Notion.Me
		fn(&c)
		return nil
	})
}

// View assembles what to show from cache and state (no network).
func (s *Service) View() (View, error) {
	c := s.loadCache()
	st, err := s.Store.Load()
	if err != nil {
		return View{}, err
	}
	return View{
		Schema: c.Schema, Open: c.Open, Done: c.Done, Projects: c.Projects, Users: c.Users,
		Handles: st.Handles, Focus: st.Focus, Seen: st.Seen, OpenAt: c.OpenAt,
	}, nil
}

// Schema returns the resolved schema, fetching it if the cached one is older than maxAge.
func (s *Service) Schema(ctx context.Context, maxAge time.Duration) (schema.Schema, error) {
	if !s.Cfg.LoggedIn() {
		return schema.Schema{}, ErrNotLoggedIn
	}
	c := s.loadCache()
	if c.Schema != nil && s.now().Sub(c.SchemaAt) < maxAge {
		return *c.Schema, nil
	}
	ds, err := s.API.DataSource(ctx, s.Cfg.Notion.DataSourceID)
	if err != nil {
		return schema.Schema{}, err
	}
	sch, err := schema.Resolve(s.Cfg, ds)
	if err != nil {
		return sch, err
	}
	err = s.updateCache(func(c *Cache) { c.Schema, c.SchemaAt = &sch, s.now() })
	return sch, err
}

// Refresh loads my open tasks from Notion and updates cache and state (handles, focus). Project
// names and users are refreshed when stale or when a task points to an unknown project.
// forceSchema refetches the schema. It returns the fresh view.
func (s *Service) Refresh(ctx context.Context, forceSchema bool) (View, error) {
	maxAge := SchemaMaxAge
	if forceSchema {
		maxAge = 0
	}
	sch, err := s.Schema(ctx, maxAge)
	if err != nil {
		return View{}, err
	}
	pages, err := s.API.QueryAll(ctx, sch.DataSourceID, notion.Query{
		Filter: sch.MyTasksFilter(s.Cfg.Notion.Me, false),
		Sorts:  schema.NewestFirst(),
	})
	if err != nil {
		return View{}, err
	}
	open := make([]Task, 0, len(pages))
	for _, p := range pages {
		if t := FromPage(sch, p); t.Kind != schema.KindDone && !p.InTrash && !p.Archived {
			open = append(open, t)
		}
	}
	c := s.loadCache()
	users := harvest(c.Users, pages)
	projects, projectsAt := c.Projects, c.ProjectsAt
	if s.projectsStale(c, open) {
		if p, err := s.loadProjects(ctx, sch); err == nil {
			projects, projectsAt = p, s.now()
			// Also harvest names from the newest tasks of the whole data source (people pickers).
			if recent, err := s.API.QueryOnce(ctx, sch.DataSourceID, notion.Query{Sorts: schema.NewestFirst()}); err == nil {
				users = harvest(users, recent)
			}
		}
	}
	now := s.now()
	err = s.updateCache(func(c *Cache) {
		c.Open, c.OpenAt = open, now
		c.Users, c.Projects, c.ProjectsAt = users, projects, projectsAt
		// Drop content of pages that are neither open nor in the done list.
		keep := map[string]bool{}
		for _, t := range append(append([]Task{}, open...), c.Done...) {
			keep[t.ID] = true
		}
		for id := range c.Pages {
			if !keep[id] {
				delete(c.Pages, id)
			}
		}
	})
	if err != nil {
		return View{}, err
	}
	if err := s.syncState(open); err != nil {
		return View{}, err
	}
	return s.View()
}

// syncState updates word handles, clears a focus that left the open list and, on the very
// first load, marks all tasks as seen (no flood of "new" dots).
func (s *Service) syncState(open []Task) error {
	ids := make([]string, 0, len(open))
	for i := len(open) - 1; i >= 0; i-- { // oldest first
		ids = append(ids, open[i].ID)
	}
	return s.Store.Update(func(st *store.State) error {
		if st.Handles == nil {
			st.Handles = handles.Map{}
		}
		st.Handles.Sync(ids, s.now())
		if st.Focus != "" && !containsID(open, st.Focus) {
			st.Focus = ""
		}
		if st.Seen == nil {
			st.Seen = map[string]bool{}
		}
		if !st.SeenSeeded {
			for _, t := range open {
				st.Seen[t.ID] = true
			}
			st.SeenSeeded = true
		}
		for id := range st.Seen { // forget tasks that left the list
			if !containsID(open, id) {
				delete(st.Seen, id)
			}
		}
		return nil
	})
}

func containsID(ts []Task, id string) bool {
	for _, t := range ts {
		if t.ID == id {
			return true
		}
	}
	return false
}

func (s *Service) projectsStale(c Cache, open []Task) bool {
	if s.now().Sub(c.ProjectsAt) >= projectsMaxAge {
		return true
	}
	for _, t := range open {
		for _, id := range t.Projects {
			if _, ok := c.Projects[id]; !ok {
				return true
			}
		}
	}
	return false
}

// loadProjects reads all pages of the projects data source (title and status only).
func (s *Service) loadProjects(ctx context.Context, sch schema.Schema) (map[string]Project, error) {
	if sch.ProjectsDS == "" {
		return nil, errors.New("no project relation configured")
	}
	ds, err := s.API.DataSource(ctx, sch.ProjectsDS)
	if err != nil {
		return nil, err
	}
	var titleID, statusID string
	var done map[string]bool
	for _, p := range ds.Properties {
		switch {
		case p.Type == "title":
			titleID = p.ID
		case p.Type == "status" && statusID == "" && p.Status != nil:
			statusID = p.ID
			done = map[string]bool{}
			for i, g := range p.Status.Groups {
				if strings.EqualFold(g.Name, "complete") || (i == 2 && len(p.Status.Groups) == 3) {
					for _, id := range g.OptionIDs {
						done[id] = true
					}
				}
			}
		}
	}
	props := []string{titleID}
	if statusID != "" {
		props = append(props, statusID)
	}
	pages, err := s.API.QueryAll(ctx, sch.ProjectsDS, notion.Query{}, props...)
	if err != nil {
		return nil, err
	}
	out := map[string]Project{}
	for _, p := range pages {
		pr := Project{ID: p.ID, Title: strings.TrimSpace(p.Title())}
		if v, _, ok := p.Prop(statusID); ok && v.Status != nil {
			pr.Done = done[v.Status.ID]
		}
		out[p.ID] = pr
	}
	return out, nil
}

// harvest adds the names of all users mentioned in people properties (and named creators/
// editors) of pages to users.
func harvest(users map[string]string, pages []notion.Page) map[string]string {
	out := map[string]string{}
	for k, v := range users {
		out[k] = v
	}
	add := func(u notion.User) {
		if u.ID != "" && u.Name != "" && u.Type != "bot" {
			out[u.ID] = u.Name
		}
	}
	for _, p := range pages {
		add(p.CreatedBy)
		add(p.LastEditedBy)
		for _, v := range p.Properties {
			for _, u := range v.People {
				add(u)
			}
			if v.LastEditedBy != nil {
				add(*v.LastEditedBy)
			}
		}
	}
	return out
}

// LoadDone loads my Erledigt tasks (the 100 newest) into the cache.
func (s *Service) LoadDone(ctx context.Context) (View, error) {
	sch, err := s.Schema(ctx, SchemaMaxAge)
	if err != nil {
		return View{}, err
	}
	var or []any
	for _, o := range sch.Statuses {
		if o.Kind == schema.KindDone {
			or = append(or, map[string]any{"property": sch.Status.ID, "status": map[string]any{"equals": o.Name}})
		}
	}
	filter := map[string]any{"and": []any{
		map[string]any{"property": sch.Assignee.ID, "people": map[string]any{"contains": s.Cfg.Notion.Me}},
		map[string]any{"or": or},
	}}
	pages, err := s.API.QueryOnce(ctx, sch.DataSourceID, notion.Query{Filter: filter, Sorts: schema.NewestFirst(), PageSize: 100})
	if err != nil {
		return View{}, err
	}
	var done []Task
	for _, p := range pages {
		done = append(done, FromPage(sch, p))
	}
	if err := s.updateCache(func(c *Cache) { c.Done = done; c.Users = harvest(c.Users, pages) }); err != nil {
		return View{}, err
	}
	return s.View()
}

// CachedContent returns the cached blocks of a page if they are at least as new as edited.
func (s *Service) CachedContent(id string, edited time.Time) ([]notion.Block, bool) {
	c := s.loadCache()
	if ct, ok := c.Pages[id]; ok && !ct.Edited.Before(edited) {
		return ct.Blocks, true
	}
	return nil, false
}

// Content returns the blocks of a task page, from the cache when the page hasn't changed since.
func (s *Service) Content(ctx context.Context, t Task) ([]notion.Block, error) {
	if b, ok := s.CachedContent(t.ID, t.Edited); ok {
		return b, nil
	}
	return s.FetchContent(ctx, t)
}

// FetchContent loads the blocks of a task page from Notion and caches them.
func (s *Service) FetchContent(ctx context.Context, t Task) ([]notion.Block, error) {
	blocks, err := s.API.Tree(ctx, t.ID, contentDepth)
	if err != nil {
		return nil, err
	}
	edited := t.Edited
	for _, b := range flatten(blocks) {
		if b.LastEditedTime.After(edited) {
			edited = b.LastEditedTime
		}
	}
	err = s.updateCache(func(c *Cache) {
		if c.Pages == nil {
			c.Pages = map[string]Content{}
		}
		c.Pages[t.ID] = Content{Edited: edited, Blocks: blocks}
	})
	return blocks, err
}

func flatten(bs []notion.Block) []notion.Block {
	var out []notion.Block
	for _, b := range bs {
		out = append(out, b)
		out = append(out, flatten(b.Children)...)
	}
	return out
}

// Find returns a task by page ID: from the cache, or from Notion if it isn't cached.
func (s *Service) Find(ctx context.Context, id string) (Task, error) {
	v, err := s.View()
	if err != nil {
		return Task{}, err
	}
	if t, ok := v.Find(id); ok {
		return t, nil
	}
	sch, err := s.Schema(ctx, SchemaMaxAge)
	if err != nil {
		return Task{}, err
	}
	p, err := s.API.Page(ctx, id)
	if err != nil {
		return Task{}, err
	}
	if _, _, ok := p.Prop(sch.Status.ID); !ok {
		return Task{}, fmt.Errorf("page %s is not a task of %q", id, sch.Name)
	}
	return FromPage(sch, p), nil
}

// Fetch reads a task fresh from Notion and updates the cache with it.
func (s *Service) Fetch(ctx context.Context, id string) (Task, error) {
	sch, err := s.Schema(ctx, SchemaMaxAge)
	if err != nil {
		return Task{}, err
	}
	p, err := s.API.Page(ctx, id)
	if err != nil {
		return Task{}, err
	}
	if p.InTrash || p.Archived {
		return Task{}, fmt.Errorf("page %s is in the trash", id)
	}
	if _, _, ok := p.Prop(sch.Status.ID); !ok {
		return Task{}, fmt.Errorf("page %s is not a task of %q", id, sch.Name)
	}
	t := FromPage(sch, p)
	return t, s.store(t, p)
}
