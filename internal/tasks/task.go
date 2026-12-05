// Package tasks is skuld's domain: my tasks from the Notion data source, the local cache and
// state (focus, word handles, seen), writes with undo, and resolving task references.
package tasks

import (
	"sort"
	"strings"
	"time"

	"github.com/k1tesurfen/skuld/internal/handles"
	"github.com/k1tesurfen/skuld/internal/notion"
	"github.com/k1tesurfen/skuld/internal/schema"
)

// Person is a user referenced by a task.
type Person struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// Task is one row of the task data source, reduced to what skuld shows.
type Task struct {
	ID          string      `json:"id"`
	URL         string      `json:"url"`
	Title       string      `json:"title"`
	StatusID    string      `json:"status_id"`
	StatusName  string      `json:"status_name"`
	StatusColor string      `json:"status_color,omitempty"`
	Kind        schema.Kind `json:"kind"`
	Due         string      `json:"due,omitempty"` // "2026-12-12" or a timestamp
	DueEnd      string      `json:"due_end,omitempty"`
	PrioID      string      `json:"prio_id,omitempty"`
	PrioName    string      `json:"prio_name,omitempty"`
	Assignees   []Person    `json:"assignees,omitempty"`
	Leads       []Person    `json:"leads,omitempty"`
	Projects    []string    `json:"projects,omitempty"` // page IDs
	Figma       []string    `json:"figma,omitempty"`
	Drive       []string    `json:"drive,omitempty"`
	Created     time.Time   `json:"created"`
	CreatedBy   string      `json:"created_by,omitempty"` // user ID
	Edited      time.Time   `json:"edited"`
	EditedBy    string      `json:"edited_by,omitempty"` // user ID
}

// FromPage maps a page to a Task using the resolved schema.
func FromPage(s schema.Schema, p notion.Page) Task {
	t := Task{
		ID: p.ID, URL: p.URL, Title: strings.TrimSpace(p.Title()),
		Created: p.CreatedTime, CreatedBy: p.CreatedBy.ID,
		Edited: p.LastEditedTime, EditedBy: p.LastEditedBy.ID,
	}
	if v, _, ok := p.Prop(s.Status.ID); ok && v.Status != nil {
		t.StatusID, t.StatusName, t.StatusColor = v.Status.ID, notion.NoEmoji(v.Status.Name), v.Status.Color
		if o, ok := s.StatusByID(v.Status.ID); ok {
			t.Kind = o.Kind
		}
	}
	if v, _, ok := p.Prop(s.Due.ID); ok && s.Due.ID != "" && v.Date != nil {
		t.Due = v.Date.Start
		if v.Date.End != nil {
			t.DueEnd = *v.Date.End
		}
	}
	if v, _, ok := p.Prop(s.Prio.ID); ok && s.Prio.ID != "" && v.Select != nil {
		t.PrioID, t.PrioName = v.Select.ID, notion.NoEmoji(v.Select.Name)
	}
	people := func(id string) []Person {
		var out []Person
		if v, _, ok := p.Prop(id); ok && id != "" {
			for _, u := range v.People {
				out = append(out, Person{ID: u.ID, Name: u.Name})
			}
		}
		return out
	}
	rel := func(id string) []string {
		var out []string
		if v, _, ok := p.Prop(id); ok && id != "" {
			for _, r := range v.Relation {
				out = append(out, r.ID)
			}
		}
		return out
	}
	t.Assignees, t.Leads = people(s.Assignee.ID), people(s.Lead.ID)
	t.Projects, t.Figma, t.Drive = rel(s.Project.ID), rel(s.Figma.ID), rel(s.Drive.ID)
	return t
}

// Has reports whether the user is in people.
func Has(people []Person, id string) bool {
	for _, p := range people {
		if p.ID == id {
			return true
		}
	}
	return false
}

// Project is a page of the projects data source.
type Project struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Done  bool   `json:"done,omitempty"` // status in the Complete group
}

// View is everything the CLI and TUI show, assembled from cache and state without network.
type View struct {
	Schema   *schema.Schema
	Open     []Task // newest first
	Done     []Task // newest first; only loaded on request
	Projects map[string]Project
	Users    map[string]string
	Handles  handles.Map
	Focus    string
	Seen     map[string]bool
	OpenAt   time.Time
}

// Ordered returns the open tasks newest first with the focus task pinned on top.
func (v View) Ordered() []Task {
	out := make([]Task, 0, len(v.Open))
	for _, t := range v.Open {
		if t.ID == v.Focus {
			out = append([]Task{t}, out...)
		} else {
			out = append(out, t)
		}
	}
	return out
}

// Find returns a task (open or done) by page ID.
func (v View) Find(id string) (Task, bool) {
	for _, l := range [][]Task{v.Open, v.Done} {
		for _, t := range l {
			if t.ID == id {
				return t, true
			}
		}
	}
	return Task{}, false
}

// FocusTask returns the focus task if it is set and open.
func (v View) FocusTask() (Task, bool) {
	if v.Focus == "" {
		return Task{}, false
	}
	for _, t := range v.Open {
		if t.ID == v.Focus {
			return t, true
		}
	}
	return Task{}, false
}

// ProjectNames returns the titles of a task's projects ("…" while unknown).
func (v View) ProjectNames(t Task) []string {
	var out []string
	for _, id := range t.Projects {
		if p, ok := v.Projects[id]; ok && p.Title != "" {
			out = append(out, p.Title)
		} else {
			out = append(out, "…")
		}
	}
	return out
}

// UserName returns a user's name ("someone" if unknown).
func (v View) UserName(id string) string {
	if n := v.Users[id]; n != "" {
		return n
	}
	return "someone"
}

// EditedByPerson reports whether a person (not a bot, e.g. skuld's own token) made the last
// edit. Only people are harvested into Users.
func (v View) EditedByPerson(t Task) bool { return v.Users[t.EditedBy] != "" }

// Names returns the names of people, comma-separated.
func Names(people []Person) string {
	var out []string
	for _, p := range people {
		n := p.Name
		if n == "" {
			n = "someone"
		}
		out = append(out, n)
	}
	return strings.Join(out, ", ")
}

// IsNew reports whether the task has a "new" dot (the TUI cursor has never been on it).
func (v View) IsNew(id string) bool { return !v.Seen[id] }

// SortedProjects returns the projects that are not done, by title.
func (v View) SortedProjects() []Project {
	var out []Project
	for _, p := range v.Projects {
		if !p.Done && p.Title != "" {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	return out
}

// SortedUsers returns the known users (ID, name) by name.
func (v View) SortedUsers() []Person {
	var out []Person
	for id, n := range v.Users {
		if n != "" {
			out = append(out, Person{ID: id, Name: n})
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}
