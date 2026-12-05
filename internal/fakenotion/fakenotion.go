// Package fakenotion is an in-memory Notion API for tests. It implements the endpoints skuld
// uses and mimics what the phase 0 spike observed on the real API: URL-encoded property IDs,
// status filters by option name, created_time sorting, cursor pagination, PATs that can't list
// users. Fixtures are anonymised; nothing here touches a real workspace.
package fakenotion

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/k1tesurfen/skuld/internal/config"
	"github.com/k1tesurfen/skuld/internal/notion"
)

// Fixed IDs of the fixture.
const (
	TasksDS    = "11111111-1111-4111-8111-111111111111"
	TasksDB    = "22222222-2222-4222-8222-222222222222"
	ProjectsDS = "33333333-3333-4333-8333-333333333333"
	BotID      = "44444444-4444-4444-8444-444444444444"
	Me         = "55555555-5555-4555-8555-555555555555"
	Alex       = "66666666-6666-4666-8666-666666666666"
	Sam        = "77777777-7777-4777-8777-777777777777"

	PropStatus   = "_nFZ"
	PropAssignee = "MW}A"
	PropLead     = "d4b1b253-0000-4000-8000-000000000001"
	PropDue      = "haHH"
	PropPrio     = "fWWt"
	PropProject  = "VbY?"
	PropDone     = "f>^b"

	OptTentative = "XaM{"
	OptOpen      = "5437f24e-0000-4000-8000-000000000001"
	OptWorking   = "mPSR"
	OptFeedback  = "be9f6f7e-0000-4000-8000-000000000002"
	OptReview    = `\e|D`
	OptDone      = "76afcd23-0000-4000-8000-000000000003"
	OptQuick     = "bb91c6d5-0000-4000-8000-000000000004"
	OptLater     = "O=nm"
)

// Config returns a skuld config mapped to the fixture.
func Config() config.Config {
	c := config.Default()
	c.Notion = config.Notion{DataSourceID: TasksDS, Me: Me}
	c.Properties = config.Properties{Title: "title", Status: PropStatus, Assignee: PropAssignee, Lead: PropLead,
		Due: PropDue, Prio: PropPrio, Project: PropProject}
	c.Status = config.Status{DefaultNew: OptOpen, Done: OptDone}
	return c
}

// Server is a fake Notion API.
type Server struct {
	URL string

	mu       sync.Mutex
	seq      int
	sources  map[string]notion.DataSource
	pages    map[string]*page
	children map[string][]notion.Block // parent ID → children (with their own children in this map)
	users    map[string]notion.User
	Requests []string // "METHOD /path" log

	// Now is the fake's clock; defaults to a fixed time.
	Now func() time.Time
	// Fail, if set, can answer a request with an error status instead (0 = handle normally).
	Fail func(r *http.Request) int
}

type page struct {
	notion.Page
	source string
}

// New starts a fake with the task and project schemas and three users (me, Alex, Sam).
func New(t testing.TB) *Server {
	s := &Server{
		sources:  map[string]notion.DataSource{},
		pages:    map[string]*page{},
		children: map[string][]notion.Block{},
		users:    map[string]notion.User{},
		Now:      func() time.Time { return time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC) },
	}
	for id, name := range map[string]string{Me: "Mia Muster", Alex: "Alex Example", Sam: "Sam Sample"} {
		s.users[id] = notion.User{Object: "user", ID: id, Name: name, Type: "person"}
	}
	s.sources[TasksDS] = tasksSchema()
	s.sources[ProjectsDS] = projectsSchema()
	srv := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(srv.Close)
	s.URL = srv.URL + "/v1"
	return s
}

// Client returns a notion client talking to the fake.
func (s *Server) Client() *notion.Client {
	return notion.New("test-token", notion.WithBaseURL(s.URL), notion.WithoutWaits())
}

func tasksSchema() notion.DataSource {
	opt := func(id, name, color string) notion.Option { return notion.Option{ID: id, Name: name, Color: color} }
	status := notion.PropertySchema{ID: PropStatus, Type: "status"}
	status.Status = &struct {
		Options       []notion.Option `json:"options"`
		Groups        []notion.Group  `json:"groups"`
		DefaultOption string          `json:"default_option,omitempty"`
	}{
		Options: []notion.Option{
			opt(OptTentative, "vorläufig ✋🏻", "gray"), opt(OptOpen, "Offen ‼️", "pink"),
			opt(OptWorking, "In Arbeit 💪🏻", "green"), opt(OptFeedback, "Feedback warten 🫷🏻", "yellow"),
			opt(OptReview, "Review intern 👀", "orange"), opt(OptDone, "Erledigt ✔️", "default"),
		},
		Groups: []notion.Group{
			{ID: "g1", Name: "To-do", Color: "gray", OptionIDs: []string{OptTentative, OptOpen}},
			{ID: "g2", Name: "In progress", Color: "blue", OptionIDs: []string{OptWorking, OptFeedback, OptReview}},
			{ID: "g3", Name: "Complete", Color: "green", OptionIDs: []string{OptDone}},
		},
		DefaultOption: "Offen ‼️",
	}
	prio := notion.PropertySchema{ID: PropPrio, Type: "select"}
	prio.Select = &struct {
		Options []notion.Option `json:"options"`
	}{Options: []notion.Option{opt(OptQuick, "schnell ⚡", "pink"), opt(OptLater, "wenn ich Zeit habe 😮‍💨", "gray")}}
	project := notion.PropertySchema{ID: PropProject, Type: "relation"}
	project.Relation = &struct {
		DataSourceID string `json:"data_source_id"`
		DatabaseID   string `json:"database_id"`
	}{DataSourceID: ProjectsDS}
	return notion.DataSource{
		ID:    TasksDS,
		Title: []notion.RichText{{Type: "text", PlainText: "Aufgaben"}},
		Properties: map[string]notion.PropertySchema{
			"Aufgabe":                {ID: "title", Type: "title"},
			"Status":                 status,
			"zuständig":              {ID: PropAssignee, Type: "people"},
			"Projektleitung":         {ID: PropLead, Type: "people"},
			"erledigen bis":          {ID: PropDue, Type: "date"},
			"Prio":                   prio,
			"Kunde / Projekt":        project,
			"Done?":                  {ID: PropDone, Type: "checkbox"},
			"geändert":               {ID: "OguQ", Type: "last_edited_time"},
			"Zuletzt bearbeitet von": {ID: "XNwu", Type: "last_edited_by"},
		},
	}
}

func projectsSchema() notion.DataSource {
	status := notion.PropertySchema{ID: "n{NK", Type: "status"}
	status.Status = &struct {
		Options       []notion.Option `json:"options"`
		Groups        []notion.Group  `json:"groups"`
		DefaultOption string          `json:"default_option,omitempty"`
	}{
		Options: []notion.Option{{ID: "pa", Name: "Aktiv"}, {ID: "pp", Name: "Pausiert"}, {ID: "pd", Name: "Erledigt"}},
		Groups: []notion.Group{
			{Name: "To-do", OptionIDs: []string{"pp"}}, {Name: "In progress", OptionIDs: []string{"pa"}},
			{Name: "Complete", OptionIDs: []string{"pd"}},
		},
	}
	return notion.DataSource{
		ID:    ProjectsDS,
		Title: []notion.RichText{{Type: "text", PlainText: "Projekte"}},
		Properties: map[string]notion.PropertySchema{
			"Projektname": {ID: "title", Type: "title"},
			"Status":      status,
		},
	}
}

func (s *Server) newID() string {
	s.seq++
	return fmt.Sprintf("%08x-0000-4000-8000-%012x", s.seq, s.seq)
}

func rich(text string) []notion.RichText {
	return []notion.RichText{{Type: "text", PlainText: text, Text: &notion.TextContent{Content: text}}}
}

// Task describes a fixture task.
type Task struct {
	Title     string
	Status    string // option ID; default OptOpen
	Assignees []string
	Leads     []string
	Due       string
	Prio      string // option ID
	Projects  []string
	Created   time.Time // default: Now
	CreatedBy string
}

// AddTask adds a task page and returns its ID.
func (s *Server) AddTask(t Task) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.newID()
	if t.Created.IsZero() {
		t.Created = s.Now()
	}
	if t.Status == "" {
		t.Status = OptOpen
	}
	if t.CreatedBy == "" {
		t.CreatedBy = Alex
	}
	p := &page{source: TasksDS, Page: notion.Page{
		Object: "page", ID: id, URL: "https://app.notion.com/p/" + strings.ReplaceAll(id, "-", ""),
		CreatedTime: t.Created, LastEditedTime: t.Created,
		CreatedBy: notion.User{Object: "user", ID: t.CreatedBy}, LastEditedBy: notion.User{Object: "user", ID: t.CreatedBy},
		Properties: map[string]notion.PropertyValue{},
	}}
	ds := s.sources[TasksDS]
	set := func(prop string, raw any) {
		name, ps := propByID(ds, prop)
		v, err := s.convert(ps, raw)
		if err != nil {
			panic(err)
		}
		p.Properties[name] = v
	}
	set("title", map[string]any{"title": notion.TextInput(t.Title)})
	set(PropStatus, map[string]any{"status": map[string]any{"id": t.Status}})
	set(PropAssignee, map[string]any{"people": ids(t.Assignees)})
	set(PropLead, map[string]any{"people": ids(t.Leads)})
	if t.Due != "" {
		set(PropDue, map[string]any{"date": map[string]any{"start": t.Due}})
	} else {
		set(PropDue, map[string]any{"date": nil})
	}
	if t.Prio != "" {
		set(PropPrio, map[string]any{"select": map[string]any{"id": t.Prio}})
	} else {
		set(PropPrio, map[string]any{"select": nil})
	}
	set(PropProject, map[string]any{"relation": ids(t.Projects)})
	p.Properties["Done?"] = notion.PropertyValue{ID: PropDone, Type: "checkbox"}
	s.pages[id] = p
	return id
}

func ids(list []string) []any {
	out := []any{}
	for _, id := range list {
		out = append(out, map[string]any{"id": id})
	}
	return out
}

// AddProject adds a page to the projects data source.
func (s *Server) AddProject(title string, done bool) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.newID()
	st := &notion.Option{ID: "pa", Name: "Aktiv"}
	if done {
		st = &notion.Option{ID: "pd", Name: "Erledigt"}
	}
	s.pages[id] = &page{source: ProjectsDS, Page: notion.Page{
		Object: "page", ID: id, CreatedTime: s.Now(), LastEditedTime: s.Now(),
		Properties: map[string]notion.PropertyValue{
			"Projektname": {ID: "title", Type: "title", Title: rich(title)},
			"Status":      {ID: "n{NK", Type: "status", Status: st},
		},
	}}
	return id
}

// AddBlocks appends blocks to a page or block. Block IDs are assigned if empty; children of the
// given blocks are stored as their children.
func (s *Server) AddBlocks(parent string, blocks ...notion.Block) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addBlocks(parent, blocks)
}

func (s *Server) addBlocks(parent string, blocks []notion.Block) []string {
	var out []string
	for _, b := range blocks {
		if b.ID == "" {
			b.ID = s.newID()
		}
		if b.LastEditedTime.IsZero() {
			b.LastEditedTime = s.Now()
		}
		kids := b.Children
		b.Children = nil
		b.HasChildren = len(kids) > 0
		s.children[parent] = append(s.children[parent], b)
		s.addBlocks(b.ID, kids)
		out = append(out, b.ID)
	}
	return out
}

// Page returns a stored page (for assertions).
func (s *Server) Page(id string) notion.Page {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.pages[id]; p != nil {
		return p.Page
	}
	return notion.Page{}
}

// Children returns the stored children of a page or block (for assertions).
func (s *Server) Children(id string) []notion.Block {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]notion.Block(nil), s.children[id]...)
}

// SetStatus changes a task's status directly (as if someone did it in Notion).
func (s *Server) SetStatus(id, option string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.pages[id]
	name, ps := propByID(s.sources[TasksDS], PropStatus)
	v, _ := s.convert(ps, map[string]any{"status": map[string]any{"id": option}})
	p.Properties[name] = v
	p.LastEditedTime = s.Now()
}

// Count returns how many logged requests end with suffix.
func (s *Server) Count(method, suffix string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, r := range s.Requests {
		if strings.HasPrefix(r, method+" ") && strings.HasSuffix(strings.SplitN(r, "?", 2)[0], suffix) {
			n++
		}
	}
	return n
}

// Writes returns the logged non-GET requests other than queries.
func (s *Server) Writes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, r := range s.Requests {
		if !strings.HasPrefix(r, "GET ") && !strings.HasSuffix(r, "/query") && !strings.Contains(r, "/query?") {
			out = append(out, r)
		}
	}
	return out
}

func propByID(ds notion.DataSource, id string) (string, notion.PropertySchema) {
	for name, p := range ds.Properties {
		if p.ID == id || name == id {
			p.Name = name
			return name, p
		}
	}
	return "", notion.PropertySchema{}
}

// ---- HTTP ----

type apiErr struct {
	status int
	code   string
	msg    string
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.Requests = append(s.Requests, r.Method+" "+strings.TrimPrefix(r.URL.RequestURI(), "/v1"))
	s.mu.Unlock()
	if s.Fail != nil {
		if code := s.Fail(r); code != 0 {
			writeJSON(w, code, map[string]any{"object": "error", "status": code, "code": "fake_failure", "message": "injected failure"})
			return
		}
	}
	if r.Header.Get("Authorization") != "Bearer test-token" {
		writeJSON(w, 401, map[string]any{"object": "error", "status": 401, "code": "unauthorized", "message": "API token is invalid."})
		return
	}
	if r.Header.Get("Notion-Version") != notion.Version {
		writeJSON(w, 400, map[string]any{"object": "error", "status": 400, "code": "missing_version", "message": "bad Notion-Version"})
		return
	}
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	defer s.mu.Unlock()
	out, e := s.route(r, body)
	if e != nil {
		writeJSON(w, e.status, map[string]any{"object": "error", "status": e.status, "code": e.code, "message": e.msg})
		return
	}
	writeJSON(w, 200, out)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func notFound(what string) *apiErr {
	return &apiErr{404, "object_not_found", "Could not find " + what + "."}
}

func invalid(msg string) *apiErr { return &apiErr{400, "validation_error", msg} }

func (s *Server) route(r *http.Request, body []byte) (any, *apiErr) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/v1"), "/"), "/")
	m := r.Method
	switch {
	case m == "GET" && len(parts) == 2 && parts[0] == "users" && parts[1] == "me":
		bot := notion.User{Object: "user", ID: BotID, Name: "skuld", Type: "bot", Bot: &notion.BotRef{}}
		me := s.users[Me]
		bot.Bot.Owner.Type = "user"
		bot.Bot.Owner.User = &me
		return bot, nil
	case m == "GET" && len(parts) == 1 && parts[0] == "users":
		return nil, &apiErr{400, "validation_error", "Personal access tokens cannot list users."}
	case m == "GET" && len(parts) == 2 && parts[0] == "data_sources":
		ds, ok := s.sources[parts[1]]
		if !ok {
			return nil, notFound("data source")
		}
		return encodeSchema(ds), nil
	case m == "GET" && len(parts) == 2 && parts[0] == "databases":
		if parts[1] != TasksDB {
			return nil, notFound("database")
		}
		return map[string]any{"object": "database", "id": TasksDB, "data_sources": []any{map[string]any{"id": TasksDS, "name": "Aufgaben"}}}, nil
	case m == "POST" && len(parts) == 3 && parts[0] == "data_sources" && parts[2] == "query":
		return s.query(parts[1], body)
	case m == "GET" && len(parts) == 2 && parts[0] == "pages":
		p := s.pages[parts[1]]
		if p == nil {
			return nil, notFound("page")
		}
		return encodePage(p.Page), nil
	case m == "PATCH" && len(parts) == 2 && parts[0] == "pages":
		return s.updatePage(parts[1], body)
	case m == "POST" && len(parts) == 1 && parts[0] == "pages":
		return s.createPage(body)
	case m == "GET" && len(parts) == 3 && parts[0] == "blocks" && parts[2] == "children":
		return s.listChildren(parts[1], r.URL.Query())
	case m == "PATCH" && len(parts) == 3 && parts[0] == "blocks" && parts[2] == "children":
		return s.appendChildren(parts[1], body)
	case m == "PATCH" && len(parts) == 2 && parts[0] == "blocks":
		return s.updateBlock(parts[1], body)
	}
	return nil, &apiErr{400, "invalid_request_url", "Invalid request URL."}
}

// encodeSchema re-encodes property IDs like the real API does.
func encodeSchema(ds notion.DataSource) any {
	data, _ := json.Marshal(ds)
	var m map[string]any
	json.Unmarshal(data, &m)
	m["object"] = "data_source"
	if props, ok := m["properties"].(map[string]any); ok {
		for _, p := range props {
			pm := p.(map[string]any)
			pm["id"] = url.PathEscape(pm["id"].(string))
		}
	}
	return m
}

func encodePage(p notion.Page) any {
	data, _ := json.Marshal(p)
	var m map[string]any
	json.Unmarshal(data, &m)
	if props, ok := m["properties"].(map[string]any); ok {
		for _, v := range props {
			pm := v.(map[string]any)
			pm["id"] = url.PathEscape(pm["id"].(string))
		}
	}
	return m
}

func (s *Server) query(source string, body []byte) (any, *apiErr) {
	ds, ok := s.sources[source]
	if !ok {
		return nil, notFound("data source")
	}
	var q struct {
		Filter      map[string]any   `json:"filter"`
		Sorts       []map[string]any `json:"sorts"`
		PageSize    int              `json:"page_size"`
		StartCursor string           `json:"start_cursor"`
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &q); err != nil {
			return nil, invalid("body is not JSON")
		}
	}
	var hits []*page
	for _, p := range s.pages {
		if p.source != source || p.InTrash {
			continue
		}
		ok, err := match(ds, p.Page, q.Filter)
		if err != nil {
			return nil, err
		}
		if ok {
			hits = append(hits, p)
		}
	}
	desc := true
	for _, srt := range q.Sorts {
		if srt["timestamp"] == "created_time" {
			desc = srt["direction"] == "descending"
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		a, b := hits[i].CreatedTime, hits[j].CreatedTime
		if a.Equal(b) {
			return hits[i].ID < hits[j].ID
		}
		return a.After(b) == desc
	})
	size := q.PageSize
	if size <= 0 || size > 100 {
		size = 100
	}
	start, _ := strconv.Atoi(q.StartCursor)
	end := min(start+size, len(hits))
	results := []any{}
	for _, p := range hits[min(start, len(hits)):end] {
		results = append(results, encodePage(p.Page))
	}
	out := map[string]any{"object": "list", "results": results, "has_more": end < len(hits), "next_cursor": nil}
	if end < len(hits) {
		out["next_cursor"] = strconv.Itoa(end)
	}
	return out, nil
}

// match evaluates the subset of filters skuld uses: and/or, people contains, status
// equals/does_not_equal (by option name), checkbox equals.
func match(ds notion.DataSource, p notion.Page, f map[string]any) (bool, *apiErr) {
	if len(f) == 0 {
		return true, nil
	}
	if and, ok := f["and"].([]any); ok {
		for _, x := range and {
			if ok, err := match(ds, p, x.(map[string]any)); err != nil || !ok {
				return false, err
			}
		}
		return true, nil
	}
	if or, ok := f["or"].([]any); ok {
		for _, x := range or {
			if ok, err := match(ds, p, x.(map[string]any)); err != nil || ok {
				return ok, err
			}
		}
		return false, nil
	}
	propRef, _ := f["property"].(string)
	name, ps := propByID(ds, propRef)
	if name == "" {
		return false, invalid("Could not find property with name or id: " + propRef)
	}
	v := p.Properties[name]
	switch {
	case f["people"] != nil:
		c := f["people"].(map[string]any)["contains"]
		for _, u := range v.People {
			if u.ID == c {
				return true, nil
			}
		}
		return false, nil
	case f["status"] != nil:
		if ps.Type != "status" {
			return false, invalid("status filter on a " + ps.Type + " property")
		}
		c := f["status"].(map[string]any)
		cur := ""
		if v.Status != nil {
			cur = v.Status.Name
		}
		if eq, ok := c["equals"].(string); ok {
			return cur == eq, nil
		}
		if ne, ok := c["does_not_equal"].(string); ok {
			return cur != ne, nil
		}
	}
	return false, invalid("unsupported filter in fake")
}

// convert turns a property input value into the stored output form.
func (s *Server) convert(ps notion.PropertySchema, raw any) (notion.PropertyValue, error) {
	data, _ := json.Marshal(raw) // normalise Go values to what decoded JSON looks like
	var in map[string]any
	json.Unmarshal(data, &in)
	v := notion.PropertyValue{ID: ps.ID, Type: ps.Type}
	val, present := in[ps.Type]
	if !present {
		return v, fmt.Errorf("%s is expected to be %s", ps.Name, ps.Type)
	}
	switch ps.Type {
	case "title", "rich_text":
		var rt []notion.RichText
		list, _ := val.([]any)
		for _, x := range list {
			c, _ := x.(map[string]any)["text"].(map[string]any)["content"].(string)
			rt = append(rt, rich(c)...)
		}
		if ps.Type == "title" {
			v.Title = rt
		} else {
			v.RichText = rt
		}
	case "status", "select":
		if val == nil {
			if ps.Type == "status" {
				return v, fmt.Errorf("status can't be empty")
			}
			return v, nil
		}
		ref := val.(map[string]any)
		var opts []notion.Option
		if ps.Status != nil {
			opts = ps.Status.Options
		}
		if ps.Select != nil {
			opts = ps.Select.Options
		}
		for _, o := range opts {
			if o.ID == ref["id"] || o.Name == ref["name"] {
				o := o
				if ps.Type == "status" {
					v.Status = &o
				} else {
					v.Select = &o
				}
				return v, nil
			}
		}
		return v, fmt.Errorf("invalid %s option %v", ps.Type, ref)
	case "people":
		for _, x := range val.([]any) {
			id := x.(map[string]any)["id"].(string)
			u, ok := s.users[id]
			if !ok {
				return v, fmt.Errorf("user %s not found", id)
			}
			v.People = append(v.People, u)
		}
	case "date":
		if val != nil {
			d := val.(map[string]any)
			v.Date = &notion.Date{Start: d["start"].(string)}
			if e, ok := d["end"].(string); ok {
				v.Date.End = &e
			}
		}
	case "relation":
		for _, x := range val.([]any) {
			v.Relation = append(v.Relation, notion.Ref{ID: x.(map[string]any)["id"].(string)})
		}
	default:
		return v, fmt.Errorf("property %s (%s) can't be written", ps.Name, ps.Type)
	}
	return v, nil
}

func (s *Server) setProps(p *page, props map[string]any) *apiErr {
	ds := s.sources[p.source]
	for key, raw := range props {
		name, ps := propByID(ds, key)
		if name == "" {
			return invalid(key + " is not a property that exists.")
		}
		v, err := s.convert(ps, raw)
		if err != nil {
			return invalid(err.Error())
		}
		p.Properties[name] = v
	}
	p.LastEditedTime = s.Now()
	p.LastEditedBy = notion.User{Object: "user", ID: BotID}
	return nil
}

func (s *Server) updatePage(id string, body []byte) (any, *apiErr) {
	p := s.pages[id]
	if p == nil {
		return nil, notFound("page")
	}
	var in struct {
		Properties map[string]any `json:"properties"`
		InTrash    *bool          `json:"in_trash"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, invalid("body is not JSON")
	}
	if in.InTrash != nil {
		p.InTrash = *in.InTrash
	}
	// Validate on a copy so a failing write changes nothing.
	cp := *p
	cp.Properties = map[string]notion.PropertyValue{}
	for k, v := range p.Properties {
		cp.Properties[k] = v
	}
	if e := s.setProps(&cp, in.Properties); e != nil {
		return nil, e
	}
	*p = cp
	return encodePage(p.Page), nil
}

func (s *Server) createPage(body []byte) (any, *apiErr) {
	var in struct {
		Parent struct {
			Type         string `json:"type"`
			DataSourceID string `json:"data_source_id"`
		} `json:"parent"`
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, invalid("body is not JSON")
	}
	if in.Parent.Type != "data_source_id" || s.sources[in.Parent.DataSourceID].ID == "" {
		return nil, invalid("parent must be an existing data_source_id")
	}
	id := s.newID()
	p := &page{source: in.Parent.DataSourceID, Page: notion.Page{
		Object: "page", ID: id, URL: "https://app.notion.com/p/" + strings.ReplaceAll(id, "-", ""),
		CreatedTime: s.Now(), CreatedBy: notion.User{Object: "user", ID: BotID},
		Properties: map[string]notion.PropertyValue{},
	}}
	ds := s.sources[p.source]
	// Defaults for all properties first, like Notion.
	for name, ps := range ds.Properties {
		v := notion.PropertyValue{ID: ps.ID, Type: ps.Type}
		if ps.Type == "status" && ps.Status != nil {
			for _, o := range ps.Status.Options {
				if o.Name == ps.Status.DefaultOption {
					o := o
					v.Status = &o
				}
			}
		}
		p.Properties[name] = v
	}
	if e := s.setProps(p, in.Properties); e != nil {
		return nil, e
	}
	s.pages[id] = p
	return encodePage(p.Page), nil
}

func (s *Server) listChildren(id string, q url.Values) (any, *apiErr) {
	if s.pages[id] == nil && s.findBlock(id) == nil {
		return nil, notFound("block")
	}
	all := s.children[id]
	size, _ := strconv.Atoi(q.Get("page_size"))
	if size <= 0 || size > 100 {
		size = 100
	}
	start, _ := strconv.Atoi(q.Get("start_cursor"))
	end := min(start+size, len(all))
	results := []any{}
	for _, b := range all[min(start, len(all)):end] {
		results = append(results, encodeBlock(b))
	}
	out := map[string]any{"object": "list", "results": results, "has_more": end < len(all), "next_cursor": nil}
	if end < len(all) {
		out["next_cursor"] = strconv.Itoa(end)
	}
	return out, nil
}

func encodeBlock(b notion.Block) any {
	data, _ := json.Marshal(b)
	var m map[string]any
	json.Unmarshal(data, &m)
	m[b.Type] = m["content"]
	delete(m, "content")
	delete(m, "children")
	m["object"] = "block"
	return m
}

func (s *Server) findBlock(id string) *notion.Block {
	for parent := range s.children {
		for i := range s.children[parent] {
			if s.children[parent][i].ID == id {
				return &s.children[parent][i]
			}
		}
	}
	return nil
}

func (s *Server) appendChildren(id string, body []byte) (any, *apiErr) {
	if s.pages[id] == nil && s.findBlock(id) == nil {
		return nil, notFound("block")
	}
	var in struct {
		Children []json.RawMessage `json:"children"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, invalid("body is not JSON")
	}
	if len(in.Children) > 100 {
		return nil, invalid("body.children.length should be ≤ 100")
	}
	var blocks []notion.Block
	for _, raw := range in.Children {
		var b notion.Block
		if err := json.Unmarshal(raw, &b); err != nil || b.Type == "" {
			return nil, invalid("invalid block")
		}
		// Input rich text has no plain_text: fill it in like the API.
		for i, rt := range b.Content.RichText {
			if rt.Text != nil {
				b.Content.RichText[i].PlainText = rt.Text.Content
			}
		}
		blocks = append(blocks, b)
	}
	newIDs := s.addBlocks(id, blocks)
	if p := s.pages[id]; p != nil {
		p.LastEditedTime = s.Now()
	}
	results := []any{}
	for _, nid := range newIDs {
		results = append(results, encodeBlock(*s.findBlock(nid)))
	}
	return map[string]any{"object": "list", "results": results}, nil
}

func (s *Server) updateBlock(id string, body []byte) (any, *apiErr) {
	b := s.findBlock(id)
	if b == nil {
		return nil, notFound("block")
	}
	var in map[string]json.RawMessage
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, invalid("body is not JSON")
	}
	raw, ok := in[b.Type]
	if !ok {
		return nil, invalid("block type mismatch")
	}
	var c struct {
		Checked *bool `json:"checked"`
	}
	json.Unmarshal(raw, &c)
	if c.Checked != nil {
		b.Content.Checked = *c.Checked
	}
	b.LastEditedTime = s.Now()
	return encodeBlock(*b), nil
}
