package blocks

import (
	"flag"
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/k1tesurfen/skuld/internal/notion"
)

var update = flag.Bool("update", false, "rewrite golden files")

func rt(s string) []notion.RichText { return []notion.RichText{{Type: "text", PlainText: s}} }

func blk(id, typ, text string, kids ...notion.Block) notion.Block {
	return notion.Block{ID: id, Type: typ, Content: notion.BlockContent{RichText: rt(text)}, Children: kids, HasChildren: len(kids) > 0}
}

func sample() []notion.Block {
	todo := blk("t2", "to_do", "Entwurf v2")
	todo.Content.Checked = true
	code := blk("c1", "code", "make install\nskuld ls")
	code.Content.Language = "shell"
	img := notion.Block{ID: "i1", Type: "image", Content: notion.BlockContent{Caption: rt("Logo draft")}}
	callout := blk("co", "callout", "Remember the client call")
	callout.Content.Icon = &notion.Icon{Type: "emoji", Emoji: "📞"}
	bold := notion.Block{ID: "p2", Type: "paragraph", Content: notion.BlockContent{RichText: []notion.RichText{
		{Type: "text", PlainText: "Mixed "}, {Type: "text", PlainText: "bold", Annotations: notion.Annotations{Bold: true}},
		{Type: "text", PlainText: " and a link", Href: "https://example.com"},
	}}}
	table := notion.Block{ID: "tb", Type: "table", HasChildren: true, Children: []notion.Block{
		{ID: "r1", Type: "table_row", Content: notion.BlockContent{Cells: [][]notion.RichText{rt("Colour"), rt("Hex")}}},
		{ID: "r2", Type: "table_row", Content: notion.BlockContent{Cells: [][]notion.RichText{rt("Blue"), rt("#00f")}}},
	}}
	return []notion.Block{
		blk("h1", "heading_2", "Farben"),
		blk("p1", "paragraph", "A long paragraph that should wrap nicely at the given width without breaking words apart."),
		blk("t1", "to_do", "Primärfarbe prüfen"),
		todo,
		blk("b1", "bulleted_list_item", "Bullet", blk("b2", "bulleted_list_item", "Nested bullet")),
		blk("n1", "numbered_list_item", "One"),
		blk("n2", "numbered_list_item", "Two"),
		blk("tg", "toggle", "Details", blk("tp", "paragraph", "Inside the toggle")),
		blk("q1", "quote", "A quote"),
		callout,
		code,
		{ID: "d1", Type: "divider"},
		img,
		bold,
		table,
		blk("e1", "paragraph", ""),
		{ID: "u1", Type: "unsupported"},
	}
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := "testdata/" + name
	if *update {
		os.WriteFile(path, []byte(got), 0o644)
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/blocks -update)", err)
	}
	if string(want) != got {
		t.Errorf("%s differs:\n--- got\n%s\n--- want\n%s", name, got, want)
	}
}

func TestRenderGolden(t *testing.T) {
	doc := Render(sample(), 40)
	var b strings.Builder
	for _, l := range doc.Lines {
		b.WriteString(ansi.Strip(l.Text) + "\n")
	}
	golden(t, "render.txt", b.String())
}

func TestPlainGolden(t *testing.T) {
	golden(t, "plain.txt", strings.Join(PlainLines(sample()), "\n")+"\n")
}

func TestBlockRefs(t *testing.T) {
	doc := Render(sample(), 40)
	var todos []Ref
	for _, r := range doc.Blocks {
		if r.ToDo {
			todos = append(todos, r)
		}
	}
	if len(todos) != 2 || todos[0].ID != "t1" || todos[0].Checked || !todos[1].Checked {
		t.Fatalf("to-dos %+v", todos)
	}
	if !strings.Contains(ansi.Strip(doc.Lines[todos[0].Line].Text), "Primärfarbe") {
		t.Errorf("ref line %d is %q", todos[0].Line, doc.Lines[todos[0].Line].Text)
	}
	for _, l := range doc.Lines {
		if w := ansi.StringWidth(l.Text); w > 40 {
			t.Errorf("line wider than 40 (%d): %q", w, ansi.Strip(l.Text))
		}
	}
}
