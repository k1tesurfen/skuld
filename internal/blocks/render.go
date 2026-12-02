package blocks

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/k1tesurfen/skuld/internal/notion"
)

// Line is one rendered terminal line.
type Line struct {
	Text  string // styled
	Block string // ID of the block this line belongs to
}

// Ref is a block in reading order with the index of its first line, for cursor navigation.
type Ref struct {
	ID      string
	Line    int
	ToDo    bool
	Checked bool
}

// Doc is a rendered page.
type Doc struct {
	Lines  []Line
	Blocks []Ref
}

var (
	sH1     = lipgloss.NewStyle().Foreground(lipgloss.Color("4")).Bold(true).Underline(true)
	sH2     = lipgloss.NewStyle().Foreground(lipgloss.Color("4")).Bold(true)
	sH3     = lipgloss.NewStyle().Bold(true)
	sMuted  = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	sMarker = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	sDone   = lipgloss.NewStyle().Foreground(lipgloss.Color("8")).Strikethrough(true)
	sCode   = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	sQuote  = lipgloss.NewStyle().Italic(true)
	sBox    = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
)

// Render turns blocks into terminal lines wrapped to width (0 = no wrapping). Toggles are shown
// expanded; media and child pages as one muted line.
func Render(bs []notion.Block, width int) Doc {
	if width <= 0 {
		width = 1 << 16
	}
	r := &renderer{width: max(width, 12)}
	r.blocks(bs, 0)
	// No trailing blank lines.
	for len(r.doc.Lines) > 0 && strings.TrimSpace(ansi.Strip(r.doc.Lines[len(r.doc.Lines)-1].Text)) == "" {
		r.doc.Lines = r.doc.Lines[:len(r.doc.Lines)-1]
	}
	return r.doc
}

type renderer struct {
	width int
	doc   Doc
}

func (r *renderer) blank(id string) {
	if n := len(r.doc.Lines); n > 0 && strings.TrimSpace(ansi.Strip(r.doc.Lines[n-1].Text)) != "" {
		r.doc.Lines = append(r.doc.Lines, Line{Block: id})
	}
}

// emit wraps text and adds it with a marker on the first line and a hanging indent.
func (r *renderer) emit(b notion.Block, indent int, marker, text string) {
	pad := strings.Repeat("  ", indent)
	mw := lipgloss.Width(marker)
	avail := max(8, r.width-len(pad)-mw)
	r.doc.Blocks = append(r.doc.Blocks, Ref{ID: b.ID, Line: len(r.doc.Lines), ToDo: b.Type == "to_do", Checked: b.Content.Checked})
	lines := strings.Split(ansi.Wrap(text, avail, " "), "\n")
	for i, l := range lines {
		lead := strings.Repeat(" ", mw)
		if i == 0 {
			lead = marker
		}
		r.doc.Lines = append(r.doc.Lines, Line{Text: pad + lead + l, Block: b.ID})
	}
}

func (r *renderer) blocks(bs []notion.Block, indent int) {
	num := 0
	for _, b := range bs {
		if b.Type == "numbered_list_item" {
			num++
		} else {
			num = 0
		}
		r.block(b, indent, num)
	}
}

func (r *renderer) block(b notion.Block, indent, num int) {
	c := b.Content
	text := Inline(c.RichText)
	kids := indent + 1
	switch b.Type {
	case "paragraph":
		if strings.TrimSpace(notion.Plain(c.RichText)) == "" {
			r.doc.Lines = append(r.doc.Lines, Line{Block: b.ID})
			r.doc.Blocks = append(r.doc.Blocks, Ref{ID: b.ID, Line: len(r.doc.Lines) - 1})
		} else {
			r.emit(b, indent, "", text)
		}
	case "heading_1", "heading_2", "heading_3":
		r.blank(b.ID)
		st := map[string]lipgloss.Style{"heading_1": sH1, "heading_2": sH2, "heading_3": sH3}[b.Type]
		r.emit(b, indent, "", st.Render(notion.Plain(c.RichText)))
	case "bulleted_list_item":
		r.emit(b, indent, sMarker.Render("•")+" ", text)
	case "numbered_list_item":
		r.emit(b, indent, sMarker.Render(fmt.Sprintf("%d.", num))+" ", text)
	case "to_do":
		if c.Checked {
			r.emit(b, indent, sBox.Render("☑")+" ", sDone.Render(notion.Plain(c.RichText)))
		} else {
			r.emit(b, indent, sBox.Render("☐")+" ", text)
		}
	case "toggle":
		r.emit(b, indent, sMarker.Render("▾")+" ", text)
	case "quote":
		r.emit(b, indent, sMuted.Render("│")+" ", sQuote.Render(text))
	case "callout":
		icon := "💡"
		if c.Icon != nil && c.Icon.Emoji != "" {
			icon = c.Icon.Emoji
		}
		r.emit(b, indent, icon+" ", text)
	case "code":
		r.blank(b.ID)
		lang := c.Language
		if lang == "" || lang == "plain text" {
			lang = "code"
		}
		r.doc.Blocks = append(r.doc.Blocks, Ref{ID: b.ID, Line: len(r.doc.Lines)})
		pad := strings.Repeat("  ", indent)
		r.doc.Lines = append(r.doc.Lines, Line{Text: pad + sMuted.Render("╭ "+lang), Block: b.ID})
		for _, l := range strings.Split(notion.Plain(c.RichText), "\n") {
			r.doc.Lines = append(r.doc.Lines, Line{Text: pad + sMuted.Render("│ ") + sCode.Render(l), Block: b.ID})
		}
		r.doc.Lines = append(r.doc.Lines, Line{Text: pad + sMuted.Render("╰"), Block: b.ID})
	case "divider":
		r.emit(b, indent, "", sMuted.Render(strings.Repeat("─", min(r.width-2*indent, 40))))
	case "image", "video", "file", "pdf", "audio":
		label := strings.TrimSpace(notion.Plain(c.Caption))
		if label == "" {
			label = c.Name
		}
		if label == "" && c.External != nil {
			label = c.External.URL
		}
		icon := map[string]string{"image": "🖼", "video": "🎞", "file": "📎", "pdf": "📄", "audio": "🔊"}[b.Type]
		r.emit(b, indent, "", sMuted.Render(strings.TrimSpace(icon+" "+b.Type+" "+label)))
	case "bookmark", "embed", "link_preview":
		r.emit(b, indent, "", sMuted.Render("🔗 ")+underline(c.URL))
	case "child_page":
		r.emit(b, indent, "", sMuted.Render("📄 ")+c.Title)
	case "child_database":
		r.emit(b, indent, "", sMuted.Render("🗃 ")+c.Title)
	case "equation":
		r.emit(b, indent, "", sCode.Render(c.Expression))
	case "table":
		kids = indent
		r.blank(b.ID)
	case "table_row":
		var cells []string
		for _, cell := range c.Cells {
			cells = append(cells, Inline(cell))
		}
		r.emit(b, indent, "", strings.Join(cells, sMuted.Render(" │ ")))
	case "column_list", "column", "synced_block", "template":
		kids = indent
	case "table_of_contents", "breadcrumb":
		return
	default:
		r.emit(b, indent, "", sMuted.Render("["+strings.ReplaceAll(b.Type, "_", " ")+"]"))
	}
	r.blocks(b.Children, kids)
	if b.Type == "table" {
		r.blank(b.ID)
	}
}

func underline(s string) string { return lipgloss.NewStyle().Underline(true).Render(s) }

// Inline renders rich text with its annotations (bold, italic, code, strikethrough, links
// underlined, colours).
func Inline(rt []notion.RichText) string {
	var b strings.Builder
	for _, t := range rt {
		st := lipgloss.NewStyle()
		a := t.Annotations
		if a.Bold {
			st = st.Bold(true)
		}
		if a.Italic {
			st = st.Italic(true)
		}
		if a.Strikethrough {
			st = st.Strikethrough(true)
		}
		if a.Underline || t.Href != "" {
			st = st.Underline(true)
		}
		if a.Code {
			st = st.Foreground(lipgloss.Color("3"))
		} else if a.Color != "" && a.Color != "default" {
			st = st.Foreground(Color(a.Color))
		}
		// Render each line separately so styles don't swallow newlines.
		parts := strings.Split(t.PlainText, "\n")
		for i, p := range parts {
			if i > 0 {
				b.WriteString("\n")
			}
			if p != "" {
				b.WriteString(st.Render(p))
			}
		}
	}
	return b.String()
}

// PlainLines renders blocks as unstyled markdown-like lines (for --json and tests).
func PlainLines(bs []notion.Block) []string {
	out := []string{}
	var walk func(bs []notion.Block, indent string)
	walk = func(bs []notion.Block, indent string) {
		num := 0
		for _, b := range bs {
			c := b.Content
			text := notion.Plain(c.RichText)
			if b.Type == "numbered_list_item" {
				num++
			} else {
				num = 0
			}
			switch b.Type {
			case "heading_1":
				text = "# " + text
			case "heading_2":
				text = "## " + text
			case "heading_3":
				text = "### " + text
			case "bulleted_list_item":
				text = "- " + text
			case "numbered_list_item":
				text = fmt.Sprintf("%d. %s", num, text)
			case "to_do":
				box := "[ ] "
				if c.Checked {
					box = "[x] "
				}
				text = "- " + box + text
			case "toggle":
				text = "▾ " + text
			case "quote":
				text = "> " + text
			case "code":
				text = "```" + c.Language + "\n" + text + "\n```"
			case "divider":
				text = "---"
			case "image", "video", "file", "pdf", "audio":
				text = "[" + b.Type + "] " + notion.Plain(c.Caption)
			case "bookmark", "embed", "link_preview":
				text = c.URL
			case "child_page", "child_database":
				text = "[page] " + c.Title
			case "table_row":
				var cells []string
				for _, cell := range c.Cells {
					cells = append(cells, notion.Plain(cell))
				}
				text = "| " + strings.Join(cells, " | ") + " |"
			}
			if b.Type != "table" && b.Type != "column_list" && b.Type != "column" {
				out = append(out, indent+text)
			}
			sub := indent + "  "
			if b.Type == "table" || b.Type == "column_list" || b.Type == "column" || b.Type == "synced_block" {
				sub = indent
			}
			walk(b.Children, sub)
		}
	}
	walk(bs, "")
	return out
}
