package tasks

import (
	"fmt"
	"strings"

	"github.com/sahilm/fuzzy"

	"github.com/k1tesurfen/skuld/internal/notion"
)

// Match is the result of resolving a task reference: either one task (ID set; Task filled if it
// is cached) or several candidates for a picker.
type Match struct {
	ID         string
	Task       *Task
	Candidates []Task
}

// Resolve finds the task a CLI reference means: a word handle (exact), else a page URL or ID,
// else a fuzzy title match over my open tasks (unique → that task; several → candidates).
func (v View) Resolve(ref string) (Match, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return Match{}, fmt.Errorf("no task given")
	}
	if id, ok := v.Handles.Lookup(ref); ok {
		m := Match{ID: id}
		if t, ok := v.Find(id); ok {
			m.Task = &t
		}
		return m, nil
	}
	if id, ok := notion.ParseID(ref); ok {
		m := Match{ID: id}
		if t, ok := v.Find(id); ok {
			m.Task = &t
		}
		return m, nil
	}
	c := v.Search(ref, v.Open)
	switch len(c) {
	case 0:
		return Match{}, fmt.Errorf("no open task matches %q", ref)
	case 1:
		return Match{ID: c[0].ID, Task: &c[0]}, nil
	}
	return Match{Candidates: c}, nil
}

// Search filters tasks by query: all words as case-insensitive substrings of word handle, title
// and project names first; if that finds nothing, a fuzzy match on the same text, best first.
func (v View) Search(query string, ts []Task) []Task {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return ts
	}
	hay := make([]string, len(ts))
	for i, t := range ts {
		hay[i] = strings.ToLower(v.Handles.Word(t.ID) + " " + t.Title + " " + strings.Join(v.ProjectNames(t), " "))
	}
	var out []Task
	for i, t := range ts {
		all := true
		for _, w := range strings.Fields(q) {
			if !strings.Contains(hay[i], w) {
				all = false
				break
			}
		}
		if all {
			out = append(out, t)
		}
	}
	if len(out) > 0 {
		return out
	}
	for _, m := range fuzzy.Find(q, hay) {
		out = append(out, ts[m.Index])
	}
	return out
}
