// Package blocks renders Notion blocks as styled terminal text, and maps Notion colours to the
// 16 ANSI colours (so skuld follows the terminal's colour scheme, like moco-cli).
package blocks

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/k1tesurfen/skuld/internal/schema"
)

// Color maps a Notion colour name ("green", "orange_background", …) to an ANSI colour.
func Color(notion string) lipgloss.TerminalColor {
	switch strings.TrimSuffix(notion, "_background") {
	case "red":
		return lipgloss.Color("1")
	case "green":
		return lipgloss.Color("2")
	case "yellow", "orange", "brown":
		return lipgloss.Color("3")
	case "blue":
		return lipgloss.Color("4")
	case "purple", "pink":
		return lipgloss.Color("5")
	case "gray", "default", "":
		return lipgloss.Color("4")
	}
	return lipgloss.NoColor{}
}

// Glyph is the status symbol of a group: ○ to do, ◐ in progress, ✓ complete.
func Glyph(k schema.Kind) string {
	switch k {
	case schema.KindProgress:
		return "◐"
	case schema.KindDone:
		return "✓"
	}
	return "○"
}

// StatusGlyph renders the glyph in the option's colour.
func StatusGlyph(k schema.Kind, notionColor string) string {
	return lipgloss.NewStyle().Foreground(Color(notionColor)).Render(Glyph(k))
}
