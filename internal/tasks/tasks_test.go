package tasks

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/k1tesurfen/skuld/internal/fakenotion"
	"github.com/k1tesurfen/skuld/internal/notion"
	"github.com/k1tesurfen/skuld/internal/schema"
	"github.com/k1tesurfen/skuld/internal/store"
)

var ctx = context.Background()

func newTest(t *testing.T) (*Service, *fakenotion.Server) {
	t.Helper()
	fake := fakenotion.New(t)
	svc := &Service{Cfg: fakenotion.Config(), API: fake.Client(), Store: store.NewAt(t.TempDir()), Now: fake.Now}
	return svc, fake
}

func day(d int) time.Time { return time.Date(2026, 11, d, 9, 0, 0, 0, time.UTC) }

func TestRefreshListsMyOpenTasksNewestFirst(t *testing.T) {
	svc, fake := newTest(t)
	proj := fake.AddProject("Website relaunch", false)
	fake.AddProject("Old thing", true)
	old := fake.AddTask(fakenotion.Task{Title: "Old task", Assignees: []string{fakenotion.Me}, Created: day(1)})
	shared := fake.AddTask(fakenotion.Task{Title: "Shared task", Assignees: []string{fakenotion.Alex, fakenotion.Me},
		Leads: []string{fakenotion.Sam}, Projects: []string{proj}, Status: fakenotion.OptWorking, Created: day(5)})
	fake.AddTask(fakenotion.Task{Title: "Done task", Assignees: []string{fakenotion.Me}, Status: fakenotion.OptDone, Created: day(6)})
	fake.AddTask(fakenotion.Task{Title: "Not mine", Assignees: []string{fakenotion.Alex}, Created: day(7)})

	v, err := svc.Refresh(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Open) != 2 || v.Open[0].ID != shared || v.Open[1].ID != old {
		t.Fatalf("open = %+v", v.Open)
	}
	tk := v.Open[0]
	if tk.StatusName != "In Arbeit" || tk.Kind != schema.KindProgress {
		t.Errorf("status %q kind %v", tk.StatusName, tk.Kind)
	}
	if got := v.ProjectNames(tk); len(got) != 1 || got[0] != "Website relaunch" {
		t.Errorf("projects %v", got)
	}
	if Names(tk.Leads) != "Sam Sample" || v.UserName(fakenotion.Alex) != "Alex Example" {
		t.Errorf("people: %q / %q", Names(tk.Leads), v.UserName(fakenotion.Alex))
	}
	if v.Handles.Word(old) == "" || v.Handles.Word(shared) == "" {
		t.Error("no word handles")
	}
	if v.IsNew(old) || v.IsNew(shared) {
		t.Error("tasks of the first load must not be new")
	}
	if len(v.SortedProjects()) != 1 {
		t.Errorf("done projects must be hidden from the picker: %+v", v.SortedProjects())
	}

	// A new task after the first load is new.
	fresh := fake.AddTask(fakenotion.Task{Title: "Fresh", Assignees: []string{fakenotion.Me}, Created: day(20)})
	v, _ = svc.Refresh(ctx, false)
	if !v.IsNew(fresh) || v.Open[0].ID != fresh {
		t.Error("fresh task not new / not on top")
	}
	if err := svc.MarkSeen(fresh); err != nil {
		t.Fatal(err)
	}
	v, _ = svc.View()
	if v.IsNew(fresh) {
		t.Error("still new after MarkSeen")
	}
}

func TestSchemaIsCached(t *testing.T) {
	svc, fake := newTest(t)
	svc.Refresh(ctx, false)
	svc.Refresh(ctx, false)
	if n := fake.Count("GET", "/data_sources/"+fakenotion.TasksDS); n != 1 {
		t.Errorf("schema fetched %d times", n)
	}
	svc.Refresh(ctx, true)
	if n := fake.Count("GET", "/data_sources/"+fakenotion.TasksDS); n != 2 {
		t.Errorf("forced refresh: schema fetched %d times", n)
	}
}

func TestMarkDoneAndUndo(t *testing.T) {
	svc, fake := newTest(t)
	id := fake.AddTask(fakenotion.Task{Title: "Ship it", Assignees: []string{fakenotion.Me}, Status: fakenotion.OptWorking})
	v, _ := svc.Refresh(ctx, false)
	word := v.Handles.Word(id)
	svc.SetFocus(id)

	tk, undo, err := svc.MarkDone(ctx, v.Open[0])
	if err != nil {
		t.Fatal(err)
	}
	if tk.Kind != schema.KindDone || !strings.Contains(undo.Label, "Erledigt") {
		t.Fatalf("task %+v undo %+v", tk, undo)
	}
	if fake.Page(id).Properties["Status"].Status.ID != fakenotion.OptDone {
		t.Error("not written")
	}
	v, _ = svc.View()
	if len(v.Open) != 0 || v.Focus != "" {
		t.Errorf("done task still open or focused: %+v focus %q", v.Open, v.Focus)
	}
	if v.Handles.Word(id) != word || v.Handles[id].Gone.IsZero() {
		t.Error("word must be kept (gone) for 14 days")
	}

	if _, err := svc.ApplyUndo(ctx, undo); err != nil {
		t.Fatal(err)
	}
	if fake.Page(id).Properties["Status"].Status.ID != fakenotion.OptWorking {
		t.Error("undo didn't restore the status")
	}
	v, _ = svc.View()
	if len(v.Open) != 1 || v.Handles.Word(id) != word {
		t.Error("undone task not back in the list with its word")
	}
}

func TestEditFields(t *testing.T) {
	svc, fake := newTest(t)
	proj := fake.AddProject("Intranet", false)
	id := fake.AddTask(fakenotion.Task{Title: "Fix", Assignees: []string{fakenotion.Me}})
	v, _ := svc.Refresh(ctx, false)
	tk := v.Open[0]

	c := tk
	c.Title = "Fix the login"
	tk, _, err := svc.Set(ctx, tk, FieldTitle, c, "Renamed")
	if err != nil || tk.Title != "Fix the login" {
		t.Fatalf("title: %v %q", err, tk.Title)
	}
	c = tk
	c.Due = "2026-12-12"
	if tk, _, err = svc.Set(ctx, tk, FieldDue, c, "Due"); err != nil || tk.Due != "2026-12-12" {
		t.Fatalf("due: %v %q", err, tk.Due)
	}
	c = tk
	c.PrioID = fakenotion.OptQuick
	if tk, _, err = svc.Set(ctx, tk, FieldPrio, c, "Prio"); err != nil || tk.PrioName != "schnell" {
		t.Fatalf("prio: %v %q", err, tk.PrioName)
	}
	c = tk
	c.Projects = []string{proj}
	if tk, _, err = svc.Set(ctx, tk, FieldProject, c, "Project"); err != nil || len(tk.Projects) != 1 {
		t.Fatalf("project: %v %v", err, tk.Projects)
	}
	c = tk
	c.Leads = []Person{{ID: fakenotion.Alex}}
	if tk, _, err = svc.Set(ctx, tk, FieldLead, c, "Lead"); err != nil || Names(tk.Leads) != "Alex Example" {
		t.Fatalf("lead: %v %v", err, tk.Leads)
	}
	c = tk
	c.Due = ""
	var undo Undo
	if tk, undo, err = svc.Set(ctx, tk, FieldDue, c, "Due cleared"); err != nil || tk.Due != "" {
		t.Fatalf("clear due: %v %q", err, tk.Due)
	}
	if _, err := svc.ApplyUndo(ctx, undo); err != nil {
		t.Fatal(err)
	}
	if d := fake.Page(id).Properties["erledigen bis"].Date; d == nil || d.Start != "2026-12-12" {
		t.Errorf("undo of clearing the due date: %+v", d)
	}

	// Removing myself from zuständig drops the task from my list.
	c = tk
	c.Assignees = []Person{{ID: fakenotion.Alex}}
	if _, _, err = svc.Set(ctx, tk, FieldAssignee, c, "Assignees"); err != nil {
		t.Fatal(err)
	}
	if v, _ := svc.View(); len(v.Open) != 0 {
		t.Error("task assigned away is still in my list")
	}
	c.Title = " "
	if _, _, err := svc.Set(ctx, tk, FieldTitle, c, ""); err == nil {
		t.Error("empty title accepted")
	}
}

func TestCreate(t *testing.T) {
	svc, fake := newTest(t)
	svc.Refresh(ctx, false)
	tk, err := svc.Create(ctx, "  Call the printer  ")
	if err != nil {
		t.Fatal(err)
	}
	p := fake.Page(tk.ID)
	if p.Title() != "Call the printer" || p.Properties["Status"].Status.ID != fakenotion.OptOpen {
		t.Errorf("created %+v", p.Properties)
	}
	if ppl := p.Properties["zuständig"].People; len(ppl) != 1 || ppl[0].ID != fakenotion.Me {
		t.Errorf("assignee %+v", ppl)
	}
	if ppl := p.Properties["Projektleitung"].People; len(ppl) != 1 || ppl[0].ID != fakenotion.Me {
		t.Errorf("lead %+v (must be me, not the bot)", ppl)
	}
	v, _ := svc.View()
	if len(v.Open) != 1 || v.Handles.Word(tk.ID) == "" || v.IsNew(tk.ID) {
		t.Errorf("created task: open %d word %q new %v", len(v.Open), v.Handles.Word(tk.ID), v.IsNew(tk.ID))
	}
	if _, err := svc.Create(ctx, " "); err == nil {
		t.Error("empty title accepted")
	}
}

func TestContentNoteAndToDo(t *testing.T) {
	svc, fake := newTest(t)
	id := fake.AddTask(fakenotion.Task{Title: "Docs", Assignees: []string{fakenotion.Me}})
	todo := notion.Block{Type: "to_do", Content: notion.BlockContent{RichText: []notion.RichText{{Type: "text", PlainText: "check colours"}}}}
	toggle := notion.Block{Type: "toggle", Content: notion.BlockContent{RichText: []notion.RichText{{Type: "text", PlainText: "More"}}},
		Children: []notion.Block{{Type: "paragraph", Content: notion.BlockContent{RichText: []notion.RichText{{Type: "text", PlainText: "hidden"}}}}}}
	ids := fake.AddBlocks(id, todo, toggle)
	v, _ := svc.Refresh(ctx, false)
	tk := v.Open[0]

	blocks, err := svc.Content(ctx, tk)
	if err != nil || len(blocks) != 2 || len(blocks[1].Children) != 1 || blocks[1].Children[0].Plain() != "hidden" {
		t.Fatalf("content %v %+v", err, blocks)
	}
	before := fake.Count("GET", "/children")
	if _, err := svc.Content(ctx, tk); err != nil || fake.Count("GET", "/children") != before {
		t.Error("unchanged page content not served from the cache")
	}

	if err := svc.SetToDo(ctx, id, ids[0], true); err != nil {
		t.Fatal(err)
	}
	if !fake.Children(id)[0].Content.Checked {
		t.Error("to-do not checked in Notion")
	}
	if b, ok := svc.CachedContent(id, tk.Edited); !ok || !b[0].Content.Checked {
		t.Error("cached to-do not updated")
	}

	if err := svc.AppendNote(ctx, tk, "first line\n\n  \nsecond line"); err != nil {
		t.Fatal(err)
	}
	kids := fake.Children(id)
	if len(kids) != 4 || kids[2].Plain() != "first line" || kids[3].Plain() != "second line" || kids[3].Type != "paragraph" {
		t.Fatalf("appended %+v", kids)
	}
	if err := svc.AppendNote(ctx, tk, " \n "); err == nil {
		t.Error("empty note accepted")
	}
}

func TestResolve(t *testing.T) {
	svc, fake := newTest(t)
	a := fake.AddTask(fakenotion.Task{Title: "Logo anpassen", Assignees: []string{fakenotion.Me}, Created: day(1)})
	fake.AddTask(fakenotion.Task{Title: "Logo drucken", Assignees: []string{fakenotion.Me}, Created: day(2)})
	c := fake.AddTask(fakenotion.Task{Title: "Rechnung schreiben", Assignees: []string{fakenotion.Me}, Created: day(3)})
	v, _ := svc.Refresh(ctx, false)

	m, err := v.Resolve(v.Handles.Word(a))
	if err != nil || m.ID != a || m.Task == nil {
		t.Errorf("word: %+v %v", m, err)
	}
	m, _ = v.Resolve("https://app.notion.com/p/Rechnung-" + strings.ReplaceAll(c, "-", ""))
	if m.ID != c {
		t.Errorf("url: %+v", m)
	}
	m, _ = v.Resolve("rechnung")
	if m.ID != c {
		t.Errorf("title: %+v", m)
	}
	m, _ = v.Resolve("logo")
	if len(m.Candidates) != 2 {
		t.Errorf("ambiguous: %+v", m)
	}
	m, _ = v.Resolve("rchng") // fuzzy
	if m.ID != c {
		t.Errorf("fuzzy: %+v", m)
	}
	if _, err := v.Resolve("zebra crossing"); err == nil {
		t.Error("no error for no match")
	}
}

func TestLoadDone(t *testing.T) {
	svc, fake := newTest(t)
	fake.AddTask(fakenotion.Task{Title: "Open", Assignees: []string{fakenotion.Me}})
	d := fake.AddTask(fakenotion.Task{Title: "Finished", Assignees: []string{fakenotion.Me}, Status: fakenotion.OptDone})
	svc.Refresh(ctx, false)
	v, err := svc.LoadDone(ctx)
	if err != nil || len(v.Done) != 1 || v.Done[0].ID != d {
		t.Fatalf("done %v %+v", err, v.Done)
	}
}

func TestPagination(t *testing.T) {
	svc, fake := newTest(t)
	for i := 0; i < 230; i++ {
		fake.AddTask(fakenotion.Task{Title: "t", Assignees: []string{fakenotion.Me}, Created: day(1).Add(time.Duration(i) * time.Minute)})
	}
	v, err := svc.Refresh(ctx, false)
	if err != nil || len(v.Open) != 230 {
		t.Fatalf("%v: %d tasks", err, len(v.Open))
	}
	if !v.Open[0].Created.After(v.Open[229].Created) {
		t.Error("not newest first")
	}
}

func TestDeleteAndRestore(t *testing.T) {
	svc, fake := newTest(t)
	id := fake.AddTask(fakenotion.Task{Title: "Wrong task", Assignees: []string{fakenotion.Me}})
	v, _ := svc.Refresh(ctx, false)
	word := v.Handles.Word(id)
	svc.SetFocus(id)

	undo, err := svc.Delete(ctx, v.Open[0])
	if err != nil {
		t.Fatal(err)
	}
	if !fake.Page(id).InTrash || !undo.Restore || undo.Label != "Deleted Wrong task" {
		t.Fatalf("not trashed: undo %+v", undo)
	}
	v, _ = svc.View()
	if len(v.Open) != 0 || v.Focus != "" {
		t.Errorf("deleted task still open or focused: %+v focus %q", v.Open, v.Focus)
	}
	if v, _ = svc.Refresh(ctx, false); len(v.Open) != 0 {
		t.Error("deleted task back after refresh")
	}

	tk, err := svc.ApplyUndo(ctx, undo)
	if err != nil || tk.ID != id || fake.Page(id).InTrash {
		t.Fatalf("restore: %v %+v", err, tk)
	}
	v, _ = svc.View()
	if len(v.Open) != 1 || v.Handles.Word(id) != word {
		t.Errorf("restored task missing or lost its word: %+v", v.Open)
	}
}
