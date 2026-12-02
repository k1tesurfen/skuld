package handles

import (
	"fmt"
	"regexp"
	"testing"
	"time"
)

func TestWordList(t *testing.T) {
	if len(Words) < 500 {
		t.Errorf("only %d words", len(Words))
	}
	re := regexp.MustCompile(`^[a-z]{4,6}$`)
	seen := map[string]bool{}
	for _, w := range Words {
		if !re.MatchString(w) {
			t.Errorf("bad word %q", w)
		}
		if seen[w] {
			t.Errorf("duplicate %q", w)
		}
		seen[w] = true
	}
	for i, a := range Words {
		for _, b := range Words[i+1:] {
			if editDistance1(a, b) {
				t.Errorf("%q and %q are within edit distance 1", a, b)
			}
		}
	}
}

func editDistance1(a, b string) bool {
	if len(a) == len(b) {
		d := 0
		for i := range a {
			if a[i] != b[i] {
				d++
			}
		}
		return d <= 1
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(b)-len(a) != 1 {
		return false
	}
	for i := range b {
		if b[:i]+b[i+1:] == a {
			return true
		}
	}
	return false
}

func TestSyncAssignsStableUniqueWords(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	m := Map{}
	ids := []string{"a1", "b2", "c3"}
	m.Sync(ids, now)
	words := map[string]bool{}
	for _, id := range ids {
		w := m.Word(id)
		if w == "" || words[w] {
			t.Fatalf("word for %s: %q (dup or empty)", id, w)
		}
		words[w] = true
	}
	first := m.Word("a1")
	m.Sync(ids, now.Add(time.Hour))
	if m.Word("a1") != first {
		t.Error("word changed on resync")
	}
	if id, ok := m.Lookup(" " + first + " "); !ok || id != "a1" {
		t.Errorf("lookup %q = %q %v", first, id, ok)
	}
}

func TestRecycleAfter14Days(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	m := Map{}
	m.Sync([]string{"a1", "b2"}, now)
	w := m.Word("a1")
	m.Sync([]string{"b2"}, now.Add(time.Hour)) // a1 done
	if m.Word("a1") != w || m["a1"].Gone.IsZero() {
		t.Fatal("word of a gone task must be kept for 14 days")
	}
	m.Sync([]string{"b2"}, now.Add(10*24*time.Hour))
	if m.Word("a1") != w {
		t.Fatal("freed too early")
	}
	m.Sync([]string{"a1", "b2"}, now.Add(11*24*time.Hour)) // reopened: keeps its word
	if m.Word("a1") != w || !m["a1"].Gone.IsZero() {
		t.Fatal("reopened task lost its word")
	}
	m.Sync([]string{"b2"}, now.Add(12*24*time.Hour))
	m.Sync([]string{"b2"}, now.Add(12*24*time.Hour+Keep))
	if m["a1"] != nil {
		t.Fatal("not freed after 14 days")
	}
}

func TestExhaustedListUsesPairs(t *testing.T) {
	m := Map{}
	var ids []string
	for i := 0; i < len(Words)+3; i++ {
		ids = append(ids, fmt.Sprintf("id-%d", i))
	}
	m.Sync(ids, time.Now())
	seen := map[string]bool{}
	for _, id := range ids {
		if w := m.Word(id); w == "" || seen[w] {
			t.Fatalf("bad word %q", w)
		}
		seen[m.Word(id)] = true
	}
}
