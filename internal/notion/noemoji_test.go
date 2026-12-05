package notion

import "testing"

func TestNoEmoji(t *testing.T) {
	for in, want := range map[string]string{
		"🚧 In Arbeit":  "In Arbeit",
		"Erledigt ✅":   "Erledigt",
		"👀  Feedback":  "Feedback",
		"⏸️ Pausiert":  "Pausiert",
		"👩🏽‍💻 Dev":     "Dev",
		"🇩🇪 Deutsch":   "Deutsch",
		"Not started":  "Not started",
		"Größe 20°C ©": "Größe 20°C ©",
		"🔥":            "🔥",
	} {
		if got := NoEmoji(in); got != want {
			t.Errorf("NoEmoji(%q) = %q, want %q", in, got, want)
		}
	}
}
