package tui

import (
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/k1tesurfen/skuld/internal/blocks"
	"github.com/k1tesurfen/skuld/internal/dates"
	"github.com/k1tesurfen/skuld/internal/schema"
	"github.com/k1tesurfen/skuld/internal/tasks"
)

func parseDate(s string, now time.Time) (string, error) { return dates.Parse(s, now) }

func stripStyles(s string) string { return ansi.Strip(s) }

func (m *model) View() string {
	footer := m.footer()
	height := m.height - strings.Count(footer, "\n") - 1
	var screen string
	if height >= 8 && m.width >= 50 {
		screen = m.screen(height)
	} else {
		screen = sMuted.Render("Window too small.")
	}
	lines := strings.Split(screen, "\n")
	for len(lines) < height {
		lines = append(lines, "")
	}
	screen = strings.Join(lines[:max(0, height)], "\n")

	show := func(title, foot string, body []string, w int) {
		h := min(height, len(body)+2)
		screen = overlay(screen, box{title: title, footer: foot, lines: body, cursor: -1, focused: true}.render(w, h), m.width, -1)
	}
	w := clamp(m.width-8, 30, 72)
	switch {
	case m.help:
		hl, cl := helpLines(), colourLines()
		const keysW = 62
		if m.width >= keysW+54 { // side by side
			var both []string
			for i := 0; i < max(len(hl), len(cl)); i++ {
				l, r := "", ""
				if i < len(hl) {
					l = hl[i]
				}
				if i < len(cl) {
					r = cl[i]
				}
				both = append(both, pad(l, keysW)+r)
			}
			show("Keys · Colours", "any key closes", both, min(m.width, keysW+58))
		} else {
			show("Keys · Colours", "any key closes", append(append(hl, ""), cl...), min(m.width, 76))
		}
	case m.popup != nil:
		show(m.popup.title(), m.popup.footer(), m.popup.lines(w-4), w)
	}
	return screen + "\n" + footer
}

func (m *model) screen(height int) string {
	leftW := clamp(m.width*42/100, 30, 64)
	rightW := m.width - leftW

	list := m.listBox(leftW-4, height-2)
	info := m.infoLines(rightW - 4)
	infoH := clamp(len(info)+2, 5, max(5, height/2))
	contentH := height - infoH
	right := lipgloss.JoinVertical(lipgloss.Left,
		box{title: "Info", lines: info, cursor: -1}.render(rightW, infoH),
		m.contentBox(rightW-4, contentH-2).render(rightW, contentH))
	return lipgloss.JoinHorizontal(lipgloss.Top, list.render(leftW, height), right)
}

// ---- list ----

func (m *model) listBox(w, h int) box {
	n := len(m.view.Open)
	title := "Tasks (" + itoa(n) + ")"
	if m.showDone {
		title += " + done"
	}
	b := box{title: title, cursor: m.cursor, focused: m.focus == paneList, offset: &m.listOff}
	if m.filtering || m.filter.Value() != "" {
		b.footer = "/" + m.filter.Value()
		if m.filtering {
			b.footer += "▏"
		}
	}
	if len(m.list) == 0 {
		b.cursor = -1
		switch {
		case m.view.Schema == nil && m.refreshing:
			b.lines = []string{sMuted.Render("loading…")}
		case m.filter.Value() != "":
			b.lines = []string{sMuted.Render("nothing matches")}
		case m.view.Schema == nil:
			b.lines = []string{sMuted.Render("no tasks loaded yet")}
		default:
			b.lines = []string{sMuted.Render("Nothing open."), "", sMuted.Render("a adds a task")}
		}
		return b
	}
	wordW := 0
	for _, t := range m.list {
		wordW = max(wordW, len(m.view.Handles.Word(t.ID)))
	}
	for i, t := range m.list {
		b.lines = append(b.lines, m.row(t, w, wordW))
		if t.ID == m.view.Focus {
			b.fill = map[int]lipgloss.Style{i: sFocusRow}
		}
	}
	return b
}

// row renders "★• otter ◐ Title…".
func (m *model) row(t tasks.Task, w, wordW int) string {
	mark := " "
	if t.ID == m.view.Focus {
		mark = sFocus.Render("★")
	}
	dot := " "
	if m.view.IsNew(t.ID) && t.Kind != schema.KindDone {
		dot = sNew.Render("•")
	}
	word := sMuted.Render(pad(m.view.Handles.Word(t.ID), wordW))
	title := t.Title
	if t.Kind == schema.KindDone {
		title = sMuted.Render(title)
	}
	line := mark + dot + " " + word + " " + blocks.StatusGlyph(t.Kind, t.StatusColor) + " " + title
	return clip(line, w)
}

// ---- info ----

func (m *model) infoLines(w int) []string {
	t, ok := m.current()
	if !ok {
		return []string{sMuted.Render("no task selected")}
	}
	now := m.now()
	var out []string
	for _, l := range wrap(t.Title, w) {
		out = append(out, sInfoTitle.Render(l))
	}
	if p := m.view.ProjectNames(t); len(p) > 0 {
		for _, l := range wrap(strings.Join(p, " · "), w) {
			out = append(out, sInfoProject.Render(l))
		}
	}
	parts := []string{blocks.StatusGlyph(t.Kind, t.StatusColor) + " " + t.StatusName}
	if t.ID == m.view.Focus {
		parts = append([]string{sFocus.Render("★ focus")}, parts...)
	}
	if t.Due != "" {
		parts = append(parts, "due "+dates.Format(t.Due, now))
	}
	if t.PrioName != "" {
		parts = append(parts, t.PrioName)
	}
	out = append(out, strings.Join(parts, sMuted.Render(" · ")))
	people := []string{}
	if len(t.Assignees) > 0 {
		people = append(people, sMuted.Render("assignees ")+tasks.Names(t.Assignees))
	}
	if len(t.Leads) > 0 {
		people = append(people, sMuted.Render("lead ")+tasks.Names(t.Leads))
	}
	if len(people) > 0 {
		out = append(out, wrapStyled(strings.Join(people, sMuted.Render(" · ")), w)...)
	}
	stamp := "created " + dates.Stamp(t.Created, now) + " by " + m.view.UserName(t.CreatedBy)
	if m.view.EditedByPerson(t) {
		stamp += " · edited " + dates.Stamp(t.Edited, now) + " by " + m.view.UserName(t.EditedBy)
	}
	out = append(out, wrapMuted(stamp, w)...)
	var links []string
	if n := len(t.Figma); n > 0 {
		links = append(links, "Figma ("+itoa(n)+")")
	}
	if n := len(t.Drive); n > 0 {
		links = append(links, "Drive ("+itoa(n)+")")
	}
	if len(links) > 0 {
		out = append(out, sMuted.Render(strings.Join(links, " · ")+" — o opens the page"))
	}
	return out
}

func wrapStyled(s string, w int) []string { return strings.Split(ansi.Wrap(s, max(8, w), " "), "\n") }

// ---- content ----

// doc returns the rendered content of the selected task (cached per width and generation).
func (m *model) doc() *blocks.Doc {
	t, ok := m.current()
	if !ok {
		return nil
	}
	c := m.contents[t.ID]
	if c == nil || !c.loaded {
		return nil
	}
	w := m.contentWidth()
	if c.doc == nil || c.docW != w || c.docAt != c.gen {
		d := blocks.Render(c.blocks, w)
		c.doc, c.docW, c.docAt = &d, w, c.gen
	}
	return c.doc
}

func (m *model) contentWidth() int {
	leftW := clamp(m.width*42/100, 30, 64)
	return m.width - leftW - 4
}

func (m *model) contentBox(w, h int) box {
	b := box{title: "Content", cursor: -1, focused: m.focus == paneContent, offset: &m.contentOff}
	t, ok := m.current()
	if !ok {
		return b
	}
	c := m.contents[t.ID]
	doc := m.doc()
	switch {
	case c != nil && c.err != "" && doc == nil:
		b.lines = []string{sErr.Render(c.err)}
		return b
	case doc == nil:
		b.lines = []string{sMuted.Render("loading…")}
		return b
	case len(doc.Lines) == 0:
		b.lines = []string{sMuted.Render("(empty page) — n adds a note")}
		return b
	}
	for _, l := range doc.Lines {
		b.lines = append(b.lines, l.Text)
	}
	if c.loading {
		b.footer = "refreshing…"
	}
	if c.err != "" {
		b.footer = c.err
	}
	if m.focus == paneContent && len(doc.Blocks) > 0 {
		m.blockCur = clamp(m.blockCur, 0, len(doc.Blocks)-1)
		b.cursor = doc.Blocks[m.blockCur].Line
	}
	return b
}

// ---- footer ----

func (m *model) footer() string {
	var status []string
	if m.offline {
		status = append(status, sOffline.Render("OFFLINE"))
	}
	switch {
	case m.refreshing && m.refreshedAt.IsZero():
		status = append(status, sMuted.Render("cached · refreshing…"))
	case m.refreshing:
		status = append(status, sMuted.Render("refreshing…"))
	case !m.refreshedAt.IsZero():
		status = append(status, sMuted.Render("updated "+m.refreshedAt.Format("15:04")))
	case !m.view.OpenAt.IsZero():
		status = append(status, sMuted.Render("cached "+dates.Stamp(m.view.OpenAt, m.now())))
	}
	if m.busy > 0 {
		status = append(status, sWarn.Render("saving…"))
	}
	if m.undo != nil && m.now().Sub(m.undo.At) <= tasks.UndoWindow {
		status = append(status, sOK.Render(m.undo.Label)+" "+keys("u", "undo"))
	} else if m.msg != "" {
		st := map[msgKind]lipgloss.Style{msgInfo: sMuted, msgOK: sOK, msgErr: sErr}[m.msgKind]
		status = append(status, st.Render(m.msg))
	}
	line := " " + strings.Join(status, sMuted.Render(" · "))
	return clip(line, m.width) + "\n" + clip(" "+m.hints(), m.width)
}

func (m *model) hints() string {
	switch {
	case m.popup != nil:
		return ""
	case m.help:
		return keys("any key", "close help")
	case m.filtering:
		return keys("type", "filter", "↑↓", "move", "enter", "keep", "esc", "clear")
	case m.focus == paneContent:
		return keys("j/k", "block", "space", "toggle to-do", "n", "note", "tab", "list", "?", "help")
	}
	return keys("j/k", "move", "f", "focus", "s", "status", "d", "done", "a", "add", "e", "edit", "n", "note", "?", "help")
}

func helpLines() []string {
	rows := [][2]string{
		{"List", ""},
		{"j k · ↑ ↓", "move (g G top / bottom)"},
		{"tab · enter", "into the content (and back)"},
		{"/", "filter by title, project or word (esc clears)"},
		{"E", "show / hide done tasks"},
		{"r", "refresh from Notion"},
		{"Task", ""},
		{"f", "set / clear the focus (local only)"},
		{"s", "status"},
		{"d", "mark done"},
		{"D", "delete (to Notion's trash)"},
		{"u", "undo the last change (10 s)"},
		{"e", "edit title, project, people, due, prio"},
		{"n", "append a note to the page"},
		{"a", "add a task (title only)"},
		{"o", "open in Notion"},
		{"Content", ""},
		{"j k", "move between blocks"},
		{"space", "check / uncheck a to-do"},
		{"", ""},
		{"q · ctrl+c", "quit"},
	}
	var lines []string
	for _, r := range rows {
		switch {
		case r[0] == "" && r[1] == "":
			lines = append(lines, "")
		case r[1] == "":
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, sSection.Render(r[0]))
		default:
			lines = append(lines, "  "+pad(sKey.Render(r[0]), 14)+r[1])
		}
	}
	return lines
}

// colourNames are the 16 ANSI colours by the names used in code and in conversation, and what
// skuld uses them for — a shared vocabulary for talking about the look (the terminal theme
// decides the actual RGB values).
var colourNames = [16][2]string{
	{"black", "focus row text"},
	{"red", "errors, OFFLINE"},
	{"green", "focused border, focus row, ok"},
	{"yellow", "warnings, code"},
	{"blue", "muted text, borders, cursor bar, project"},
	{"magenta", ""},
	{"cyan", "task title, list markers"},
	{"white", "keys in hints"},
	{"bright black", ""},
	{"bright red", ""},
	{"bright green", ""},
	{"bright yellow", ""},
	{"bright blue", ""},
	{"bright magenta", ""},
	{"bright cyan", ""},
	{"bright white", "cursor bar text"},
}

func colourLines() []string {
	lines := []string{sSection.Render("Colours")}
	for i, c := range colourNames {
		bar := lipgloss.NewStyle().Background(lipgloss.Color(itoa(i))).Render("      ")
		lines = append(lines, padLeft(itoa(i), 2)+" "+bar+" "+pad(c[0], 15)+sMuted.Render(c[1]))
	}
	return lines
}

func padLeft(s string, w int) string {
	if n := lipgloss.Width(s); n < w {
		return strings.Repeat(" ", w-n) + s
	}
	return s
}
