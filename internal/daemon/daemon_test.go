package daemon

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/k1tesurfen/skuld/internal/config"
	"github.com/k1tesurfen/skuld/internal/fakenotion"
	"github.com/k1tesurfen/skuld/internal/store"
	"github.com/k1tesurfen/skuld/internal/tasks"
)

type sent struct{ title, body string }

type fakeSender struct{ got *[]sent }

func (f fakeSender) Send(_ context.Context, title, body string) (string, error) {
	*f.got = append(*f.got, sent{title, body})
	return "test", nil
}

type env struct {
	d     *Daemon
	fake  *fakenotion.Server
	svc   *tasks.Service
	sent  []sent
	clock time.Time
	logs  bytes.Buffer
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{fake: fakenotion.New(t), clock: time.Date(2026, 12, 2, 7, 0, 0, 0, time.Local)} // Wednesday 07:00
	st := store.NewAt(t.TempDir())
	e.svc = &tasks.Service{Cfg: fakenotion.Config(), API: e.fake.Client(), Store: st, Now: func() time.Time { return e.clock }}
	e.d = &Daemon{
		NewService: func() (*tasks.Service, error) { return e.svc, nil },
		NewSender:  func(config.Config) Sender { return fakeSender{&e.sent} },
		Store:      st, Now: func() time.Time { return e.clock }, Log: log.New(&e.logs, "", 0),
	}
	return e
}

func (e *env) tick(d time.Duration) {
	e.clock = e.clock.Add(d)
	e.d.Tick(context.Background())
}

func TestFirstPollSeedsThenNotifiesNewTasks(t *testing.T) {
	e := newEnv(t)
	proj := e.fake.AddProject("Relaunch", false)
	e.fake.AddTask(fakenotion.Task{Title: "Existing", Assignees: []string{fakenotion.Me}})
	e.tick(0)
	if len(e.sent) != 0 {
		t.Fatalf("first poll must not notify: %+v", e.sent)
	}

	e.fake.AddTask(fakenotion.Task{Title: "Logo anpassen", Assignees: []string{fakenotion.Me}, Projects: []string{proj}, CreatedBy: fakenotion.Alex, Leads: []string{fakenotion.Alex}})
	e.tick(time.Minute) // poll interval (2 min) not reached
	if len(e.sent) != 0 {
		t.Fatal("polled too early")
	}
	e.tick(time.Minute)
	if len(e.sent) != 1 || e.sent[0].title != "New task · Logo anpassen" || e.sent[0].body != "Relaunch · from Alex Example" {
		t.Fatalf("sent %+v", e.sent)
	}
	e.tick(2 * time.Minute)
	if len(e.sent) != 1 {
		t.Error("notified twice")
	}

	// Two at once → one summary toast.
	e.fake.AddTask(fakenotion.Task{Title: "A", Assignees: []string{fakenotion.Me}})
	e.fake.AddTask(fakenotion.Task{Title: "B", Assignees: []string{fakenotion.Me}})
	e.fake.AddTask(fakenotion.Task{Title: "Not mine", Assignees: []string{fakenotion.Alex}})
	e.fake.AddTask(fakenotion.Task{Title: "Mine, by me", Assignees: []string{fakenotion.Me}, CreatedBy: fakenotion.Me})
	e.tick(2 * time.Minute)
	if len(e.sent) != 2 || e.sent[1].title != "2 new tasks" || !strings.Contains(e.sent[1].body, "A") {
		t.Fatalf("sent %+v", e.sent)
	}

	// Created through skuld: no toast.
	if _, err := e.svc.Create(context.Background(), "Via skuld"); err != nil {
		t.Fatal(err)
	}
	e.tick(2 * time.Minute)
	if len(e.sent) != 2 {
		t.Errorf("own task notified: %+v", e.sent[2:])
	}
	// The poll keeps the TUI cache current.
	if v, _ := e.svc.View(); len(v.Open) != 6 {
		t.Errorf("cache has %d open tasks", len(v.Open))
	}
}

func TestNudgeWindowAndInterval(t *testing.T) {
	e := newEnv(t)
	id := e.fake.AddTask(fakenotion.Task{Title: "Something", Assignees: []string{fakenotion.Me}})
	e.tick(0) // 07:00: before the window
	if len(e.sent) != 0 {
		t.Fatal("nudged before 08:00")
	}
	e.tick(time.Hour) // 08:00
	if len(e.sent) != 1 || e.sent[0].title != "No focus set" {
		t.Fatalf("sent %+v", e.sent)
	}
	e.tick(30 * time.Minute)
	if len(e.sent) != 1 {
		t.Error("nudged again within the hour")
	}
	e.tick(30 * time.Minute) // 09:00
	if len(e.sent) != 2 {
		t.Error("no hourly nudge")
	}
	e.svc.SetFocus(id)
	e.tick(time.Hour)
	if len(e.sent) != 2 {
		t.Error("nudged with a focus set")
	}
	e.svc.SetFocus("")
	e.clock = time.Date(2026, 12, 2, 17, 30, 0, 0, time.Local)
	e.tick(0)
	if len(e.sent) != 2 {
		t.Error("nudged after 17:00")
	}
	e.clock = time.Date(2026, 12, 5, 10, 0, 0, 0, time.Local) // Saturday
	e.tick(0)
	if len(e.sent) != 2 {
		t.Error("nudged on a Saturday")
	}
}

func TestErrorsAreLoggedOnce(t *testing.T) {
	e := newEnv(t)
	e.fake.Fail = func(*http.Request) int { return 503 }
	e.tick(0)
	e.tick(2 * time.Minute)
	if n := strings.Count(e.logs.String(), "poll:"); n != 1 {
		t.Errorf("poll error logged %d times:\n%s", n, e.logs.String())
	}
	e.fake.Fail = nil
	e.tick(2 * time.Minute)
	if !strings.Contains(e.logs.String(), "poll: ok again") {
		t.Errorf("recovery not logged:\n%s", e.logs.String())
	}
}
