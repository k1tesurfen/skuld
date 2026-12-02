# skuld

> Settle your obligations.

Your Notion tasks in the terminal, on macOS: one calm list of the tasks assigned to you in a
shared team database, newest first, with each task's details and page content right next to it.

- **`skuld`**: a full-screen TUI with one list, one info pane and one content pane. It starts
  instantly from a local cache and refreshes in the background.
- **One-liners**: `skuld ls`, `skuld done otter`, `skuld add Call the printer`. Every open task
  gets a short English word (`otter`) to refer to it.
- **One focus task**: a purely local marker, pinned on top, printed by `skuld now` for your
  prompt or status line.
- **A watcher** (LaunchAgent): a herdr toast (or a macOS notification) when
  a new task lands on your plate, and an hourly nudge on workdays when no focus task is set.

Design principle: super simple, low noise. No boards, no planning views; due dates are shown
but never drive the UI.

## Install

Requirements: macOS, Go 1.27+.

```sh
make install          # ~/.local/bin/skuld and zsh completion
skuld login           # token + mapping of the task database (see below)
skuld daemon install  # optional: the watcher (LaunchAgent skuld.daemon, starts at login)
```

`~/.local/bin` must be on your `PATH`. `make update` pulls, tests and reinstalls (and restarts
the watcher if it is installed); `make uninstall` removes everything except your config and state.

### Notion token

skuld uses a Notion **personal access token** (it acts as you, so it sees everything you can see):
Notion → Settings → Connections → *Develop or manage integrations* → create a personal access
token. `skuld login` asks for it (hidden input) and stores it in the macOS Keychain
(service `skuld`, account `notion`). If a token is already stored there, `skuld login` offers to
reuse it.

`skuld login` then asks for the task database (paste its URL, a database ID or a data source ID),
reads the schema and maps the properties by type: the title, the status, the people property for
"assigned to me" and the project lead, the due date, the Prio select, the project relation and
optional file relations. It shows the mapping and writes it to `~/.config/skuld/config.toml`.
Properties and status options are stored by their **IDs**, so renaming them in Notion doesn't
break skuld.

## Daily use

```sh
skuld                         # the TUI (same as `skuld ui`)
skuld ls                      # my open tasks: word, status, title, project — newest first
skuld ls --all                # … plus the 100 newest Erledigt ones
skuld show otter              # fields and the rendered page content
skuld add Call the printer    # status "Offen", assigned to me; prints its word
skuld status otter arbeit     # loose match: "arbeit" → "In Arbeit 💪🏻"; no status → picker
skuld done otter              # → Erledigt (prints how to undo)
skuld focus otter             # set the local focus task; `skuld focus --clear`
skuld now                     # "otter · Logo anpassen" — exit 1 if no focus (no network)
```

A task reference is a **word** (exact), a **Notion URL or page ID**, or **words of the title**
(`skuld done "logo anp"`). Several matches open a picker in a terminal, or list the candidates
when piped. Words stay with their task until 14 days after it was done or left your list.

Every command takes `--json` for scripts.

### TUI

```
╭─ Tasks (12) ──────────────────╮╭─ Info ─────────────────────────────╮
│ ★  otter ◐ Anpassungen Logo   ││ Anpassungen Logo                   │
│  • maple ○ RETAINER gms-fräsen││ STEG – Digitale Maßnahmen          │
│    cedar ○ Doku für Benutzer  ││ ◐ In Arbeit 💪🏻 · due Fri 12 Dec    │
│    quill ◐ Feedback Kunde X   ││ assignees Mia, Alex · lead Sam     │
│                               │╰────────────────────────────────────╯
│                               │╭─ Content ──────────────────────────╮
│                               ││ Farben                             │
│                               ││ ☐ Primärfarbe prüfen               │
│                               ││ ☑ Entwurf v2                       │
╰───────────────────────────────╯╰────────────────────────────────────╯
 updated 14:05 · Marked Erledigt ✔️ u undo
 j/k move · f focus · s status · d done · a add · e edit · n note · ? help
```

`★` is the focus task, `•` a task you haven't looked at yet (it disappears once the cursor rests
on it). The status glyph shows the group: `○` to do, `◐` in progress, `✓` done, in the
option's Notion colour.

| Key | Action |
|---|---|
| `j` `k` · `g` `G` | move · top / bottom |
| `tab` · `enter` | into the content pane (and back) |
| `f` | set / clear the focus (local only, never written to Notion) |
| `s` | status picker (grouped) |
| `d` | done → Erledigt; the footer offers `u` undo for 10 s |
| `u` | undo the last change (status, done or any edited field) |
| `e` | edit: title, project, assignees, lead, due, prio |
| `n` | append a note (one paragraph per line; `ctrl+s` saves) |
| `a` | add a task (title only) |
| `space` | in the content pane: check / uncheck a to-do |
| `o` | open the task in Notion |
| `/` | filter by title, project or word (`esc` clears) |
| `E` | show / hide Erledigt tasks |
| `r` | refresh from Notion |
| `?` · `q` | help · quit |

Due dates accept `today`, `tomorrow`, `fri`, `+3`, `+2w`, `12.12.`, `2026-12-12` or `none`.
Project and people pickers are multi-select: type to filter, `space` toggles, `enter` saves.

## Watcher

```sh
skuld daemon install     # LaunchAgent skuld.daemon (runs `skuld daemon run`)
skuld daemon status      # running? last poll, last nudge
skuld daemon logs -f     # ~/Library/Logs/skuld/daemon.log
skuld daemon test        # a test notification through the configured channel
skuld daemon uninstall
```

Every 2 minutes the watcher asks Notion for your open tasks. A task it hasn't seen before
→ "New task · <title>" with the project and who created it (several at once → one summary).
The first run only remembers what is there; tasks you create yourself never notify. On workdays
between 08:00 and 17:00 it nudges once an hour when no focus task is set. Each poll also
refreshes the TUI cache.

Notifications go to herdr (`herdr notification show … --sound none`) when it runs, with skuld's
own sound; otherwise to macOS Notification Center.

## Configuration

`skuld config` shows `~/.config/skuld/config.toml`, `skuld config edit` opens it.

```toml
[watcher]
poll = "2m"
nudge_every = "60m"
nudge_days = ["mon", "tue", "wed", "thu", "fri"]
nudge_from = "08:00"
nudge_to = "17:00"

[notify]
channel = "auto"   # auto (herdr, else macOS) | herdr | macos | off
sound = ""         # a sound file; empty = /System/Library/Sounds/Tink.aiff; "none" = silent
```

The `[notion]`, `[properties]` and `[status]` sections are written by `skuld login`.

## Files

| | |
|---|---|
| `~/.config/skuld/config.toml` | settings and the property mapping |
| `~/.local/state/skuld/state.json` | focus, word handles, seen tasks, watcher state |
| `~/.local/state/skuld/cache.json` | last loaded tasks, projects, names, page content |
| Keychain `skuld` / `notion` | the token |

## Offline

Reading works from the cache (`skuld ls` says "Offline — showing the cache from …"; the TUI
shows `OFFLINE`). Writes are online only: if Notion can't be reached, nothing is changed and
skuld says so. There is no write queue.

## Shell completion

`make install` puts a zsh completion into Homebrew's `site-functions`. Words complete with the
task title as description; `skuld status <word> <Tab>` completes status names. Completion reads
only local files.

## Development

```sh
make test      # go test ./...
make vet       # go vet ./...
make build     # bin/skuld
make smoke     # read-only calls against the live API (needs `skuld login`)
```

Tests never touch a real workspace: `internal/fakenotion` is an in-memory Notion API with
anonymised fixtures. Implementation decisions are listed in [DECISIONS.md](DECISIONS.md).

Layout: `cmd/skuld` · `internal/cli` (cobra) · `internal/tui` (bubbletea) · `internal/tasks`
(domain, cache, writes, references) · `internal/notion` (API client) · `internal/schema`
(mapping) · `internal/blocks` (block rendering) · `internal/handles` (words) · `internal/dates` ·
`internal/notify` · `internal/daemon` · `internal/store` · `internal/config` · `internal/secrets`.

## License

See [LICENSE](LICENSE).
