package cli

import (
	"os"

	"golang.org/x/term"
)

// termWidth is the width for wrapped output: the terminal width (max 100), or 0 (no wrapping)
// when stdout is not a terminal.
func termWidth() int {
	w, _, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || w <= 0 {
		return 0
	}
	return min(w, 100)
}
