// Package schema resolves the config mapping (property and option IDs) against the live data
// source schema: property names, status options with their groups, Prio options.
package schema

import (
	"fmt"
	"sort"
	"strings"

	"github.com/k1tesurfen/skuld/internal/config"
	"github.com/k1tesurfen/skuld/internal/notion"
)

// Kind is the status group of an option.
type Kind int

const (
	KindTodo     Kind = iota // "To-do"
	KindProgress             // "In progress"
	KindDone                 // "Complete"
)

// StatusOption is a status option with its group.
type StatusOption struct {
	notion.Option
	Kind  Kind   `json:"kind"`
	Group string `json:"group"`
}

// Prop is a resolved property.
type Prop struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

// Schema is the resolved mapping of skuld's fields to the data source.
type Schema struct {
	DataSourceID string          `json:"data_source_id"`
	Name         string          `json:"name"`
	Title        Prop            `json:"title"`
	Status       Prop            `json:"status"`
	Assignee     Prop            `json:"assignee"`
	Lead         Prop            `json:"lead,omitzero"`
	Due          Prop            `json:"due,omitzero"`
	Prio         Prop            `json:"prio,omitzero"`
	Project      Prop            `json:"project,omitzero"`
	Figma        Prop            `json:"figma,omitzero"`
	Drive        Prop            `json:"drive,omitzero"`
	Statuses     []StatusOption  `json:"statuses"`
	Prios        []notion.Option `json:"prios,omitempty"`
	// ProjectsDS is the data source the project relation points to.
	ProjectsDS string `json:"projects_ds,omitempty"`
	DefaultNew string `json:"default_new"`
	Done       string `json:"done"`
}

// Resolve checks cfg against ds and resolves names and options.
func Resolve(cfg config.Config, ds notion.DataSource) (Schema, error) {
	byID := map[string]notion.PropertySchema{}
	for name, p := range ds.Properties {
		p.Name = name
		byID[p.ID] = p
	}
	s := Schema{DataSourceID: ds.ID, Name: ds.Name()}
	var errs []string
	get := func(role, id, typ string, required bool) Prop {
		if id == "" {
			if required {
				errs = append(errs, fmt.Sprintf("properties.%s is not set", role))
			}
			return Prop{}
		}
		p, ok := byID[id]
		switch {
		case !ok:
			errs = append(errs, fmt.Sprintf("properties.%s = %q: no such property in %q", role, id, s.Name))
			return Prop{}
		case p.Type != typ:
			errs = append(errs, fmt.Sprintf("properties.%s = %q (%s) is a %s property, want %s", role, id, p.Name, p.Type, typ))
			return Prop{}
		}
		return Prop{ID: p.ID, Name: p.Name, Type: p.Type}
	}
	pc := cfg.Properties
	s.Title = get("title", pc.Title, "title", true)
	s.Status = get("status", pc.Status, "status", true)
	s.Assignee = get("assignee", pc.Assignee, "people", true)
	s.Lead = get("lead", pc.Lead, "people", false)
	s.Due = get("due", pc.Due, "date", false)
	s.Prio = get("prio", pc.Prio, "select", false)
	s.Project = get("project", pc.Project, "relation", false)
	s.Figma = get("figma", pc.Figma, "relation", false)
	s.Drive = get("drive", pc.Drive, "relation", false)

	if st := byID[s.Status.ID]; st.Status != nil {
		s.Statuses = statusOptions(st)
	}
	if p := byID[s.Prio.ID]; p.Select != nil {
		s.Prios = p.Select.Options
	}
	if p := byID[s.Project.ID]; p.Relation != nil {
		s.ProjectsDS = p.Relation.DataSourceID
	}
	s.DefaultNew, s.Done = cfg.Status.DefaultNew, cfg.Status.Done
	if s.Status.ID != "" {
		if o, ok := s.StatusByID(s.Done); !ok || o.Kind != KindDone {
			errs = append(errs, fmt.Sprintf("status.done = %q is not an option of the Complete group", s.Done))
		}
		if _, ok := s.StatusByID(s.DefaultNew); !ok {
			errs = append(errs, fmt.Sprintf("status.default_new = %q is not a status option", s.DefaultNew))
		}
	}
	if len(errs) > 0 {
		sort.Strings(errs)
		return s, fmt.Errorf("the config doesn't match the Notion data source (run `skuld login` again):\n  %s", strings.Join(errs, "\n  "))
	}
	return s, nil
}

// statusOptions lists the options in group order (To-do, In progress, Complete). Notion always
// has these three groups in this order; the group's position decides the kind.
func statusOptions(p notion.PropertySchema) []StatusOption {
	opts := map[string]notion.Option{}
	for _, o := range p.Status.Options {
		opts[o.ID] = o
	}
	var out []StatusOption
	seen := map[string]bool{}
	for i, g := range p.Status.Groups {
		kind := Kind(min(i, int(KindDone)))
		switch strings.ToLower(g.Name) {
		case "to-do", "to do":
			kind = KindTodo
		case "in progress":
			kind = KindProgress
		case "complete":
			kind = KindDone
		}
		for _, id := range g.OptionIDs {
			if o, ok := opts[id]; ok && !seen[id] {
				out = append(out, StatusOption{Option: o, Kind: kind, Group: g.Name})
				seen[id] = true
			}
		}
	}
	for _, o := range p.Status.Options { // options without a group: treat as To-do
		if !seen[o.ID] {
			out = append(out, StatusOption{Option: o, Kind: KindTodo, Group: "To-do"})
		}
	}
	return out
}

// StatusByID returns the status option with the given ID.
func (s Schema) StatusByID(id string) (StatusOption, bool) {
	for _, o := range s.Statuses {
		if o.ID == id {
			return o, true
		}
	}
	return StatusOption{}, false
}

// CompleteIDs returns the option IDs of the Complete group.
func (s Schema) CompleteIDs() []string {
	var ids []string
	for _, o := range s.Statuses {
		if o.Kind == KindDone {
			ids = append(ids, o.ID)
		}
	}
	return ids
}

// MyTasksFilter is the query filter for "assigned to me" and, unless withDone, "not Complete".
// The API has no status-group filter, so "not Complete" is an AND over the Complete options
// (by name: the status filter compares option names).
func (s Schema) MyTasksFilter(me string, withDone bool) any {
	and := []any{map[string]any{"property": s.Assignee.ID, "people": map[string]any{"contains": me}}}
	if !withDone {
		for _, o := range s.Statuses {
			if o.Kind == KindDone {
				and = append(and, map[string]any{"property": s.Status.ID, "status": map[string]any{"does_not_equal": o.Name}})
			}
		}
	}
	return map[string]any{"and": and}
}

// NewestFirst is the sort used everywhere: page creation time, descending.
func NewestFirst() []any {
	return []any{map[string]any{"timestamp": "created_time", "direction": "descending"}}
}
