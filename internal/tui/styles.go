package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Only the 16 ANSI colours, like moco-cli: the TUI follows the terminal's colour scheme.
var (
	red     = lipgloss.Color("1")
	green   = lipgloss.Color("2")
	yellow  = lipgloss.Color("3")
	blue    = lipgloss.Color("4")
	magenta = lipgloss.Color("5")
	cyan    = lipgloss.Color("6")
	grey    = lipgloss.Color("8")

	sTitle   = lipgloss.NewStyle().Foreground(blue).Bold(true)
	sSection = lipgloss.NewStyle().Foreground(blue)
	sMuted   = lipgloss.NewStyle().Foreground(grey)
	sProject = lipgloss.NewStyle().Foreground(cyan)
	// Info pane: the title gets the brighter colour so the eye lands on it, the project the calmer one.
	sInfoTitle   = lipgloss.NewStyle().Foreground(cyan).Bold(true)
	sInfoProject = lipgloss.NewStyle().Foreground(blue)
	sOK          = lipgloss.NewStyle().Foreground(green)
	sWarn        = lipgloss.NewStyle().Foreground(yellow)
	sErr         = lipgloss.NewStyle().Foreground(red)
	sOffline     = lipgloss.NewStyle().Foreground(lipgloss.Color("15")).Background(red).Bold(true).Padding(0, 1)
	sKey         = lipgloss.NewStyle().Foreground(magenta)
	sFocus       = lipgloss.NewStyle().Foreground(yellow)
	// sFocusRow makes the focus task pop: the colour of the focused panel border as background,
	// black text.
	sFocusRow = lipgloss.NewStyle().Background(green).Foreground(lipgloss.Color("0"))
	sNew      = lipgloss.NewStyle().Foreground(blue)
	sBold     = lipgloss.NewStyle().Bold(true)

	sBorder   = lipgloss.NewStyle().Foreground(grey)
	sBorderOn = lipgloss.NewStyle().Foreground(green)
	sTitleOn  = lipgloss.NewStyle().Foreground(green).Bold(true)
	sSelOn    = lipgloss.NewStyle().Background(blue).Foreground(lipgloss.Color("15")).Bold(true)
	sSelOff   = lipgloss.NewStyle().Bold(true)
)

// pad right-pads s (ANSI-aware) to width w.
func pad(s string, w int) string {
	if n := lipgloss.Width(s); n < w {
		return s + strings.Repeat(" ", w-n)
	}
	return s
}

// clip shortens a line (ANSI-aware) to width w.
func clip(s string, w int) string {
	if w <= 0 {
		return ""
	}
	return ansi.Truncate(s, w, "…")
}

// wrap word-wraps s to w cells.
func wrap(s string, w int) []string {
	return strings.Split(ansi.Wrap(s, max(8, w), " "), "\n")
}

// keys renders "a add · e edit" style hints.
func keys(pairs ...string) string {
	var parts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, sKey.Render(pairs[i])+" "+sMuted.Render(pairs[i+1]))
	}
	return strings.Join(parts, sMuted.Render(" · "))
}

func clamp(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	return max(lo, min(v, hi))
}
