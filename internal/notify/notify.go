// Package notify shows notifications: as a herdr toast when herdr runs, otherwise as a macOS
// notification. skuld plays its own (calm) sound with afplay; herdr's sound is turned off.
package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Runner runs a command and returns its stdout (replaceable in tests).
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// Notifier delivers notifications through the configured channel.
type Notifier struct {
	Channel string // auto | herdr | macos | off
	Sound   string // sound file; "" = silent
	Herdr   string // herdr binary; found on PATH or in /opt/homebrew/bin if empty
	Run     Runner // exec by default
	// Play starts the sound (afplay in the background by default).
	Play func(path string)
}

func execRun(ctx context.Context, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).Output()
}

func playSound(path string) {
	if _, err := os.Stat(path); err != nil {
		return
	}
	if c := exec.Command("/usr/bin/afplay", path); c.Start() == nil {
		go c.Wait()
	}
}

// herdrPath finds the herdr binary: PATH first (LaunchAgents get a minimal PATH), then Homebrew.
func (n *Notifier) herdrPath() string {
	if n.Herdr != "" {
		return n.Herdr
	}
	if p, err := exec.LookPath("herdr"); err == nil {
		return p
	}
	for _, p := range []string{"/opt/homebrew/bin/herdr", "/usr/local/bin/herdr"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// Send shows a notification and returns the channel that delivered it ("herdr", "macos" or ""
// when the channel is off).
func (n *Notifier) Send(ctx context.Context, title, body string) (string, error) {
	run := n.Run
	if run == nil {
		run = execRun
	}
	var via string
	var err error
	switch n.Channel {
	case "off":
		return "", nil
	case "herdr":
		via, err = "herdr", n.herdr(ctx, run, title, body)
	case "macos":
		via, err = "macos", macos(ctx, run, title, body)
	default: // auto
		via, err = "herdr", n.herdr(ctx, run, title, body)
		if err != nil {
			via, err = "macos", macos(ctx, run, title, body)
		}
	}
	if err != nil {
		return "", err
	}
	if n.Sound != "" {
		play := n.Play
		if play == nil {
			play = playSound
		}
		play(n.Sound)
	}
	return via, nil
}

// herdr shows a toast. herdr exits 0 even when it shows nothing (e.g. rate limited); its JSON
// result says whether the toast was shown.
func (n *Notifier) herdr(ctx context.Context, run Runner, title, body string) error {
	bin := n.herdrPath()
	if bin == "" {
		return errors.New("herdr not found")
	}
	out, err := run(ctx, bin, "notification", "show", title, "--body", body, "--sound", "none")
	if err != nil {
		return fmt.Errorf("herdr: %w", err)
	}
	var res struct {
		Result struct {
			Shown  bool   `json:"shown"`
			Reason string `json:"reason"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		return fmt.Errorf("herdr: unexpected answer %q", strings.TrimSpace(string(out)))
	}
	if !res.Result.Shown {
		return fmt.Errorf("herdr did not show it (%s)", res.Result.Reason)
	}
	return nil
}

// macos shows a notification via AppleScript; title and body are passed as arguments, never
// interpolated into the script.
func macos(ctx context.Context, run Runner, title, body string) error {
	_, err := run(ctx, "/usr/bin/osascript",
		"-e", "on run argv",
		"-e", "display notification (item 2 of argv) with title (item 1 of argv)",
		"-e", "end run",
		title, body)
	if err != nil {
		return fmt.Errorf("osascript: %w", err)
	}
	return nil
}
