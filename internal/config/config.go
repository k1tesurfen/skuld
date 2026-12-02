// Package config loads and saves ~/.config/skuld/config.toml.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"text/template"
	"time"

	"github.com/BurntSushi/toml"
)

// Config is the non-secret user configuration. The Notion token lives in the Keychain.
type Config struct {
	Notion     Notion     `toml:"notion"`
	Properties Properties `toml:"properties"`
	Status     Status     `toml:"status"`
	Watcher    Watcher    `toml:"watcher"`
	Notify     Notify     `toml:"notify"`
}

// Notion identifies the task data source and the user whose tasks skuld shows.
type Notion struct {
	DataSourceID string `toml:"data_source_id"`
	Me           string `toml:"me"`
}

// Properties maps skuld's fields to Notion property IDs (URL-decoded). Names are resolved from
// the data source schema at runtime, so renaming a property in Notion doesn't break skuld.
// Figma and Drive are optional (shown as links only).
type Properties struct {
	Title    string `toml:"title"`
	Status   string `toml:"status"`
	Assignee string `toml:"assignee"`
	Lead     string `toml:"lead"`
	Due      string `toml:"due"`
	Prio     string `toml:"prio"`
	Project  string `toml:"project"`
	Figma    string `toml:"figma"`
	Drive    string `toml:"drive"`
}

// Status holds status option IDs.
type Status struct {
	DefaultNew string `toml:"default_new"`
	Done       string `toml:"done"`
}

// Watcher configures the background daemon.
type Watcher struct {
	Poll       string   `toml:"poll"`
	NudgeEvery string   `toml:"nudge_every"`
	NudgeDays  []string `toml:"nudge_days"`
	NudgeFrom  string   `toml:"nudge_from"`
	NudgeTo    string   `toml:"nudge_to"`
}

// Notify configures how notifications are delivered.
type Notify struct {
	Channel string `toml:"channel"` // auto | herdr | macos | off
	Sound   string `toml:"sound"`   // path to a sound file; "none" for silence
}

// DefaultSound is a calm macOS system sound, used when notify.sound is empty.
const DefaultSound = "/System/Library/Sounds/Tink.aiff"

// Default returns the built-in defaults (without any Notion mapping).
func Default() Config {
	return Config{
		Properties: Properties{Title: "title"},
		Watcher: Watcher{
			Poll:       "2m",
			NudgeEvery: "60m",
			NudgeDays:  []string{"mon", "tue", "wed", "thu", "fri"},
			NudgeFrom:  "08:00",
			NudgeTo:    "17:00",
		},
		Notify: Notify{Channel: "auto"},
	}
}

// Dir returns the config directory ($XDG_CONFIG_HOME/skuld or ~/.config/skuld).
func Dir() string {
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "skuld")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "skuld")
}

// Path returns the config file path.
func Path() string { return filepath.Join(Dir(), "config.toml") }

// Load reads the config file on top of the defaults. A missing file is not an error.
func Load() (Config, error) { return LoadFile(Path()) }

// LoadFile reads the given config file on top of the defaults.
func LoadFile(path string) (Config, error) {
	cfg := Default()
	_, err := toml.DecodeFile(path, &cfg)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, fmt.Errorf("read %s: %w", path, err)
	}
	return cfg, cfg.Validate()
}

// LoggedIn reports whether `skuld login` has written the Notion mapping.
func (c Config) LoggedIn() bool {
	return c.Notion.DataSourceID != "" && c.Notion.Me != "" && c.Properties.Status != "" && c.Properties.Assignee != ""
}

var hhmm = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// Validate checks durations, times and enum values.
func (c Config) Validate() error {
	var errs []string
	w := c.Watcher
	for name, v := range map[string]string{"poll": w.Poll, "nudge_every": w.NudgeEvery} {
		if d, err := time.ParseDuration(v); err != nil || d < time.Minute {
			errs = append(errs, fmt.Sprintf("watcher.%s = %q is not a duration ≥ 1m like 2m", name, v))
		}
	}
	for name, v := range map[string]string{"nudge_from": w.NudgeFrom, "nudge_to": w.NudgeTo} {
		if !hhmm.MatchString(v) {
			errs = append(errs, fmt.Sprintf("watcher.%s = %q is not HH:MM", name, v))
		}
	}
	for _, d := range w.NudgeDays {
		if _, ok := weekdays[d]; !ok {
			errs = append(errs, fmt.Sprintf("watcher.nudge_days: unknown day %q", d))
		}
	}
	switch c.Notify.Channel {
	case "auto", "herdr", "macos", "off":
	default:
		errs = append(errs, fmt.Sprintf("notify.channel = %q must be auto, herdr, macos or off", c.Notify.Channel))
	}
	if len(errs) > 0 {
		sort.Strings(errs)
		return fmt.Errorf("invalid config %s:\n  %s", Path(), strings.Join(errs, "\n  "))
	}
	return nil
}

var weekdays = map[string]time.Weekday{
	"sun": time.Sunday, "mon": time.Monday, "tue": time.Tuesday, "wed": time.Wednesday,
	"thu": time.Thursday, "fri": time.Friday, "sat": time.Saturday,
}

// PollEvery returns the watcher poll interval.
func (c Config) PollEvery() time.Duration { return mustDuration(c.Watcher.Poll, 2*time.Minute) }

// NudgeInterval returns the minimum time between two "no focus" nudges.
func (c Config) NudgeInterval() time.Duration {
	return mustDuration(c.Watcher.NudgeEvery, time.Hour)
}

func mustDuration(s string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(s); err == nil && d > 0 {
		return d
	}
	return def
}

// InNudgeWindow reports whether t is on a nudge day within [nudge_from, nudge_to).
func (c Config) InNudgeWindow(t time.Time) bool {
	day := false
	for _, d := range c.Watcher.NudgeDays {
		if weekdays[d] == t.Weekday() {
			day = true
		}
	}
	if !day {
		return false
	}
	hm := t.Format("15:04")
	return hm >= c.Watcher.NudgeFrom && hm < c.Watcher.NudgeTo
}

// SoundPath returns the sound file to play, "" for silence.
func (c Config) SoundPath() string {
	s := strings.TrimSpace(c.Notify.Sound)
	switch {
	case s == "":
		return DefaultSound
	case s == "none":
		return ""
	case strings.HasPrefix(s, "~/"):
		home, _ := os.UserHomeDir()
		return filepath.Join(home, s[2:])
	}
	return s
}

// Names are the Notion display names written as comments next to the IDs.
type Names struct {
	DataSource string
	Me         string
	Properties map[string]string // property ID → name
	Options    map[string]string // status option ID → name
}

// Save writes cfg as a commented file (used by `skuld login`). An existing file is replaced.
func Save(cfg Config, names Names) error {
	var buf bytes.Buffer
	n := func(id string) string {
		if v, ok := names.Properties[id]; ok {
			return "# " + v
		}
		return ""
	}
	o := func(id string) string {
		if v, ok := names.Options[id]; ok {
			return "# " + v
		}
		return ""
	}
	err := fileTemplate.Execute(&buf, map[string]any{"C": cfg, "N": names, "Prop": n, "Opt": o})
	if err != nil {
		return err
	}
	if _, err := toml.Decode(buf.String(), &Config{}); err != nil {
		return fmt.Errorf("generated config does not parse: %w", err)
	}
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return err
	}
	return os.WriteFile(Path(), buf.Bytes(), 0o644)
}

var fileTemplate = template.Must(template.New("config").Funcs(template.FuncMap{
	"q": func(s string) string { return fmt.Sprintf("%q", s) },
	"days": func(d []string) string {
		q := make([]string, len(d))
		for i, s := range d {
			q[i] = fmt.Sprintf("%q", s)
		}
		return "[" + strings.Join(q, ", ") + "]"
	},
}).Parse(`# skuld configuration. The Notion token is stored in the macOS Keychain, not here.
# Written by ` + "`skuld login`" + `; property and option IDs are stable when things are renamed in Notion.

[notion]
data_source_id = {{q .C.Notion.DataSourceID}}   # {{.N.DataSource}}
me = {{q .C.Notion.Me}}   # {{.N.Me}}

[properties]   # property IDs (names resolved at startup)
title = {{q .C.Properties.Title}}   {{call .Prop .C.Properties.Title}}
status = {{q .C.Properties.Status}}   {{call .Prop .C.Properties.Status}}
assignee = {{q .C.Properties.Assignee}}   {{call .Prop .C.Properties.Assignee}}
lead = {{q .C.Properties.Lead}}   {{call .Prop .C.Properties.Lead}}
due = {{q .C.Properties.Due}}   {{call .Prop .C.Properties.Due}}
prio = {{q .C.Properties.Prio}}   {{call .Prop .C.Properties.Prio}}
project = {{q .C.Properties.Project}}   {{call .Prop .C.Properties.Project}}
figma = {{q .C.Properties.Figma}}   {{call .Prop .C.Properties.Figma}}
drive = {{q .C.Properties.Drive}}   {{call .Prop .C.Properties.Drive}}

[status]   # option IDs
default_new = {{q .C.Status.DefaultNew}}   {{call .Opt .C.Status.DefaultNew}}
done = {{q .C.Status.Done}}   {{call .Opt .C.Status.Done}}

[watcher]
poll = {{q .C.Watcher.Poll}}
nudge_every = {{q .C.Watcher.NudgeEvery}}
nudge_days = {{days .C.Watcher.NudgeDays}}
nudge_from = {{q .C.Watcher.NudgeFrom}}
nudge_to = {{q .C.Watcher.NudgeTo}}

[notify]
channel = {{q .C.Notify.Channel}}   # auto | herdr | macos | off
sound = {{q .C.Notify.Sound}}   # empty: {{"` + DefaultSound + `"}} · "none": silent
`))
