package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/sahilm/fuzzy"
)

// popup is a modal: it gets all keys until it reports done.
type popup interface {
	title() string
	footer() string
	lines(w int) []string
	update(msg tea.KeyMsg) (cmd tea.Cmd, done bool)
}

// The cursor never blinks: calm UI.
func newInput(value, placeholder string) textinput.Model {
	in := textinput.New()
	in.Prompt = ""
	in.Placeholder = placeholder
	in.SetValue(value)
	in.CursorEnd()
	in.Cursor.SetMode(cursor.CursorStatic)
	in.Focus()
	return in
}

// ---- picker ----

type pickItem struct {
	label   string
	value   string
	header  bool // a group heading, not selectable
	checked bool
	note    string // muted text after the label
}

// picker is a filterable list. Single: enter picks the highlighted item. Multi: space toggles,
// enter saves the checked set.
type picker struct {
	name   string
	items  []pickItem
	multi  bool
	input  textinput.Model
	cursor int // index into visible()
	onPick func(values []string) tea.Cmd
}

func newPicker(title string, items []pickItem, multi bool, onPick func([]string) tea.Cmd) *picker {
	p := &picker{name: title, items: items, multi: multi, input: newInput("", "type to filter"), onPick: onPick}
	// Start on the (first) current item.
	for i, it := range p.visible() {
		if p.items[it].checked && !p.multi {
			p.cursor = i
			break
		}
	}
	p.skipHeaders(1)
	return p
}

func (p *picker) title() string { return p.name }

func (p *picker) footer() string {
	if p.multi {
		return "space toggle · enter save · esc cancel"
	}
	return "enter pick · esc cancel"
}

// visible returns the indices of the items matching the filter (headers only without filter).
func (p *picker) visible() []int {
	q := strings.TrimSpace(p.input.Value())
	var out []int
	if q == "" {
		for i := range p.items {
			out = append(out, i)
		}
		return out
	}
	var idx []int
	var labels []string
	for i, it := range p.items {
		if !it.header {
			idx = append(idx, i)
			labels = append(labels, it.label)
		}
	}
	// Substring matches first (in list order), then fuzzy ones.
	seen := map[int]bool{}
	for j, l := range labels {
		if strings.Contains(strings.ToLower(l), strings.ToLower(q)) {
			out = append(out, idx[j])
			seen[idx[j]] = true
		}
	}
	for _, m := range fuzzy.Find(q, labels) {
		if !seen[idx[m.Index]] {
			out = append(out, idx[m.Index])
		}
	}
	return out
}

func (p *picker) skipHeaders(dir int) {
	vis := p.visible()
	if len(vis) == 0 {
		p.cursor = 0
		return
	}
	p.cursor = clamp(p.cursor, 0, len(vis)-1)
	for i := 0; i < len(vis) && p.items[vis[p.cursor]].header; i++ {
		next := p.cursor + dir
		if next < 0 || next >= len(vis) {
			dir = -dir
			next = p.cursor + dir
		}
		p.cursor = clamp(next, 0, len(vis)-1)
	}
}

func (p *picker) current() (int, bool) {
	vis := p.visible()
	if p.cursor < 0 || p.cursor >= len(vis) || p.items[vis[p.cursor]].header {
		return 0, false
	}
	return vis[p.cursor], true
}

func (p *picker) update(msg tea.KeyMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "esc":
		return nil, true
	case "up", "ctrl+p", "ctrl+k":
		p.cursor--
		p.skipHeaders(-1)
		return nil, false
	case "down", "ctrl+n", "ctrl+j", "tab":
		p.cursor++
		p.skipHeaders(1)
		return nil, false
	case " ":
		if p.multi {
			if i, ok := p.current(); ok {
				p.items[i].checked = !p.items[i].checked
			}
			return nil, false
		}
	case "enter":
		if p.multi {
			var vals []string
			for _, it := range p.items {
				if it.checked && !it.header {
					vals = append(vals, it.value)
				}
			}
			return p.onPick(vals), true
		}
		if i, ok := p.current(); ok {
			return p.onPick([]string{p.items[i].value}), true
		}
		return nil, false
	}
	var c tea.Cmd
	p.input, c = p.input.Update(msg)
	p.cursor = 0
	p.skipHeaders(1)
	return c, false
}

const pickerRows = 14

func (p *picker) lines(w int) []string {
	out := []string{sMuted.Render("/ ") + p.input.View(), ""}
	vis := p.visible()
	if len(vis) == 0 {
		return append(out, sMuted.Render("nothing matches"))
	}
	off := clamp(p.cursor-pickerRows/2, 0, len(vis)-pickerRows)
	for i := off; i < min(len(vis), off+pickerRows); i++ {
		it := p.items[vis[i]]
		if it.header {
			out = append(out, sSection.Render(it.label))
			continue
		}
		mark := "  "
		switch {
		case p.multi && it.checked:
			mark = sOK.Render("☑ ")
		case p.multi:
			mark = sMuted.Render("☐ ")
		case it.checked:
			mark = sOK.Render("✓ ")
		}
		line := mark + it.label
		if it.note != "" {
			line += "  " + sMuted.Render(it.note)
		}
		line = clip(line, w)
		if i == p.cursor {
			line = sSelOn.Render(pad(clip(stripStyles(line), w), w))
		}
		out = append(out, line)
	}
	if len(vis) > pickerRows {
		out = append(out, sMuted.Render(itoa(p.cursor+1)+" of "+itoa(len(vis))))
	}
	return out
}

// ---- prompt ----

// prompt asks for one line. submit validates and returns the command; an error keeps it open.
type prompt struct {
	name   string
	hint   string
	input  textinput.Model
	err    string
	submit func(value string) (tea.Cmd, error)
}

func newPrompt(title, value, hint string, submit func(string) (tea.Cmd, error)) *prompt {
	return &prompt{name: title, hint: hint, input: newInput(value, ""), submit: submit}
}

func (p *prompt) title() string  { return p.name }
func (p *prompt) footer() string { return "enter save · esc cancel" }

func (p *prompt) update(msg tea.KeyMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "esc":
		return nil, true
	case "enter":
		cmd, err := p.submit(strings.TrimSpace(p.input.Value()))
		if err != nil {
			p.err = err.Error()
			return nil, false
		}
		return cmd, true
	}
	p.err = ""
	var c tea.Cmd
	p.input, c = p.input.Update(msg)
	return c, false
}

func (p *prompt) lines(w int) []string {
	p.input.Width = max(10, w-1)
	out := []string{p.input.View()}
	if p.hint != "" {
		out = append(out, "")
		out = append(out, wrapMuted(p.hint, w)...)
	}
	if p.err != "" {
		out = append(out, "", sErr.Render(clip(p.err, w)))
	}
	return out
}

func wrapMuted(s string, w int) []string {
	var out []string
	for _, l := range wrap(s, w) {
		out = append(out, sMuted.Render(l))
	}
	return out
}

// ---- note ----

// note is a multi-line editor: ctrl+s saves, esc cancels (twice if there is text).
type note struct {
	name    string
	area    textarea.Model
	confirm bool // esc pressed once with text
	submit  func(text string) tea.Cmd
}

func newNote(title string, submit func(string) tea.Cmd) *note {
	a := textarea.New()
	a.ShowLineNumbers = false
	a.Prompt = ""
	a.Placeholder = "Write a note… (one paragraph per line)"
	a.Cursor.SetMode(cursor.CursorStatic)
	a.CharLimit = 0
	a.SetHeight(8)
	a.Focus()
	return &note{name: title, area: a, submit: submit}
}

func (n *note) title() string { return n.name }
func (n *note) footer() string {
	if n.confirm {
		return "esc again to discard · ctrl+s save"
	}
	return "ctrl+s save · esc cancel"
}

func (n *note) update(msg tea.KeyMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "ctrl+s":
		if strings.TrimSpace(n.area.Value()) == "" {
			return nil, true
		}
		return n.submit(n.area.Value()), true
	case "esc":
		if strings.TrimSpace(n.area.Value()) == "" || n.confirm {
			return nil, true
		}
		n.confirm = true
		return nil, false
	}
	n.confirm = false
	var c tea.Cmd
	n.area, c = n.area.Update(msg)
	return c, false
}

func (n *note) lines(w int) []string {
	n.area.SetWidth(max(10, w))
	return strings.Split(n.area.View(), "\n")
}
