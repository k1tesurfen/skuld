package tasks

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/k1tesurfen/skuld/internal/handles"
	"github.com/k1tesurfen/skuld/internal/notion"
	"github.com/k1tesurfen/skuld/internal/schema"
	"github.com/k1tesurfen/skuld/internal/store"
)

// Field is an editable property of a task.
type Field string

const (
	FieldStatus   Field = "status"
	FieldTitle    Field = "title"
	FieldProject  Field = "project"
	FieldAssignee Field = "assignee"
	FieldLead     Field = "lead"
	FieldDue      Field = "due"
	FieldPrio     Field = "prio"
)

// Undo restores one property of a task to its value before a write, or (Restore) brings a
// deleted task back from the trash.
type Undo struct {
	TaskID  string    `json:"task_id"`
	PropID  string    `json:"prop_id,omitempty"`
	Value   any       `json:"value,omitempty"`
	Restore bool      `json:"restore,omitempty"`
	Label   string    `json:"label"` // what was done, e.g. "Marked Erledigt"
	At      time.Time `json:"at"`
}

// UndoWindow is how long an undo is offered.
const UndoWindow = 10 * time.Second

func (s *Service) prop(sch schema.Schema, f Field) (schema.Prop, error) {
	p := map[Field]schema.Prop{
		FieldStatus: sch.Status, FieldTitle: sch.Title, FieldProject: sch.Project,
		FieldAssignee: sch.Assignee, FieldLead: sch.Lead, FieldDue: sch.Due, FieldPrio: sch.Prio,
	}[f]
	if p.ID == "" {
		return p, fmt.Errorf("%s is not mapped to a Notion property (see `skuld config`)", f)
	}
	return p, nil
}

// value returns the property input for field f of task t (used for undo).
func value(f Field, t Task) any {
	switch f {
	case FieldStatus:
		return map[string]any{"status": map[string]any{"id": t.StatusID}}
	case FieldTitle:
		return map[string]any{"title": notion.TextInput(t.Title)}
	case FieldProject:
		return relationValue(t.Projects)
	case FieldAssignee:
		return peopleValue(t.Assignees)
	case FieldLead:
		return peopleValue(t.Leads)
	case FieldDue:
		if t.Due == "" {
			return map[string]any{"date": nil}
		}
		d := map[string]any{"start": t.Due}
		if t.DueEnd != "" {
			d["end"] = t.DueEnd
		}
		return map[string]any{"date": d}
	case FieldPrio:
		if t.PrioID == "" {
			return map[string]any{"select": nil}
		}
		return map[string]any{"select": map[string]any{"id": t.PrioID}}
	}
	return nil
}

func relationValue(ids []string) any {
	rel := []map[string]any{}
	for _, id := range ids {
		rel = append(rel, map[string]any{"id": id})
	}
	return map[string]any{"relation": rel}
}

func peopleValue(ps []Person) any {
	people := []map[string]any{}
	for _, p := range ps {
		people = append(people, map[string]any{"id": p.ID})
	}
	return map[string]any{"people": people}
}

// Set writes one field of a task. The new value is given as the Task with that field changed
// (e.g. StatusID, Title, Projects…). It returns the updated task and the undo for the write.
func (s *Service) Set(ctx context.Context, old Task, f Field, changed Task, label string) (Task, Undo, error) {
	sch, err := s.Schema(ctx, SchemaMaxAge)
	if err != nil {
		return old, Undo{}, err
	}
	p, err := s.prop(sch, f)
	if err != nil {
		return old, Undo{}, err
	}
	if f == FieldTitle && strings.TrimSpace(changed.Title) == "" {
		return old, Undo{}, errors.New("the title can't be empty")
	}
	t, err := s.write(ctx, sch, old.ID, p.ID, value(f, changed))
	if err != nil {
		return old, Undo{}, err
	}
	return t, Undo{TaskID: old.ID, PropID: p.ID, Value: value(f, old), Label: label, At: s.now()}, nil
}

// SetStatus sets the status option (by ID).
func (s *Service) SetStatus(ctx context.Context, t Task, optionID string) (Task, Undo, error) {
	sch, err := s.Schema(ctx, SchemaMaxAge)
	if err != nil {
		return t, Undo{}, err
	}
	o, ok := sch.StatusByID(optionID)
	if !ok {
		return t, Undo{}, fmt.Errorf("unknown status option %q", optionID)
	}
	c := t
	c.StatusID = optionID
	label := "Status " + o.Label()
	if o.Kind == schema.KindDone {
		label = "Marked " + o.Label()
	}
	return s.Set(ctx, t, FieldStatus, c, label)
}

// MarkDone sets the configured done status.
func (s *Service) MarkDone(ctx context.Context, t Task) (Task, Undo, error) {
	return s.SetStatus(ctx, t, s.Cfg.Status.Done)
}

// ApplyUndo writes the old value back (or restores a deleted task).
func (s *Service) ApplyUndo(ctx context.Context, u Undo) (Task, error) {
	if u.Restore {
		return s.Restore(ctx, u.TaskID)
	}
	sch, err := s.Schema(ctx, SchemaMaxAge)
	if err != nil {
		return Task{}, err
	}
	return s.write(ctx, sch, u.TaskID, u.PropID, u.Value)
}

// Delete moves a task to Notion's trash (restorable there for 30 days, or with the returned
// undo) and drops it from the cache. Its word stays reserved for 14 days, so it still resolves.
func (s *Service) Delete(ctx context.Context, t Task) (Undo, error) {
	if _, err := s.API.SetTrash(ctx, t.ID, true); err != nil {
		return Undo{}, err
	}
	err := s.updateCache(func(c *Cache) {
		c.Open, c.Done = remove(c.Open, t.ID), remove(c.Done, t.ID)
		delete(c.Pages, t.ID)
	})
	if err != nil {
		return Undo{}, err
	}
	err = s.Store.Update(func(st *store.State) error {
		if st.Handles != nil {
			st.Handles.MarkGone(t.ID, s.now())
		}
		if st.Focus == t.ID {
			st.Focus = ""
		}
		return nil
	})
	return Undo{TaskID: t.ID, Restore: true, Label: "Deleted " + t.Title, At: s.now()}, err
}

// Restore brings a task back from the trash and into the cache.
func (s *Service) Restore(ctx context.Context, id string) (Task, error) {
	sch, err := s.Schema(ctx, SchemaMaxAge)
	if err != nil {
		return Task{}, err
	}
	p, err := s.API.SetTrash(ctx, id, false)
	if err != nil {
		return Task{}, err
	}
	t := FromPage(sch, p)
	return t, s.store(t, p)
}

// write PATCHes one property and updates cache and state with the returned page.
func (s *Service) write(ctx context.Context, sch schema.Schema, id, propID string, v any) (Task, error) {
	p, err := s.API.UpdatePage(ctx, id, map[string]any{propID: v})
	if err != nil {
		return Task{}, err
	}
	t := FromPage(sch, p)
	return t, s.store(t, p)
}

// store puts a written task into the cache: open tasks stay in (or move into) the open list in
// creation order, done tasks move to the done list. A done or no-longer-mine task loses focus.
func (s *Service) store(t Task, p notion.Page) error {
	mine := Has(t.Assignees, s.Cfg.Notion.Me)
	open := t.Kind != schema.KindDone && mine
	err := s.updateCache(func(c *Cache) {
		c.Users = harvest(c.Users, []notion.Page{p})
		c.Open = remove(c.Open, t.ID)
		c.Done = remove(c.Done, t.ID)
		switch {
		case open:
			c.Open = insertNewestFirst(c.Open, t)
		case t.Kind == schema.KindDone && mine:
			c.Done = insertNewestFirst(c.Done, t)
		}
	})
	if err != nil {
		return err
	}
	return s.Store.Update(func(st *store.State) error {
		if st.Handles == nil {
			st.Handles = handles.Map{}
		}
		if open {
			if st.Handles.Word(t.ID) == "" {
				var ids []string
				for id := range st.Handles {
					if st.Handles[id].Gone.IsZero() {
						ids = append(ids, id)
					}
				}
				st.Handles.Sync(append(ids, t.ID), s.now())
			} else {
				st.Handles[t.ID].Gone = time.Time{}
			}
			return nil
		}
		st.Handles.MarkGone(t.ID, s.now())
		if st.Focus == t.ID {
			st.Focus = ""
		}
		return nil
	})
}

func remove(ts []Task, id string) []Task {
	out := ts[:0:0]
	for _, t := range ts {
		if t.ID != id {
			out = append(out, t)
		}
	}
	return out
}

func insertNewestFirst(ts []Task, t Task) []Task {
	for i, x := range ts {
		if t.Created.After(x.Created) || (t.Created.Equal(x.Created) && t.ID < x.ID) {
			return append(ts[:i:i], append([]Task{t}, ts[i:]...)...)
		}
	}
	return append(ts, t)
}

// Create adds a task with only a title: default status, assigned to me, me as lead.
func (s *Service) Create(ctx context.Context, title string) (Task, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return Task{}, errors.New("the title can't be empty")
	}
	sch, err := s.Schema(ctx, SchemaMaxAge)
	if err != nil {
		return Task{}, err
	}
	props := map[string]any{
		sch.Title.ID:    map[string]any{"title": notion.TextInput(title)},
		sch.Status.ID:   map[string]any{"status": map[string]any{"id": sch.DefaultNew}},
		sch.Assignee.ID: map[string]any{"people": []map[string]any{{"id": s.Cfg.Notion.Me}}},
	}
	// Set the lead explicitly: left empty, Notion fills in the creator, which is the token's bot.
	if sch.Lead.ID != "" {
		props[sch.Lead.ID] = map[string]any{"people": []map[string]any{{"id": s.Cfg.Notion.Me}}}
	}
	p, err := s.API.CreatePage(ctx, sch.DataSourceID, props)
	if err != nil {
		return Task{}, err
	}
	t := FromPage(sch, p)
	if err := s.store(t, p); err != nil {
		return t, err
	}
	// I created it, so it's not "new" to me: no dot in the TUI, no notification from the watcher.
	return t, s.Store.Update(func(st *store.State) error {
		if st.Seen == nil {
			st.Seen = map[string]bool{}
		}
		st.Seen[t.ID] = true
		if st.Watcher.Known == nil {
			st.Watcher.Known = map[string]bool{}
		}
		st.Watcher.Known[t.ID] = true
		return nil
	})
}

// AppendNote appends text as paragraphs (one per non-empty line) to the end of the page.
func (s *Service) AppendNote(ctx context.Context, t Task, text string) error {
	var paras []string
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if l = strings.TrimRight(l, " \t"); strings.TrimSpace(l) != "" {
			paras = append(paras, l)
		}
	}
	if len(paras) == 0 {
		return errors.New("the note is empty")
	}
	for i := 0; i < len(paras); i += 100 { // the API takes at most 100 blocks per request
		if _, err := s.API.AppendParagraphs(ctx, t.ID, paras[i:min(i+100, len(paras))]); err != nil {
			return err
		}
	}
	return s.updateCache(func(c *Cache) { delete(c.Pages, t.ID) })
}

// SetToDo checks or unchecks a to-do block of a task page and updates the cached content.
func (s *Service) SetToDo(ctx context.Context, pageID, blockID string, checked bool) error {
	b, err := s.API.SetToDo(ctx, blockID, checked)
	if err != nil {
		return err
	}
	return s.updateCache(func(c *Cache) {
		ct, ok := c.Pages[pageID]
		if !ok {
			return
		}
		setChecked(ct.Blocks, blockID, b.Content.Checked)
		if b.LastEditedTime.After(ct.Edited) {
			ct.Edited = b.LastEditedTime
		}
		c.Pages[pageID] = ct
	})
}

func setChecked(bs []notion.Block, id string, checked bool) bool {
	for i := range bs {
		if bs[i].ID == id {
			bs[i].Content.Checked = checked
			return true
		}
		if setChecked(bs[i].Children, id, checked) {
			return true
		}
	}
	return false
}

// SetFocus sets the local focus task ("" clears it).
func (s *Service) SetFocus(id string) error {
	return s.Store.Update(func(st *store.State) error {
		st.Focus = id
		return nil
	})
}

// MarkSeen removes the "new" dot of a task.
func (s *Service) MarkSeen(id string) error {
	return s.Store.Update(func(st *store.State) error {
		if st.Seen == nil {
			st.Seen = map[string]bool{}
		}
		st.Seen[id] = true
		return nil
	})
}
