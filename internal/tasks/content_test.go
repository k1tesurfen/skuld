package tasks

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/k1tesurfen/skuld/internal/fakenotion"
	"github.com/k1tesurfen/skuld/internal/notion"
)

func TestNestedToDoToggle(t *testing.T) {
	svc, fake := newTest(t)
	id := fake.AddTask(fakenotion.Task{Title: "Nested", Assignees: []string{fakenotion.Me}})
	inner := notion.Block{Type: "to_do", Content: notion.BlockContent{RichText: []notion.RichText{{Type: "text", PlainText: "inner"}}}}
	fake.AddBlocks(id, notion.Block{Type: "toggle", Children: []notion.Block{inner}})
	v, _ := svc.Refresh(ctx, false)
	blocks, err := svc.Content(ctx, v.Open[0])
	if err != nil {
		t.Fatal(err)
	}
	innerID := blocks[0].Children[0].ID
	if err := svc.SetToDo(ctx, id, innerID, true); err != nil {
		t.Fatal(err)
	}
	b, ok := svc.CachedContent(id, v.Open[0].Edited)
	if !ok || !b[0].Children[0].Content.Checked {
		t.Error("nested to-do not updated in the cache")
	}
	if err := svc.SetToDo(ctx, id, innerID, false); err != nil {
		t.Fatal(err)
	}
	if fake.Children(blocks[0].ID)[0].Content.Checked {
		t.Error("uncheck not written")
	}
}

func TestLongNoteIsSentInChunks(t *testing.T) {
	svc, fake := newTest(t)
	id := fake.AddTask(fakenotion.Task{Title: "Log", Assignees: []string{fakenotion.Me}})
	v, _ := svc.Refresh(ctx, false)
	var lines []string
	for i := 0; i < 150; i++ {
		lines = append(lines, fmt.Sprintf("line %d", i))
	}
	lines = append(lines, strings.Repeat("x", 4500)) // longer than one rich-text piece
	if err := svc.AppendNote(ctx, v.Open[0], strings.Join(lines, "\n")); err != nil {
		t.Fatal(err)
	}
	kids := fake.Children(id)
	if len(kids) != 151 || fake.Count("PATCH", "/children") != 2 {
		t.Fatalf("%d blocks in %d requests", len(kids), fake.Count("PATCH", "/children"))
	}
	if last := kids[150]; len(last.Content.RichText) != 3 || len(last.Plain()) != 4500 {
		t.Errorf("long line split into %d pieces, %d chars", len(last.Content.RichText), len(last.Plain()))
	}
}

func TestFailedWriteChangesNothing(t *testing.T) {
	svc, fake := newTest(t)
	fake.AddTask(fakenotion.Task{Title: "Keep", Assignees: []string{fakenotion.Me}, Status: fakenotion.OptWorking})
	v, _ := svc.Refresh(ctx, false)
	fake.Fail = func(r *http.Request) int {
		if r.Method == http.MethodPatch {
			return 400
		}
		return 0
	}
	if _, _, err := svc.MarkDone(ctx, v.Open[0]); err == nil {
		t.Fatal("no error")
	}
	v, _ = svc.View()
	if len(v.Open) != 1 || v.Open[0].StatusID != fakenotion.OptWorking {
		t.Error("cache changed by a failed write")
	}
	fake.Fail = func(r *http.Request) int { return 503 }
	_, _, err := svc.MarkDone(ctx, v.Open[0])
	if !notion.IsUnreachable(err) {
		t.Errorf("503 should count as unreachable: %v", err)
	}
}
