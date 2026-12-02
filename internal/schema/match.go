package schema

import (
	"strings"
	"unicode"

	"github.com/sahilm/fuzzy"
)

// normalize lowercases s and drops everything but letters and digits (emoji, spaces, marks).
func normalize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// MatchStatus finds status options by a loose query ("arbeit", "feedback", "done"): exact name
// (ignoring emoji, case and spaces), then prefix, then substring, then fuzzy. "done" also
// matches the Complete group.
func (s Schema) MatchStatus(query string) []StatusOption {
	q := normalize(query)
	if q == "" {
		return nil
	}
	tiers := [4][]StatusOption{}
	for _, o := range s.Statuses {
		n := normalize(o.Name)
		switch {
		case n == q:
			tiers[0] = append(tiers[0], o)
		case strings.HasPrefix(n, q):
			tiers[1] = append(tiers[1], o)
		case strings.Contains(n, q):
			tiers[2] = append(tiers[2], o)
		}
	}
	for _, t := range tiers[:3] {
		if len(t) > 0 {
			return t
		}
	}
	if q == "done" || q == "complete" || q == "fertig" {
		for _, o := range s.Statuses {
			if o.Kind == KindDone {
				tiers[3] = append(tiers[3], o)
			}
		}
		return tiers[3]
	}
	names := make([]string, len(s.Statuses))
	for i, o := range s.Statuses {
		names[i] = normalize(o.Name)
	}
	for _, m := range fuzzy.Find(q, names) {
		tiers[3] = append(tiers[3], s.Statuses[m.Index])
	}
	return tiers[3]
}
