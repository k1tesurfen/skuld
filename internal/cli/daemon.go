package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"text/template"
	"time"

	"github.com/spf13/cobra"

	"github.com/k1tesurfen/skuld/internal/config"
	"github.com/k1tesurfen/skuld/internal/daemon"
	"github.com/k1tesurfen/skuld/internal/notify"
	"github.com/k1tesurfen/skuld/internal/store"
)

func init() { commands = append(commands, daemonCmd) }

const agentLabel = "skuld.daemon"

// agentPATH is the PATH the LaunchAgent runs with: launchd's default lacks Homebrew, where herdr
// lives. (The phase 0 spike showed herdr needs nothing else, no HERDR_* variables.)
const agentPATH = "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"

func agentPlist() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", agentLabel+".plist")
}

func daemonLog() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Logs", "skuld", "daemon.log")
}

func guiDomain() string   { return "gui/" + strconv.Itoa(os.Getuid()) }
func agentTarget() string { return guiDomain() + "/" + agentLabel }

func launchctl(args ...string) error {
	out, err := exec.Command("/bin/launchctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// agentPID returns the pid of the running agent (0 if loaded but not running); loaded is false
// if launchd doesn't know the agent.
func agentPID() (pid int, loaded bool) {
	out, err := exec.Command("/bin/launchctl", "print", agentTarget()).Output()
	if err != nil {
		return 0, false
	}
	if m := regexp.MustCompile(`(?m)^\s*pid = (\d+)`).FindSubmatch(out); m != nil {
		pid, _ = strconv.Atoi(string(m[1]))
	}
	return pid, true
}

var plistTemplate = template.Must(template.New("plist").Parse(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>{{.Label}}</string>
	<key>ProgramArguments</key>
	<array>
		<string>{{.Program}}</string>
		<string>daemon</string>
		<string>run</string>
	</array>
	<key>EnvironmentVariables</key>
	<dict>
		<key>PATH</key>
		<string>{{.Path}}</string>
	</dict>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>ThrottleInterval</key>
	<integer>30</integer>
	<key>ProcessType</key>
	<string>Background</string>
	<key>StandardOutPath</key>
	<string>{{.Log}}</string>
	<key>StandardErrorPath</key>
	<string>{{.Log}}</string>
</dict>
</plist>
`))

func newNotifier(cfg config.Config) daemon.Sender {
	return &notify.Notifier{Channel: cfg.Notify.Channel, Sound: cfg.SoundPath()}
}

func daemonCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "daemon",
		Short: "Background watcher (LaunchAgent): new tasks and focus nudges",
		Long: `The watcher polls your open tasks (every 2 minutes by default), shows a notification
when a new task lands on your plate, and nudges you on workdays when no focus task is set.
Notifications go to herdr if it runs, otherwise to macOS. Settings: [watcher] and [notify]
in ` + config.Path() + `.`,
	}
	cmd.AddCommand(daemonRunCmd(), daemonInstallCmd(), daemonUninstallCmd(), daemonStatusCmd(), daemonLogsCmd(), daemonTestCmd())
	return cmd
}

func daemonRunCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "run",
		Short:  "Run the watcher in the foreground (this is what the LaunchAgent starts)",
		Args:   cobra.NoArgs,
		Hidden: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGTERM, syscall.SIGINT)
			defer stop()
			d := &daemon.Daemon{
				NewService: newService,
				NewSender:  newNotifier,
				ConfigPath: config.Path(),
				Store:      store.New(),
				Now:        time.Now,
				Log:        log.New(os.Stderr, "", log.LstdFlags),
			}
			return d.Run(ctx)
		},
	}
}

func daemonInstallCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "install",
		Short: "Install and start the LaunchAgent (runs at login)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			if exe, err = filepath.EvalSymlinks(exe); err != nil {
				return err
			}
			if strings.Contains(exe, "go-build") {
				return errors.New("run install from the installed binary (`make install`), not via `go run`")
			}
			if cfg, err := config.Load(); err != nil || !cfg.LoggedIn() {
				return errors.New("not set up yet — run `skuld login` first")
			}
			for _, dir := range []string{filepath.Dir(daemonLog()), filepath.Dir(agentPlist())} {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					return err
				}
			}
			var buf bytes.Buffer
			err = plistTemplate.Execute(&buf, map[string]string{"Label": agentLabel, "Program": exe, "Log": daemonLog(), "Path": agentPATH})
			if err != nil {
				return err
			}
			if err := os.WriteFile(agentPlist(), buf.Bytes(), 0o644); err != nil {
				return err
			}
			if _, loaded := agentPID(); loaded {
				_ = launchctl("bootout", agentTarget())
			}
			if err := bootstrapAgent(); err != nil {
				return err
			}
			fmt.Printf("Installed %s (skuld %s)\n  runs %s daemon run\n  log  %s\n", agentPlist(), Version, exe, daemonLog())
			for i := 0; i < 20; i++ {
				if pid, _ := agentPID(); pid > 0 {
					fmt.Printf("Watcher running (pid %d).\n", pid)
					return nil
				}
				time.Sleep(250 * time.Millisecond)
			}
			return errors.New("the watcher did not start — see `skuld daemon logs`")
		},
	}
}

// bootstrapAgent loads the agent. bootout returns before launchd has torn the old instance down,
// and bootstrapping meanwhile fails with "Bootstrap failed: 5" — so wait and retry (as in moco).
func bootstrapAgent() error {
	var err error
	for i := 0; i < 20; i++ {
		if _, loaded := agentPID(); !loaded {
			if err = launchctl("bootstrap", guiDomain(), agentPlist()); err == nil {
				return nil
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	if err == nil {
		err = fmt.Errorf("%s is still loaded after bootout", agentTarget())
	}
	return err
}

func daemonUninstallCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "uninstall",
		Short: "Stop and remove the LaunchAgent",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, loaded := agentPID(); loaded {
				if err := launchctl("bootout", agentTarget()); err != nil {
					return err
				}
			}
			if err := os.Remove(agentPlist()); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			fmt.Println("LaunchAgent removed; no more notifications.")
			return nil
		},
	}
}

func daemonStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show whether the watcher runs and when it last polled",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			pid, loaded := agentPID()
			_, installErr := os.Stat(agentPlist())
			state := "not_installed"
			switch {
			case pid > 0:
				state = "running"
			case loaded:
				state = "loaded_not_running"
			case installErr == nil:
				state = "stopped"
			}
			st, err := store.New().Load()
			if err != nil {
				return err
			}
			if flags.json {
				return printJSON(map[string]any{"daemon": state, "pid": pid, "last_poll": st.Watcher.LastPoll, "last_nudge": st.Watcher.LastNudge})
			}
			switch state {
			case "running":
				fmt.Printf("Watcher running (pid %d).\n", pid)
			case "loaded_not_running":
				fmt.Println(outErr.Render("Watcher loaded but not running — see `skuld daemon logs`."))
			case "stopped":
				fmt.Println("Watcher installed but stopped — `skuld daemon install` restarts it.")
			default:
				fmt.Println("Watcher not installed — `skuld daemon install`.")
			}
			if !st.Watcher.LastPoll.IsZero() {
				fmt.Println(outMuted.Render("Last poll " + st.Watcher.LastPoll.Local().Format("Mon 15:04:05")))
			}
			if !st.Watcher.LastNudge.IsZero() {
				fmt.Println(outMuted.Render("Last nudge " + st.Watcher.LastNudge.Local().Format("Mon 15:04")))
			}
			return nil
		},
	}
}

func daemonLogsCmd() *cobra.Command {
	var follow bool
	var lines int
	cmd := &cobra.Command{
		Use:   "logs",
		Short: "Show the watcher log",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := os.Stat(daemonLog()); err != nil {
				return fmt.Errorf("no log yet at %s", daemonLog())
			}
			a := []string{"-n", strconv.Itoa(lines)}
			if follow {
				a = append(a, "-f")
			}
			c := exec.CommandContext(cmd.Context(), "/usr/bin/tail", append(a, daemonLog())...)
			c.Stdout, c.Stderr = os.Stdout, os.Stderr
			return c.Run()
		},
	}
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "keep printing new lines")
	cmd.Flags().IntVarP(&lines, "lines", "n", 40, "number of lines")
	return cmd
}

func daemonTestCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "test",
		Short: "Show a test notification through the configured channel",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), 15*time.Second)
			defer cancel()
			via, err := newNotifier(cfg).Send(ctx, "skuld test", "Notifications work.")
			if err != nil {
				return err
			}
			if via == "" {
				fmt.Println("Notifications are off (notify.channel = \"off\").")
				return nil
			}
			fmt.Printf("Sent via %s.\n", via)
			return nil
		},
	}
}
