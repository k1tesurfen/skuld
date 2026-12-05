package tui

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/k1tesurfen/skuld/internal/fakenotion"
	"github.com/k1tesurfen/skuld/internal/notion"
	"github.com/k1tesurfen/skuld/internal/store"
	"github.com/k1tesurfen/skuld/internal/tasks"
)

func TestMain(m *testing.M) {
	debounceDelay, tickEvery = time.Millisecond, time.Millisecond
	os.Exit(m.Run())
}

func day(d int) time.Time { return time.Date(2026, 11, d, 9, 0, 0, 0, time.UTC) }

type env struct {
	m     *model
	fake  *fakenotion.Server
	svc   *tasks.Service
	clock time.Time
}

// newEnv seeds three tasks (newest: "Gamma"), refreshes once and opens a fresh model on the cache.
func newEnv(t *testing.T) *env {
	t.Helper()
	fake := fakenotion.New(t)
	e := &env{fake: fake, clock: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)}
	fake.Now = func() time.Time { return e.clock }
	proj := fake.AddProject("Relaunch", false)
	fake.AddProject("Intranet", false)
	fake.AddTask(fakenotion.Task{Title: "Alpha task", Assignees: []string{fakenotion.Me}, Created: day(1)})
	b := fake.AddTask(fakenotion.Task{Title: "Beta task", Assignees: []string{fakenotion.Me, fakenotion.Alex},
		Leads: []string{fakenotion.Sam}, Projects: []string{proj}, Status: fakenotion.OptWorking, Due: "2026-12-04", Created: day(2)})
	fake.AddTask(fakenotion.Task{Title: "Gamma task", Assignees: []string{fakenotion.Me}, Created: day(3)})
	todo := notion.Block{Type: "to_do", Content: notion.BlockContent{RichText: []notion.RichText{{Type: "text", PlainText: "check colours"}}}}
	para := notion.Block{Type: "paragraph", Content: notion.BlockContent{RichText: []notion.RichText{{Type: "text", PlainText: "Some notes"}}}}
	fake.AddBlocks(b, para, todo)
	e.svc = &tasks.Service{Cfg: fakenotion.Config(), API: fake.Client(), Store: store.NewAt(t.TempDir()), Now: func() time.Time { return e.clock }}
	if _, err := e.svc.Refresh(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	e.m = newModel(context.Background(), e.svc)
	e.m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	return e
}

// do runs a command and feeds its messages back into the model (synchronously).
func (e *env) do(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	switch msg := msg.(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			e.do(c)
		}
		return
	case tickMsg, nil:
		return // ticks would loop forever
	}
	_, next := e.m.Update(msg)
	e.do(next)
}

func (e *env) press(keys ...string) {
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case "down":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		case "space":
			msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
		case "ctrl+s":
			msg = tea.KeyMsg{Type: tea.KeyCtrlS}
		case "ctrl+u":
			msg = tea.KeyMsg{Type: tea.KeyCtrlU}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		_, cmd := e.m.Update(msg)
		e.do(cmd)
	}
}

func (e *env) typeText(s string) {
	for _, r := range s {
		if r == ' ' {
			e.press("space")
		} else {
			e.press(string(r))
		}
	}
}

func (e *env) view() string { return ansi.Strip(e.m.View()) }

func (e *env) sel() tasks.Task {
	t, _ := e.m.current()
	return t
}

func TestStartsFromCacheThenShowsInfoAndContent(t *testing.T) {
	e := newEnv(t)
	before := len(e.fake.Requests)
	v := e.view()
	if len(e.fake.Requests) != before {
		t.Error("the first frame must not wait for Notion")
	}
	for _, want := range []string{"Tasks (3)", "Gamma task", "Beta task", "Alpha task", "cached"} {
		if !strings.Contains(v, want) {
			t.Errorf("first frame lacks %q:\n%s", want, v)
		}
	}
	if strings.Index(v, "Gamma task") > strings.Index(v, "Alpha task") {
		t.Error("not newest first")
	}
	e.do(e.m.Init())
	e.press("j") // Beta
	v = e.view()
	for _, want := range []string{"Relaunch", "In Arbeit", "due Fri 4 Dec", "assignees Mia Muster, Alex Example", "lead Sam Sample", "Some notes", "☐ check colours", "updated"} {
		if !strings.Contains(v, want) {
			t.Errorf("view lacks %q:\n%s", want, v)
		}
	}
}

func TestNewDotDisappearsWhenSelected(t *testing.T) {
	e := newEnv(t)
	fresh := e.fake.AddTask(fakenotion.Task{Title: "Fresh one", Assignees: []string{fakenotion.Me}, Created: day(10)})
	e.do(e.m.refresh(false))
	if !strings.Contains(e.view(), "•") || !e.m.view.IsNew(fresh) {
		t.Fatalf("no new dot:\n%s", e.view())
	}
	if e.sel().ID == fresh {
		t.Fatal("a refresh must keep the cursor on the selected task")
	}
	e.press("g") // the fresh task is on top
	if e.m.view.IsNew(fresh) || strings.Contains(e.view(), "•") {
		t.Error("new dot still there after selecting")
	}
	st, _ := e.svc.Store.Load()
	if !st.Seen[fresh] {
		t.Error("seen not persisted")
	}
}

func TestDoneAndUndo(t *testing.T) {
	e := newEnv(t)
	e.do(e.m.Init())
	gamma := e.sel()
	e.press("d")
	if strings.Contains(e.view(), "Gamma task") {
		t.Error("done task still listed")
	}
	if e.fake.Page(gamma.ID).Properties["Status"].Status.ID != fakenotion.OptDone {
		t.Fatal("not written")
	}
	if v := e.view(); !strings.Contains(v, "Marked Erledigt") || !strings.Contains(v, "u undo") {
		t.Errorf("no undo bar:\n%s", v)
	}
	e.press("u")
	if e.fake.Page(gamma.ID).Properties["Status"].Status.ID != fakenotion.OptOpen {
		t.Fatal("undo not written")
	}
	if !strings.Contains(e.view(), "Gamma task") || e.sel().ID != gamma.ID {
		t.Error("undone task not back and selected")
	}
	// Undo expires after 10 s.
	e.press("d")
	e.clock = e.clock.Add(11 * time.Second)
	e.m.Update(tickMsg(e.clock))
	e.press("u")
	if e.fake.Page(gamma.ID).Properties["Status"].Status.ID != fakenotion.OptDone {
		t.Error("expired undo was applied")
	}
}

func TestDeleteAndUndo(t *testing.T) {
	e := newEnv(t)
	e.do(e.m.Init())
	gamma := e.sel()
	e.press("D")
	if !strings.Contains(e.view(), "Tasks (2)") || !e.fake.Page(gamma.ID).InTrash {
		t.Fatalf("not deleted:\n%s", e.view())
	}
	if v := e.view(); !strings.Contains(v, "Deleted Gamma task") || !strings.Contains(v, "u undo") {
		t.Errorf("no undo bar:\n%s", v)
	}
	e.press("u")
	if e.fake.Page(gamma.ID).InTrash || !strings.Contains(e.view(), "Tasks (3)") || e.sel().ID != gamma.ID {
		t.Error("undo didn't restore and select the task")
	}
}

func TestStatusPicker(t *testing.T) {
	e := newEnv(t)
	e.do(e.m.Init())
	id := e.sel().ID
	e.press("s")
	if e.m.popup == nil || !strings.Contains(e.view(), "In progress") {
		t.Fatalf("no status picker:\n%s", e.view())
	}
	e.typeText("feed")
	e.press("enter")
	if got := e.fake.Page(id).Properties["Status"].Status.ID; got != fakenotion.OptFeedback {
		t.Errorf("status %s", got)
	}
	if !strings.Contains(e.view(), "Status Feedback warten") {
		t.Errorf("no message:\n%s", e.view())
	}
}

func TestFocusIsPinnedAndLocal(t *testing.T) {
	e := newEnv(t)
	e.do(e.m.Init())
	e.press("G") // Alpha (oldest)
	alpha := e.sel()
	writes := len(e.fake.Writes())
	e.press("f")
	if len(e.fake.Writes()) != writes {
		t.Error("focus must not write to Notion")
	}
	if e.m.list[0].ID != alpha.ID || !strings.Contains(e.view(), "★") {
		t.Errorf("focus not pinned on top:\n%s", e.view())
	}
	if b := e.m.listBox(40, 20); len(b.fill) != 1 || b.fill[0].GetBackground() != sFocusRow.GetBackground() {
		t.Errorf("focus row not filled: %+v", b.fill)
	}
	e.press("d") // done clears the focus
	st, _ := e.svc.Store.Load()
	if st.Focus != "" || strings.Contains(e.view(), "★") {
		t.Error("focus not cleared by done")
	}
}

func TestAddEditNoteAndToDo(t *testing.T) {
	e := newEnv(t)
	e.do(e.m.Init())

	e.press("a")
	e.typeText("Call printer")
	e.press("enter")
	if e.sel().Title != "Call printer" || e.fake.Page(e.sel().ID).Properties["zuständig"].People[0].ID != fakenotion.Me {
		t.Fatalf("add: selected %+v", e.sel())
	}

	e.press("e")
	e.typeText("due")
	e.press("enter")
	e.typeText("12.12.")
	e.press("enter")
	if d := e.fake.Page(e.sel().ID).Properties["erledigen bis"].Date; d == nil || d.Start != "2026-12-12" {
		t.Fatalf("due: %+v (%s)", d, e.view())
	}
	e.press("e")
	e.typeText("due")
	e.press("enter", "ctrl+u")
	e.typeText("soon")
	e.press("enter")
	if p, ok := e.m.popup.(*prompt); !ok || !strings.Contains(p.err, "can't read") {
		t.Fatalf("bad date accepted: %+v", e.m.popup)
	}
	e.press("esc")

	e.press("e")
	e.typeText("proj")
	e.press("enter")
	e.typeText("intra")
	e.press("space", "enter")
	if rel := e.fake.Page(e.sel().ID).Properties["Kunde / Projekt"].Relation; len(rel) != 1 {
		t.Fatalf("project: %+v", rel)
	}
	if !strings.Contains(e.view(), "Intranet") {
		t.Error("project name not shown")
	}

	e.press("e")
	e.typeText("lead")
	e.press("enter")
	e.typeText("sam")
	e.press("space", "enter")
	// New tasks have me as lead; picking Sam adds him.
	if ppl := e.fake.Page(e.sel().ID).Properties["Projektleitung"].People; len(ppl) != 2 || ppl[0].ID != fakenotion.Me || ppl[1].ID != fakenotion.Sam {
		t.Fatalf("lead: %+v", ppl)
	}

	e.press("n")
	e.typeText("first")
	e.press("enter")
	e.typeText("second")
	e.press("ctrl+s")
	kids := e.fake.Children(e.sel().ID)
	if len(kids) != 2 || kids[0].Plain() != "first" || kids[1].Plain() != "second" {
		t.Fatalf("note: %+v", kids)
	}
	if !strings.Contains(e.view(), "second") {
		t.Errorf("note not shown:\n%s", e.view())
	}

	// To-do on Beta: tab into the content, move to the to-do, space.
	e.m.selected = ""
	for i, tk := range e.m.list {
		if tk.Title == "Beta task" {
			e.do(e.m.move(i))
		}
	}
	e.press("tab", "j", "space")
	beta := e.sel()
	kids = e.fake.Children(beta.ID)
	if !kids[1].Content.Checked {
		t.Fatalf("to-do not checked:\n%s", e.view())
	}
	if !strings.Contains(e.view(), "☑ check colours") {
		t.Error("checked to-do not shown")
	}
}

func TestFilterAndErledigt(t *testing.T) {
	e := newEnv(t)
	e.fake.AddTask(fakenotion.Task{Title: "Old finished", Assignees: []string{fakenotion.Me}, Status: fakenotion.OptDone, Created: day(5)})
	e.do(e.m.Init())
	e.press("/")
	e.typeText("beta")
	if len(e.m.list) != 1 || e.m.list[0].Title != "Beta task" {
		t.Fatalf("filter: %d", len(e.m.list))
	}
	e.press("esc")
	if len(e.m.list) != 3 {
		t.Fatal("esc did not clear the filter")
	}
	e.press("E")
	if !strings.Contains(e.view(), "Old finished") {
		t.Errorf("Erledigt not shown:\n%s", e.view())
	}
	e.press("E")
	if strings.Contains(e.view(), "Old finished") {
		t.Error("Erledigt not hidden")
	}
}

func TestOfflineWriteRevertsAndSaysSo(t *testing.T) {
	e := newEnv(t)
	e.do(e.m.Init())
	id := e.sel().ID
	e.fake.Fail = func(r *http.Request) int {
		if r.Method != http.MethodGet && !strings.HasSuffix(r.URL.Path, "/query") {
			return 503
		}
		return 0
	}
	e.press("d")
	v := e.view()
	if !strings.Contains(v, "OFFLINE") || !strings.Contains(v, "nothing was changed") || !strings.Contains(v, "Gamma task") {
		t.Errorf("offline write:\n%s", v)
	}
	if e.fake.Page(id).Properties["Status"].Status.ID != fakenotion.OptOpen {
		t.Error("status changed despite failure")
	}
}

func TestHelpAndSmallWindow(t *testing.T) {
	e := newEnv(t)
	e.press("?")
	if v := e.view(); !strings.Contains(v, "undo the last change") || !strings.Contains(v, "bright magenta") || !strings.Contains(v, "15") {
		t.Errorf("no help with colour table:\n%s", v)
	}
	e.press("x")
	if e.m.help {
		t.Error("help not closed")
	}
	e.m.Update(tea.WindowSizeMsg{Width: 40, Height: 6})
	if !strings.Contains(e.view(), "too small") {
		t.Error("tiny window not handled")
	}
}
