// Package handles gives every open task a short, stable English word ("otter") to refer to it
// on the command line. Words are kept in the local state and recycled 14 days after a task left
// my open list (Erledigt, reassigned or deleted).
package handles

import (
	_ "embed"
	"hash/fnv"
	"strings"
	"time"
)

//go:embed words.txt
var raw string

// Words is the embedded list: lowercase a–z, 4–6 letters, no two within edit distance 1.
var Words = strings.Fields(raw)

// Keep is how long a word stays reserved after its task left the open list.
const Keep = 14 * 24 * time.Hour

// Handle is the word of one task. Gone is when the task was last seen leaving my open list.
type Handle struct {
	Word string    `json:"word"`
	Gone time.Time `json:"gone,omitzero"`
}

// Map maps page IDs to handles.
type Map map[string]*Handle

// Word returns the word of a task ("" if none).
func (m Map) Word(id string) string {
	if h := m[id]; h != nil {
		return h.Word
	}
	return ""
}

// Lookup returns the page ID that has word (case-insensitive).
func (m Map) Lookup(word string) (string, bool) {
	word = strings.ToLower(strings.TrimSpace(word))
	for id, h := range m {
		if h.Word == word {
			return id, true
		}
	}
	return "", false
}

// Sync brings the map up to date with the open tasks (page IDs, oldest first, so older tasks get
// their words first): open tasks keep or get a word, words of tasks no longer open are marked
// gone and freed after Keep.
func (m Map) Sync(open []string, now time.Time) {
	isOpen := map[string]bool{}
	for _, id := range open {
		isOpen[id] = true
	}
	for id, h := range m {
		switch {
		case isOpen[id]:
			h.Gone = time.Time{}
		case h.Gone.IsZero():
			h.Gone = now
		case now.Sub(h.Gone) >= Keep:
			delete(m, id)
		}
	}
	used := map[string]bool{}
	for _, h := range m {
		used[h.Word] = true
	}
	for _, id := range open {
		if m[id] != nil {
			continue
		}
		w := pick(id, used)
		used[w] = true
		m[id] = &Handle{Word: w}
	}
}

// MarkGone starts the 14 days of a task that left the open list (e.g. marked Erledigt in skuld).
func (m Map) MarkGone(id string, now time.Time) {
	if h := m[id]; h != nil && h.Gone.IsZero() {
		h.Gone = now
	}
}

// pick returns the first free word starting at a position derived from the page ID, so the same
// task tends to get the same word on every machine. If all words are taken, it uses two-word
// combinations.
func pick(id string, used map[string]bool) string {
	f := fnv.New32a()
	f.Write([]byte(strings.ReplaceAll(id, "-", "")))
	start := int(f.Sum32() % uint32(len(Words)))
	for i := range Words {
		if w := Words[(start+i)%len(Words)]; !used[w] {
			return w
		}
	}
	n := len(Words)
	for i := 0; i < n*n; i++ {
		k := (start*n + i) % (n * n)
		if w := Words[k/n] + "-" + Words[k%n]; k/n != k%n && !used[w] {
			return w
		}
	}
	return strings.ReplaceAll(id, "-", "")[:8]
}
