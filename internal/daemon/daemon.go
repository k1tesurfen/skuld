// Package daemon is the background watcher (`skuld daemon run`, started by a LaunchAgent): it
// polls my open tasks, notifies about new ones and nudges when no focus task is set.
package daemon

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/k1tesurfen/skuld/internal/config"
	"github.com/k1tesurfen/skuld/internal/store"
	"github.com/k1tesurfen/skuld/internal/tasks"
)

// tickEvery is how often the loop wakes up to check whether a poll or nudge is due.
const tickEvery = 30 * time.Second

// Sender shows a notification (notify.Notifier in production).
type Sender interface {
	Send(ctx context.Context, title, body string) (string, error)
}

// Daemon watches my tasks.
type Daemon struct {
	// NewService builds the task service (reloads the config each time, so edits apply live).
	NewService func() (*tasks.Service, error)
	// NewSender builds the notifier from the current config.
	NewSender func(cfg config.Config) Sender
	Store     *store.Store
	Now       func() time.Time
	Log       *log.Logger

	// ConfigPath is watched: the service is rebuilt when the file changes (so the Keychain is
	// read once, not on every tick). Empty: rebuild on every tick.
	ConfigPath string

	lastErr map[string]string
	svc     *tasks.Service
	cfgMod  time.Time
}

// service returns the cached service, rebuilt when the config file changed or the last setup failed.
func (d *Daemon) service() (*tasks.Service, error) {
	var mod time.Time
	if d.ConfigPath != "" {
		if fi, err := os.Stat(d.ConfigPath); err == nil {
			mod = fi.ModTime()
		}
	}
	if d.svc != nil && d.ConfigPath != "" && mod.Equal(d.cfgMod) {
		return d.svc, nil
	}
	svc, err := d.NewService()
	if err != nil {
		d.svc = nil
		return nil, err
	}
	d.svc, d.cfgMod = svc, mod
	return svc, nil
}

// Run loops until ctx ends. Errors (offline, not logged in) are logged once and retried.
func (d *Daemon) Run(ctx context.Context) error {
	d.Log.Printf("watcher started")
	t := time.NewTicker(tickEvery)
	defer t.Stop()
	for {
		d.Tick(ctx)
		select {
		case <-ctx.Done():
			d.Log.Printf("watcher stopped")
			return nil
		case <-t.C:
		}
	}
}

// Tick polls if the poll interval has passed and nudges if one is due.
func (d *Daemon) Tick(ctx context.Context) {
	svc, err := d.service()
	d.logErr("setup", err)
	if err != nil {
		return
	}
	st, err := d.Store.Load()
	d.logErr("state", err)
	if err != nil {
		return
	}
	now := d.Now()
	if now.Sub(st.Watcher.LastPoll) >= svc.Cfg.PollEvery() {
		d.logErr("poll", d.Poll(ctx, svc))
	}
	d.logErr("nudge", d.Nudge(ctx, svc))
}

// Poll refreshes my open tasks (this also keeps the TUI cache current) and notifies about tasks
// not seen before. The first poll only remembers what is there.
func (d *Daemon) Poll(ctx context.Context, svc *tasks.Service) error {
	v, err := svc.Refresh(ctx, false)
	if err != nil {
		return err
	}
	var fresh []tasks.Task
	err = d.Store.Update(func(st *store.State) error {
		w := &st.Watcher
		w.LastPoll = d.Now()
		known := map[string]bool{}
		for _, t := range v.Open {
			known[t.ID] = true
			if w.Seeded && !w.Known[t.ID] && t.CreatedBy != svc.Cfg.Notion.Me {
				fresh = append(fresh, t)
			}
		}
		// Tasks that left the list are forgotten: one that comes back is on my plate again.
		w.Known, w.Seeded = known, true
		return nil
	})
	if err != nil || len(fresh) == 0 {
		return err
	}
	title, body := newTasksMessage(v, fresh)
	via, err := d.NewSender(svc.Cfg).Send(ctx, title, body)
	if err == nil {
		d.Log.Printf("notified (%s): %s", via, title)
	}
	return err
}

// newTasksMessage is "New task · <title>" / "<project> · from <creator>", or one summary for
// several tasks (herdr rate-limits rapid toasts).
func newTasksMessage(v tasks.View, fresh []tasks.Task) (string, string) {
	if len(fresh) == 1 {
		t := fresh[0]
		var parts []string
		if p := v.ProjectNames(t); len(p) > 0 {
			parts = append(parts, strings.Join(p, ", "))
		}
		if n := v.Users[t.CreatedBy]; n != "" {
			parts = append(parts, "from "+n)
		}
		return "New task · " + t.Title, strings.Join(parts, " · ")
	}
	var titles []string
	for _, t := range fresh {
		titles = append(titles, t.Title)
	}
	return fmt.Sprintf("%d new tasks", len(fresh)), strings.Join(titles, " · ")
}

// Nudge reminds me to pick a focus task: within the nudge window, when no focus is set, there
// are open tasks, and the last nudge is at least nudge_every ago.
func (d *Daemon) Nudge(ctx context.Context, svc *tasks.Service) error {
	now := d.Now()
	if !svc.Cfg.InNudgeWindow(now) {
		return nil
	}
	v, err := svc.View()
	if err != nil {
		return err
	}
	if _, ok := v.FocusTask(); ok || len(v.Open) == 0 {
		return nil
	}
	st, err := d.Store.Load()
	if err != nil {
		return err
	}
	if now.Sub(st.Watcher.LastNudge) < svc.Cfg.NudgeInterval() {
		return nil
	}
	if _, err := d.NewSender(svc.Cfg).Send(ctx, "No focus set", "Pick one with skuld (f in the list, or skuld focus <word>)"); err != nil {
		return err
	}
	d.Log.Printf("nudged: no focus set")
	return d.Store.Update(func(st *store.State) error {
		st.Watcher.LastNudge = now
		return nil
	})
}

// logErr logs an error once until it changes or clears, so an outage doesn't flood the log.
func (d *Daemon) logErr(what string, err error) {
	if d.lastErr == nil {
		d.lastErr = map[string]string{}
	}
	if err == nil {
		if d.lastErr[what] != "" {
			d.Log.Printf("%s: ok again", what)
		}
		delete(d.lastErr, what)
		return
	}
	if msg := err.Error(); msg != d.lastErr[what] {
		d.Log.Printf("%s: %s", what, msg)
		d.lastErr[what] = msg
	}
}
