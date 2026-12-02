// Package store keeps local files in ~/.local/state/skuld: state.json (focus, word handles,
// seen tasks, watcher state) and cache.json (tasks, projects, users, page content). Access goes
// through a file lock so the CLI, the TUI and the daemon don't clobber each other.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/k1tesurfen/skuld/internal/handles"
)

// State is what skuld remembers locally (never sent to Notion).
type State struct {
	// Focus is the page ID of the one local focus task ("" = none).
	Focus string `json:"focus,omitempty"`
	// Handles maps page IDs to their word handles.
	Handles handles.Map `json:"handles,omitempty"`
	// Seen holds the page IDs the TUI cursor has been on (no "new" dot any more).
	Seen map[string]bool `json:"seen,omitempty"`
	// SeenSeeded is set once the tasks present at the first start were marked as seen.
	SeenSeeded bool `json:"seen_seeded,omitempty"`
	// Watcher is the daemon's state.
	Watcher Watcher `json:"watcher"`
}

// Watcher is the daemon's memory between polls.
type Watcher struct {
	// Known are the page IDs already reported (or present at the first poll).
	Known     map[string]bool `json:"known,omitempty"`
	Seeded    bool            `json:"seeded,omitempty"`
	LastPoll  time.Time       `json:"last_poll,omitzero"`
	LastNudge time.Time       `json:"last_nudge,omitzero"`
}

// Dir returns the state directory ($XDG_STATE_HOME/skuld or ~/.local/state/skuld).
func Dir() string {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "skuld")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "skuld")
}

// Store reads and writes the files in one directory.
type Store struct{ dir string }

// New returns a store in the default directory.
func New() *Store { return &Store{dir: Dir()} }

// NewAt returns a store in dir (tests).
func NewAt(dir string) *Store { return &Store{dir: dir} }

// Load returns a snapshot of the state.
func (s *Store) Load() (State, error) {
	var st State
	err := s.withLock(func() error { return s.read("state.json", &st) })
	return st, err
}

// Update loads the state, applies fn and writes it back atomically, under an exclusive lock.
func (s *Store) Update(fn func(*State) error) error {
	return s.withLock(func() error {
		var st State
		if err := s.read("state.json", &st); err != nil {
			return err
		}
		if err := fn(&st); err != nil {
			return err
		}
		return s.write("state.json", st)
	})
}

// LoadCache reads cache.json into v. A missing or unreadable cache leaves v unchanged and is
// not an error (the cache is only a speed-up).
func (s *Store) LoadCache(v any) {
	_ = s.withLock(func() error {
		if err := s.read("cache.json", v); err != nil {
			_ = os.Remove(filepath.Join(s.dir, "cache.json"))
		}
		return nil
	})
}

// UpdateCache loads cache.json into v, applies fn and writes v back, under the lock.
func (s *Store) UpdateCache(v any, fn func() error) error {
	return s.withLock(func() error {
		_ = s.read("cache.json", v)
		if err := fn(); err != nil {
			return err
		}
		return s.write("cache.json", v)
	})
}

func (s *Store) withLock(fn func() error) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(s.dir, "state.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("lock state: %w", err)
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return fn()
}

func (s *Store) read(name string, v any) error {
	path := filepath.Join(s.dir, name)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	return nil
}

func (s *Store) write(name string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, name+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(s.dir, name))
}
