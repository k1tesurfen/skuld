// Package tui is the full-screen interface (`skuld` / `skuld ui`): one list of my tasks on the
// left, the selected task's info and page content on the right. It starts instantly from the
// cache and refreshes in the background. All Notion access goes through internal/tasks.
package tui

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/k1tesurfen/skuld/internal/blocks"
	"github.com/k1tesurfen/skuld/internal/notion"
	"github.com/k1tesurfen/skuld/internal/schema"
	"github.com/k1tesurfen/skuld/internal/tasks"
)

const autoRefresh = 2 * time.Minute

// tickEvery drives the undo bar timeout and the background refresh.
var tickEvery = time.Second

// debounceDelay is how long the cursor must rest on a task before its content loads.
var debounceDelay = 150 * time.Millisecond

// Run starts the TUI and blocks until the user quits.
func Run(ctx context.Context, svc *tasks.Service) error {
	_, err := tea.NewProgram(newModel(ctx, svc), tea.WithAltScreen(), tea.WithContext(ctx)).Run()
	if errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil {
		return nil
	}
	return err
}

type pane int

const (
	paneList pane = iota
	paneContent
)

type msgKind int

const (
	msgInfo msgKind = iota
	msgOK
	msgErr
)

// content is the loaded page content of one task.
type content struct {
	blocks  []notion.Block
	loaded  bool
	loading bool
	err     string
	// rendered doc, cached per width
	doc   *blocks.Doc
	docW  int
	docAt int // generation the doc was rendered for
	gen   int
}

type model struct {
	ctx    context.Context
	svc    *tasks.Service
	now    func() time.Time
	width  int
	height int

	view     tasks.View
	list     []tasks.Task
	cursor   int
	listOff  int
	selected string // page ID under the cursor

	focus     pane
	filter    textinput.Model
	filtering bool
	showDone  bool

	refreshing  bool
	refreshedAt time.Time
	lastAuto    time.Time
	offline     bool
	busy        int

	contents   map[string]*content
	debounce   int
	blockCur   int
	contentOff int

	undo      *tasks.Undo
	msg       string
	msgKind   msgKind
	msgAt     time.Time
	help      bool
	popup     popup
	notLogged bool
}

func newModel(ctx context.Context, svc *tasks.Service) *model {
	m := &model{ctx: ctx, svc: svc, now: time.Now, width: 100, height: 30, contents: map[string]*content{}}
	if svc.Now != nil {
		m.now = svc.Now
	}
	m.filter = newInput("", "filter")
	m.filter.Blur()
	if v, err := svc.View(); err == nil {
		m.view = v
		m.rebuild()
	}
	return m
}

// ---- messages ----

type tickMsg time.Time

type refreshedMsg struct {
	view tasks.View
	err  error
	done bool // the done list was (re)loaded too
}

type contentMsg struct {
	id     string
	blocks []notion.Block
	err    error
}

type debounceMsg struct {
	seq int
	id  string
}

// wroteMsg is the result of a write. undo is set for property writes.
type wroteMsg struct {
	text    string
	undo    *tasks.Undo
	err     error
	reload  string // page whose content to reload
	select_ string // page to select afterwards
	revert  func() // undoes an optimistic change outside m.view (run on error)
}

func tick() tea.Cmd {
	return tea.Tick(tickEvery, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(m.refresh(true), m.selectionChanged(), tick())
}

// refresh reloads my tasks (and the done list if shown) in the background.
func (m *model) refresh(forceSchema bool) tea.Cmd {
	if m.refreshing {
		return nil
	}
	m.refreshing = true
	m.lastAuto = m.now()
	withDone := m.showDone
	return func() tea.Msg {
		v, err := m.svc.Refresh(m.ctx, forceSchema)
		if err == nil && withDone {
			v, err = m.svc.LoadDone(m.ctx)
		}
		return refreshedMsg{view: v, err: err, done: withDone}
	}
}

func (m *model) setMsg(k msgKind, text string) {
	m.msgKind, m.msg, m.msgAt = k, text, m.now()
}

// noteErr shows an error in plain words and tracks whether Notion is reachable.
func (m *model) noteErr(err error, what string) {
	switch {
	case err == nil:
		m.offline = false
	case errors.Is(err, tasks.ErrNotLoggedIn):
		m.notLogged = true
		m.setMsg(msgErr, err.Error())
	case notion.IsUnreachable(err):
		m.offline = true
		m.setMsg(msgErr, "Notion not reachable — "+what)
	default:
		m.setMsg(msgErr, err.Error())
	}
}

// reload rebuilds the view from cache and state (after writes, or to revert an optimistic change).
func (m *model) reload() {
	if v, err := m.svc.View(); err == nil {
		m.view = v
	}
	m.rebuild()
}

// rebuild computes the visible list (focus pinned, filter, done) and keeps the selection.
func (m *model) rebuild() {
	list := m.view.Ordered()
	if m.showDone {
		list = append(list, m.view.Done...)
	}
	if q := m.filter.Value(); q != "" {
		list = m.view.Search(q, list)
	}
	m.list = list
	idx := -1
	for i, t := range list {
		if t.ID == m.selected {
			idx = i
		}
	}
	if idx < 0 {
		idx = clamp(m.cursor, 0, len(list)-1)
	}
	m.cursor = max(0, idx)
	if t, ok := m.current(); ok {
		m.selected = t.ID
	} else {
		m.selected = ""
	}
}

func (m *model) current() (tasks.Task, bool) {
	if m.cursor < 0 || m.cursor >= len(m.list) {
		return tasks.Task{}, false
	}
	return m.list[m.cursor], true
}

// selectionChanged starts the debounce for loading content and marking the task as seen.
func (m *model) selectionChanged() tea.Cmd {
	m.debounce++
	m.blockCur, m.contentOff = 0, 0
	t, ok := m.current()
	if !ok {
		return nil
	}
	seq := m.debounce
	return tea.Tick(debounceDelay, func(time.Time) tea.Msg { return debounceMsg{seq: seq, id: t.ID} })
}

func (m *model) loadContent(t tasks.Task, force bool) tea.Cmd {
	c := m.contents[t.ID]
	if c == nil {
		c = &content{}
		m.contents[t.ID] = c
	}
	if !c.loaded {
		if b, ok := m.svc.CachedContent(t.ID, time.Time{}); ok { // show any cached version at once
			c.blocks, c.loaded = b, true
			c.gen++
		}
	}
	if c.loading {
		return nil
	}
	c.loading = true
	return func() tea.Msg {
		var b []notion.Block
		var err error
		if force {
			b, err = m.svc.FetchContent(m.ctx, t)
		} else {
			b, err = m.svc.Content(m.ctx, t)
		}
		return contentMsg{id: t.ID, blocks: b, err: err}
	}
}

// write runs a Notion write in the background; optimistic changes were applied to m.view by
// the caller and are reverted by the reload if the write fails.
func (m *model) write(fn func(ctx context.Context) wroteMsg) tea.Cmd {
	m.busy++
	m.rebuild()
	return func() tea.Msg { return fn(m.ctx) }
}

// ---- update ----

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case tickMsg:
		if m.undo != nil && m.now().Sub(m.undo.At) > tasks.UndoWindow {
			m.undo = nil
		}
		if m.msgKind == msgOK && m.now().Sub(m.msgAt) > 6*time.Second {
			m.msg = ""
		}
		var cmd tea.Cmd
		if m.now().Sub(m.lastAuto) >= autoRefresh && m.popup == nil && m.busy == 0 {
			cmd = m.refresh(false)
		}
		return m, tea.Batch(tick(), cmd)

	case refreshedMsg:
		m.refreshing = false
		if msg.err != nil {
			m.noteErr(msg.err, "showing the cached tasks.")
			return m, nil
		}
		m.offline, m.notLogged = false, false
		m.refreshedAt = m.now()
		prev := m.selected
		m.view = msg.view
		m.rebuild()
		var cmds []tea.Cmd
		if m.selected != prev {
			cmds = append(cmds, m.selectionChanged())
		} else if t, ok := m.current(); ok {
			if c := m.contents[t.ID]; c != nil && c.loaded {
				cmds = append(cmds, m.loadContent(t, false)) // revalidate against the new edit time
			}
		}
		return m, tea.Batch(cmds...)

	case debounceMsg:
		if msg.seq != m.debounce || msg.id != m.selected {
			return m, nil
		}
		t, ok := m.current()
		if !ok {
			return m, nil
		}
		if m.view.IsNew(t.ID) {
			if m.view.Seen == nil {
				m.view.Seen = map[string]bool{}
			}
			m.view.Seen[t.ID] = true
			_ = m.svc.MarkSeen(t.ID)
		}
		return m, m.loadContent(t, false)

	case contentMsg:
		c := m.contents[msg.id]
		if c == nil {
			return m, nil
		}
		c.loading = false
		if msg.err != nil {
			c.err = msg.err.Error()
			if notion.IsUnreachable(msg.err) {
				m.offline = true
				c.err = "Notion not reachable — content not loaded."
			}
			return m, nil
		}
		c.err = ""
		c.blocks, c.loaded = msg.blocks, true
		c.gen++
		return m, nil

	case wroteMsg:
		m.busy--
		m.reload()
		if msg.err != nil {
			if msg.revert != nil {
				msg.revert()
			}
			m.noteErr(msg.err, "nothing was changed.")
			return m, nil
		}
		m.offline = false
		if msg.undo != nil {
			u := *msg.undo
			m.undo = &u
		}
		m.setMsg(msgOK, msg.text)
		var cmds []tea.Cmd
		if msg.select_ != "" {
			m.selected = msg.select_
			m.rebuild()
			cmds = append(cmds, m.selectionChanged())
		}
		if msg.reload != "" {
			if t, ok := m.view.Find(msg.reload); ok {
				if c := m.contents[t.ID]; c != nil {
					c.loading = false
				}
				cmds = append(cmds, m.loadContent(t, true))
			}
		}
		return m, tea.Batch(cmds...)

	case tea.KeyMsg:
		return m, m.key(msg)
	}
	return m, nil
}

func (m *model) key(msg tea.KeyMsg) tea.Cmd {
	k := msg.String()
	if k == "ctrl+c" {
		return tea.Quit
	}
	if p := m.popup; p != nil {
		cmd, done := p.update(msg)
		if done && m.popup == p { // a picker may have opened a follow-up popup
			m.popup = nil
		}
		return cmd
	}
	if m.help {
		m.help = false
		return nil
	}
	if m.filtering {
		return m.filterKey(msg)
	}
	if m.focus == paneContent {
		if cmd, ok := m.contentKey(k); ok {
			return cmd
		}
	}
	switch k {
	case "q":
		return tea.Quit
	case "?":
		m.help = true
	case "j", "down":
		return m.move(m.cursor + 1)
	case "k", "up":
		return m.move(m.cursor - 1)
	case "g", "home":
		return m.move(0)
	case "G", "end":
		return m.move(len(m.list) - 1)
	case "ctrl+d", "pgdown":
		return m.move(m.cursor + 10)
	case "ctrl+u", "pgup":
		return m.move(m.cursor - 10)
	case "tab", "enter", "l", "right":
		if _, ok := m.current(); ok {
			m.focus = paneContent
		}
	case "/":
		m.filtering = true
		m.filter.Focus()
	case "esc":
		if m.filter.Value() != "" {
			m.filter.SetValue("")
			m.rebuild()
			return m.selectionChanged()
		}
	case "E":
		m.showDone = !m.showDone
		m.rebuild()
		if m.showDone {
			m.setMsg(msgInfo, "Showing done tasks…")
			m.refreshing = false
			return tea.Batch(m.refresh(false), m.selectionChanged())
		}
		m.setMsg(msgInfo, "Done tasks hidden.")
		return m.selectionChanged()
	case "r":
		m.setMsg(msgInfo, "Refreshing…")
		cmds := []tea.Cmd{m.refresh(true)}
		if t, ok := m.current(); ok {
			if c := m.contents[t.ID]; c != nil {
				c.loading = false
			}
			cmds = append(cmds, m.loadContent(t, true))
		}
		return tea.Batch(cmds...)
	case "a":
		m.popup = m.addPopup()
	case "u":
		return m.applyUndo()
	}
	t, ok := m.current()
	if !ok {
		return nil
	}
	switch k {
	case "f":
		return m.toggleFocus(t)
	case "s":
		m.popup = m.statusPopup(t)
	case "d":
		return m.markDone(t)
	case "D":
		return m.deleteTask(t)
	case "e":
		m.popup = m.editPopup(t)
	case "n":
		m.popup = newNote("Note for "+clip(t.Title, 40), func(text string) tea.Cmd { return m.appendNote(t, text) })
	case "o":
		return openURL(t.URL)
	}
	return nil
}

func (m *model) move(to int) tea.Cmd {
	if len(m.list) == 0 {
		return nil
	}
	to = clamp(to, 0, len(m.list)-1)
	if to == m.cursor {
		return nil
	}
	m.cursor = to
	m.selected = m.list[to].ID
	return m.selectionChanged()
}

func (m *model) filterKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "enter":
		m.filtering = false
		m.filter.Blur()
		return nil
	case "esc":
		m.filtering = false
		m.filter.Blur()
		m.filter.SetValue("")
		m.rebuild()
		return m.selectionChanged()
	case "down", "ctrl+n":
		return m.move(m.cursor + 1)
	case "up", "ctrl+p":
		return m.move(m.cursor - 1)
	}
	prev := m.selected
	var c tea.Cmd
	m.filter, c = m.filter.Update(msg)
	m.cursor = 0
	m.selected = ""
	m.rebuild()
	if m.selected != prev {
		return tea.Batch(c, m.selectionChanged())
	}
	return c
}

// contentKey handles keys of the content pane; ok is false for keys the list handles.
func (m *model) contentKey(k string) (tea.Cmd, bool) {
	doc := m.doc()
	n := 0
	if doc != nil {
		n = len(doc.Blocks)
	}
	switch k {
	case "tab", "esc", "h", "left":
		m.focus = paneList
	case "j", "down":
		m.blockCur = clamp(m.blockCur+1, 0, n-1)
	case "k", "up":
		m.blockCur = clamp(m.blockCur-1, 0, n-1)
	case "g", "home":
		m.blockCur = 0
	case "G", "end":
		m.blockCur = max(0, n-1)
	case "ctrl+d", "pgdown":
		m.blockCur = clamp(m.blockCur+10, 0, n-1)
	case "ctrl+u", "pgup":
		m.blockCur = clamp(m.blockCur-10, 0, n-1)
	case " ", "x":
		t, ok := m.current()
		if !ok || doc == nil || m.blockCur >= n {
			return nil, true
		}
		ref := doc.Blocks[m.blockCur]
		if !ref.ToDo {
			m.setMsg(msgInfo, "Only to-dos can be checked.")
			return nil, true
		}
		return m.toggleToDo(t, ref), true
	default:
		return nil, false
	}
	return nil, true
}

// ---- actions ----

func (m *model) toggleFocus(t tasks.Task) tea.Cmd {
	if t.Kind == schema.KindDone {
		m.setMsg(msgInfo, "Done tasks can't be the focus.")
		return nil
	}
	id := t.ID
	text := "★ Focus: " + t.Title
	if m.view.Focus == t.ID {
		id, text = "", "Focus cleared."
	}
	if err := m.svc.SetFocus(id); err != nil {
		m.setMsg(msgErr, err.Error())
		return nil
	}
	m.view.Focus = id
	m.rebuild()
	m.listOff = 0
	m.setMsg(msgOK, text)
	return nil
}

func (m *model) markDone(t tasks.Task) tea.Cmd {
	if t.Kind == schema.KindDone {
		m.setMsg(msgInfo, "Already "+t.StatusName+".")
		return nil
	}
	m.optimistic(t.ID, func(x *tasks.Task) { x.Kind = schema.KindDone; x.StatusName = m.doneLabel() + "…" })
	return m.write(func(ctx context.Context) wroteMsg {
		_, u, err := m.svc.MarkDone(ctx, t)
		return wroteMsg{text: u.Label + " · " + t.Title, undo: &u, err: err}
	})
}

// deleteTask moves the task to Notion's trash; like done, no confirmation: u brings it back.
func (m *model) deleteTask(t tasks.Task) tea.Cmd {
	m.view.Open = without(m.view.Open, t.ID) // optimistic
	m.view.Done = without(m.view.Done, t.ID)
	if m.view.Focus == t.ID {
		m.view.Focus = ""
	}
	return m.write(func(ctx context.Context) wroteMsg {
		u, err := m.svc.Delete(ctx, t)
		return wroteMsg{text: u.Label, undo: &u, err: err}
	})
}

func without(ts []tasks.Task, id string) []tasks.Task {
	out := ts[:0:0]
	for _, t := range ts {
		if t.ID != id {
			out = append(out, t)
		}
	}
	return out
}

func (m *model) setStatus(t tasks.Task, optionID string) tea.Cmd {
	if optionID == t.StatusID {
		return nil
	}
	if o, ok := m.view.Schema.StatusByID(optionID); ok {
		m.optimistic(t.ID, func(x *tasks.Task) {
			x.StatusID, x.StatusName, x.StatusColor, x.Kind = o.ID, o.Label(), o.Color, o.Kind
		})
	}
	return m.write(func(ctx context.Context) wroteMsg {
		_, u, err := m.svc.SetStatus(ctx, t, optionID)
		return wroteMsg{text: u.Label, undo: &u, err: err}
	})
}

// optimistic changes a task in the shown view right away; done tasks leave the open list.
func (m *model) optimistic(id string, change func(*tasks.Task)) {
	for i := range m.view.Open {
		if m.view.Open[i].ID == id {
			change(&m.view.Open[i])
			if m.view.Open[i].Kind == schema.KindDone && !m.showDone {
				m.view.Open = append(m.view.Open[:i:i], m.view.Open[i+1:]...)
			}
			break
		}
	}
	for i := range m.view.Done {
		if m.view.Done[i].ID == id {
			change(&m.view.Done[i])
		}
	}
	if m.view.Focus == id {
		for _, t := range m.view.Open {
			if t.ID == id && t.Kind == schema.KindDone {
				m.view.Focus = ""
			}
		}
	}
}

func (m *model) applyUndo() tea.Cmd {
	if m.undo == nil || m.now().Sub(m.undo.At) > tasks.UndoWindow {
		m.undo = nil
		m.setMsg(msgInfo, "Nothing to undo.")
		return nil
	}
	u := *m.undo
	m.undo = nil
	return m.write(func(ctx context.Context) wroteMsg {
		t, err := m.svc.ApplyUndo(ctx, u)
		return wroteMsg{text: "Undone: " + u.Label, err: err, select_: t.ID}
	})
}

func (m *model) appendNote(t tasks.Task, text string) tea.Cmd {
	return m.write(func(ctx context.Context) wroteMsg {
		err := m.svc.AppendNote(ctx, t, text)
		return wroteMsg{text: "Note added to " + t.Title, err: err, reload: t.ID}
	})
}

func (m *model) toggleToDo(t tasks.Task, ref blocks.Ref) tea.Cmd {
	c := m.contents[t.ID]
	checked := !ref.Checked
	setChecked(c.blocks, ref.ID, checked) // optimistic
	c.gen++
	revert := func() { setChecked(c.blocks, ref.ID, !checked); c.gen++ }
	return m.write(func(ctx context.Context) wroteMsg {
		err := m.svc.SetToDo(ctx, t.ID, ref.ID, checked)
		text := "To-do checked."
		if !checked {
			text = "To-do unchecked."
		}
		return wroteMsg{text: text, err: err, revert: revert}
	})
}

func setChecked(bs []notion.Block, id string, v bool) {
	for i := range bs {
		if bs[i].ID == id {
			bs[i].Content.Checked = v
		}
		setChecked(bs[i].Children, id, v)
	}
}

func openURL(url string) tea.Cmd {
	return func() tea.Msg {
		_ = exec.Command("open", url).Start()
		return nil
	}
}

// ---- popups ----

func (m *model) addPopup() popup {
	return newPrompt("Add task", "", "Status "+m.defaultStatusName()+", assigned to you.", func(title string) (tea.Cmd, error) {
		if title == "" {
			return nil, errors.New("type a title")
		}
		return m.write(func(ctx context.Context) wroteMsg {
			t, err := m.svc.Create(ctx, title)
			return wroteMsg{text: "Added " + t.Title, err: err, select_: t.ID}
		}), nil
	})
}

func (m *model) defaultStatusName() string {
	if m.view.Schema != nil {
		if o, ok := m.view.Schema.StatusByID(m.view.Schema.DefaultNew); ok {
			return o.Label()
		}
	}
	return "default"
}

// doneLabel is the name of the configured done status ("Erledigt").
func (m *model) doneLabel() string {
	if m.view.Schema != nil {
		if o, ok := m.view.Schema.StatusByID(m.view.Schema.Done); ok {
			return o.Label()
		}
	}
	return "Done"
}

func (m *model) statusPopup(t tasks.Task) popup {
	if m.view.Schema == nil {
		m.setMsg(msgInfo, "Still loading…")
		return nil
	}
	var items []pickItem
	group := ""
	for _, o := range m.view.Schema.Statuses {
		if o.Group != group {
			group = o.Group
			items = append(items, pickItem{label: group, header: true})
		}
		items = append(items, pickItem{label: blocks.StatusGlyph(o.Kind, o.Color) + " " + o.Label(), value: o.ID, checked: o.ID == t.StatusID})
	}
	return newPicker("Status · "+clip(t.Title, 40), items, false, func(v []string) tea.Cmd { return m.setStatus(t, v[0]) })
}

// field is an editable field shown in the edit menu.
type field struct {
	f     tasks.Field
	label string
	prop  schema.Prop
}

func (m *model) editPopup(t tasks.Task) popup {
	s := m.view.Schema
	if s == nil {
		m.setMsg(msgInfo, "Still loading…")
		return nil
	}
	fields := []field{{tasks.FieldTitle, "Title", s.Title}, {tasks.FieldProject, "Project", s.Project},
		{tasks.FieldAssignee, "Assignees", s.Assignee}, {tasks.FieldLead, "Lead", s.Lead},
		{tasks.FieldDue, "Due", s.Due}, {tasks.FieldPrio, "Prio", s.Prio}}
	var items []pickItem
	for _, f := range fields {
		if f.prop.ID != "" {
			items = append(items, pickItem{label: f.label, value: string(f.f), note: f.prop.Name})
		}
	}
	return newPicker("Edit · "+clip(t.Title, 40), items, false, func(v []string) tea.Cmd {
		m.popup = m.fieldPopup(t, tasks.Field(v[0]))
		return nil
	})
}

// set writes one field with the changed copy of t.
func (m *model) set(t tasks.Task, f tasks.Field, changed tasks.Task, label string) tea.Cmd {
	m.optimistic(t.ID, func(x *tasks.Task) { *x = changed })
	return m.write(func(ctx context.Context) wroteMsg {
		_, u, err := m.svc.Set(ctx, t, f, changed, label)
		return wroteMsg{text: label, undo: &u, err: err}
	})
}

func (m *model) fieldPopup(t tasks.Task, f tasks.Field) popup {
	c := t
	switch f {
	case tasks.FieldTitle:
		return newPrompt("Title", t.Title, "", func(v string) (tea.Cmd, error) {
			if v == "" {
				return nil, errors.New("the title can't be empty")
			}
			c.Title = v
			return m.set(t, f, c, "Renamed to "+v), nil
		})
	case tasks.FieldDue:
		hint := "today · tomorrow · fri · +3 · 12.12. · 2026-12-12 · none"
		return newPrompt("Due", t.Due, hint, func(v string) (tea.Cmd, error) {
			d, err := parseDate(v, m.now())
			if err != nil {
				return nil, err
			}
			c.Due, c.DueEnd = d, ""
			label := "Due " + d
			if d == "" {
				label = "Due date cleared"
			}
			return m.set(t, f, c, label), nil
		})
	case tasks.FieldPrio:
		items := []pickItem{{label: "none", value: "", checked: t.PrioID == ""}}
		for _, o := range m.view.Schema.Prios {
			items = append(items, pickItem{label: o.Label(), value: o.ID, checked: o.ID == t.PrioID})
		}
		return newPicker("Prio", items, false, func(v []string) tea.Cmd {
			c.PrioID = v[0]
			c.PrioName = ""
			for _, o := range m.view.Schema.Prios {
				if o.ID == v[0] {
					c.PrioName = o.Label()
				}
			}
			return m.set(t, f, c, "Prio "+orNone(c.PrioName))
		})
	case tasks.FieldProject:
		var items []pickItem
		cur := map[string]bool{}
		for _, id := range t.Projects {
			cur[id] = true
			if p, ok := m.view.Projects[id]; !ok || p.Done { // keep current ones even if done/unknown
				items = append(items, pickItem{label: orUnknown(p.Title), value: id, checked: true})
			}
		}
		for _, p := range m.view.SortedProjects() {
			items = append(items, pickItem{label: p.Title, value: p.ID, checked: cur[p.ID]})
		}
		return newPicker("Project", items, true, func(v []string) tea.Cmd {
			c.Projects = v
			return m.set(t, f, c, fmt.Sprintf("Projects: %s", orNone(strings.Join(names(m.view, v), ", "))))
		})
	case tasks.FieldAssignee, tasks.FieldLead:
		current := t.Assignees
		title := "Assignees"
		if f == tasks.FieldLead {
			current, title = t.Leads, "Lead"
		}
		var items []pickItem
		known := map[string]bool{}
		for _, u := range m.view.SortedUsers() {
			known[u.ID] = true
			items = append(items, pickItem{label: u.Name, value: u.ID, checked: tasks.Has(current, u.ID)})
		}
		for _, p := range current {
			if !known[p.ID] {
				items = append(items, pickItem{label: orUnknown(p.Name), value: p.ID, checked: true})
			}
		}
		return newPicker(title, items, true, func(v []string) tea.Cmd {
			var ps []tasks.Person
			for _, id := range v {
				ps = append(ps, tasks.Person{ID: id, Name: m.view.Users[id]})
			}
			if f == tasks.FieldLead {
				c.Leads = ps
			} else {
				c.Assignees = ps
			}
			return m.set(t, f, c, title+": "+orNone(tasks.Names(ps)))
		})
	}
	return nil
}

func names(v tasks.View, ids []string) []string {
	var out []string
	for _, id := range ids {
		out = append(out, orUnknown(v.Projects[id].Title))
	}
	return out
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

func orUnknown(s string) string {
	if s == "" {
		return "(unknown)"
	}
	return s
}
