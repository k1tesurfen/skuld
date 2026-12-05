package cli

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/k1tesurfen/skuld/internal/fakenotion"
	"github.com/k1tesurfen/skuld/internal/store"
	"github.com/k1tesurfen/skuld/internal/tasks"
)

// setup points the CLI at a fake Notion and a temporary store.
func setup(t *testing.T) *fakenotion.Server {
	t.Helper()
	fake := fakenotion.New(t)
	st := store.NewAt(t.TempDir())
	svc := func() (*tasks.Service, error) {
		return &tasks.Service{Cfg: fakenotion.Config(), API: fake.Client(), Store: st, Now: fake.Now}, nil
	}
	oldNew, oldLocal := newService, localService
	newService, localService = svc, svc
	t.Cleanup(func() { newService, localService = oldNew, oldLocal })
	return fake
}

// skuld runs the CLI and returns stdout, stderr and the exit code.
func skuld(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	ro, wo, _ := os.Pipe()
	re, we, _ := os.Pipe()
	os.Stdout, os.Stderr = wo, we
	var out, errb bytes.Buffer
	done, doneErr := make(chan struct{}), make(chan struct{})
	go func() { io.Copy(&out, ro); close(done) }()
	go func() { io.Copy(&errb, re); close(doneErr) }()
	code := run(args)
	wo.Close()
	we.Close()
	<-done
	<-doneErr
	os.Stdout, os.Stderr = oldOut, oldErr
	return out.String(), errb.String(), code
}

func word(t *testing.T, id string) string {
	t.Helper()
	svc, _ := newService()
	v, _ := svc.View()
	w := v.Handles.Word(id)
	if w == "" {
		t.Fatalf("no word for %s", id)
	}
	return w
}

func TestLsShowsMyOpenTasks(t *testing.T) {
	fake := setup(t)
	p := fake.AddProject("Relaunch", false)
	fake.AddTask(fakenotion.Task{Title: "Logo anpassen", Assignees: []string{fakenotion.Me}, Projects: []string{p}})
	fake.AddTask(fakenotion.Task{Title: "Not mine", Assignees: []string{fakenotion.Alex}})
	out, _, code := skuld(t, "ls")
	if code != 0 || !strings.Contains(out, "Logo anpassen") || !strings.Contains(out, "Relaunch") || strings.Contains(out, "Not mine") {
		t.Fatalf("ls (%d):\n%s", code, out)
	}
	out, _, _ = skuld(t, "ls", "--json")
	if !strings.Contains(out, `"title": "Logo anpassen"`) || !strings.Contains(out, `"word":`) {
		t.Errorf("json:\n%s", out)
	}
}

func TestAddStatusDoneFocusNow(t *testing.T) {
	fake := setup(t)
	skuld(t, "ls")

	out, errOut, code := skuld(t, "add", "Call", "the", "printer")
	if code != 0 || !strings.Contains(out, "Added") || !strings.Contains(out, "Call the printer") {
		t.Fatalf("add (%d): %s %s", code, out, errOut)
	}
	svc, _ := newService()
	v, _ := svc.View()
	id := v.Open[0].ID
	w := word(t, id)

	out, errOut, code = skuld(t, "status", w, "arbeit")
	if code != 0 || !strings.Contains(out, "In Arbeit") {
		t.Fatalf("status (%d): %s %s", code, out, errOut)
	}
	if fake.Page(id).Properties["Status"].Status.ID != fakenotion.OptWorking {
		t.Error("status not written")
	}
	if _, errOut, code = skuld(t, "status", w, "xyzzy"); code == 0 || !strings.Contains(errOut, "no status matches") {
		t.Errorf("bad status accepted: %s", errOut)
	}

	if _, _, code = skuld(t, "now"); code != 1 {
		t.Error("now without focus must exit 1")
	}
	out, _, code = skuld(t, "focus", "printer") // by title
	if code != 0 || !strings.Contains(out, "Focus") {
		t.Fatalf("focus (%d): %s", code, out)
	}
	out, _, code = skuld(t, "now")
	if code != 0 || strings.TrimSpace(out) != w+" · Call the printer" {
		t.Fatalf("now (%d): %q", code, out)
	}

	out, _, code = skuld(t, "done", w)
	if code != 0 || !strings.Contains(out, "Erledigt") || !strings.Contains(out, `Undo: skuld status `+w+` "In Arbeit"`) {
		t.Fatalf("done (%d): %s", code, out)
	}
	if fake.Page(id).Properties["Status"].Status.ID != fakenotion.OptDone {
		t.Error("done not written")
	}
	if _, _, code = skuld(t, "now"); code != 1 {
		t.Error("focus must be cleared when the task is done")
	}
	// The word still resolves for 14 days, so the undo hint works.
	if out, _, code = skuld(t, "status", w, "arbeit"); code != 0 || fake.Page(id).Properties["Status"].Status.ID != fakenotion.OptWorking {
		t.Fatalf("undo via word (%d): %s", code, out)
	}
}

func TestRmAndUndo(t *testing.T) {
	fake := setup(t)
	id := fake.AddTask(fakenotion.Task{Title: "Typo task", Assignees: []string{fakenotion.Me}})
	skuld(t, "ls")
	w := word(t, id)
	out, errOut, code := skuld(t, "rm", w)
	if code != 0 || !strings.Contains(out, "Deleted:") || !strings.Contains(out, "Undo: skuld rm --undo "+w) || !fake.Page(id).InTrash {
		t.Fatalf("rm (%d): %s %s", code, out, errOut)
	}
	out, errOut, code = skuld(t, "rm", "--undo", w)
	if code != 0 || !strings.Contains(out, "Restored:") || fake.Page(id).InTrash {
		t.Fatalf("rm --undo (%d): %s %s", code, out, errOut)
	}
}

func TestAmbiguousRefListsCandidates(t *testing.T) {
	fake := setup(t)
	fake.AddTask(fakenotion.Task{Title: "Logo anpassen", Assignees: []string{fakenotion.Me}})
	fake.AddTask(fakenotion.Task{Title: "Logo drucken", Assignees: []string{fakenotion.Me}})
	_, errOut, code := skuld(t, "done", "logo")
	if code == 0 || !strings.Contains(errOut, "matches 2 tasks") || !strings.Contains(errOut, "Logo drucken") {
		t.Fatalf("ambiguous (%d): %s", code, errOut)
	}
	if len(fake.Writes()) != 0 {
		t.Errorf("writes: %v", fake.Writes())
	}
}

func TestShowRendersContent(t *testing.T) {
	fake := setup(t)
	id := fake.AddTask(fakenotion.Task{Title: "Docs", Assignees: []string{fakenotion.Me}, Leads: []string{fakenotion.Sam}})
	fake.AddBlocks(id, blk("to_do", "write README"))
	skuld(t, "ls")
	out, errOut, code := skuld(t, "show", word(t, id))
	if code != 0 || !strings.Contains(out, "Docs") || !strings.Contains(out, "Sam Sample") || !strings.Contains(out, "☐ write README") {
		t.Fatalf("show (%d): %s %s", code, out, errOut)
	}
}
