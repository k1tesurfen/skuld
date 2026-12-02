package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDefaultsValid(t *testing.T) {
	if err := Default().Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateRejectsBadValues(t *testing.T) {
	c := Default()
	c.Watcher.Poll = "10s"
	c.Watcher.NudgeFrom = "8"
	c.Watcher.NudgeDays = []string{"mon", "funday"}
	c.Notify.Channel = "pigeon"
	err := c.Validate()
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"watcher.poll", "watcher.nudge_from", "funday", "notify.channel"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q: %v", want, err)
		}
	}
}

func TestNudgeWindow(t *testing.T) {
	c := Default()
	at := func(s string) time.Time {
		tm, _ := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
		return tm
	}
	cases := map[string]bool{
		"2026-12-02 07:59": false, // Wednesday
		"2026-12-02 08:00": true,
		"2026-12-02 16:59": true,
		"2026-12-02 17:00": false,
		"2026-12-05 10:00": false, // Saturday
	}
	for s, want := range cases {
		if got := c.InNudgeWindow(at(s)); got != want {
			t.Errorf("%s: %v, want %v", s, got, want)
		}
	}
}

func TestSaveRoundTrip(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	c := Default()
	c.Notion = Notion{DataSourceID: "ds-1", Me: "me-1"}
	c.Properties = Properties{Title: "title", Status: "st", Assignee: "MW}A", Lead: "ld", Due: "du", Prio: "pr", Project: "VbY?"}
	c.Status = Status{DefaultNew: "XaM{", Done: `\e|D`}
	err := Save(c, Names{DataSource: "Tasks", Me: "Me", Properties: map[string]string{"MW}A": "zuständig"}, Options: map[string]string{"XaM{": "Open ‼️"}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Properties != c.Properties || got.Status != c.Status || got.Notion != c.Notion {
		t.Errorf("round trip: %+v", got)
	}
	data, _ := os.ReadFile(filepath.Join(Dir(), "config.toml"))
	if !strings.Contains(string(data), "# zuständig") || !strings.Contains(string(data), "# Open ‼️") {
		t.Errorf("names missing as comments:\n%s", data)
	}
	if !got.LoggedIn() {
		t.Error("LoggedIn false")
	}
}

func TestSoundPath(t *testing.T) {
	c := Default()
	if c.SoundPath() != DefaultSound {
		t.Error("default sound")
	}
	c.Notify.Sound = "none"
	if c.SoundPath() != "" {
		t.Error("none")
	}
}
