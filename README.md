<div align="center">

# skuld

**Settle your obligations.**

Your Notion tasks in the terminal: one calm list, one task at a time.

`macOS` · `Go` · `Notion API` · `TUI + CLI`

</div>

---

skuld shows the tasks assigned to you in a shared Notion database: newest first, with the
task's details and page content right next to the list. You can change a task's status, edit
its fields, add, delete and annotate tasks, and tick off to-dos without opening Notion. A small watcher
tells you when a new task lands on your plate.

It is built to be **quiet**: one list, one detail view, no boards, no planning screens. Due
dates are shown, but they never drive the interface.

```
╭─ Tasks (12) ───────────────────╮╭─ Info ──────────────────────────────╮
│ ★  otter ◐ Anpassungen Logo    ││ Anpassungen Logo                    │
│  • maple ○ RETAINER gms-fräsen ││ STEG – Digitale Maßnahmen           │
│    cedar ○ Doku für Benutzer   ││ ◐ In Arbeit · due Fri 12 Dec        │
│    quill ◐ Feedback Kunde X    ││ assignees Mia, Alex · lead Sam      │
│                                │╰─────────────────────────────────────╯
│                                │╭─ Content ───────────────────────────╮
│                                ││ Farben                              │
│                                ││ ☐ Primärfarbe prüfen                │
│                                ││ ☑ Entwurf v2                        │
╰────────────────────────────────╯╰─────────────────────────────────────╯
 updated 14:05 · Marked Erledigt u undo
 j/k move · f focus · s status · d done · a add · e edit · n note · ? help
```

## Highlights

| | |
|---|---|
| **Instant start** | The TUI opens from a local cache and refreshes in the background. |
| **One focus task** | A local marker for the task you're on: highlighted, pinned on top, printed by `skuld now`. |
| **Word handles** | Every open task gets a short word (`otter`), so `skuld done otter` just works. |
| **Undo** | Every status or field change, and every delete, can be undone for 10 seconds with `u`. |
| **No emoji** | Status and prio names are shown as plain text, without Notion's emoji. |
| **New-task dot** | A `•` marks tasks you haven't looked at yet. |
| **Notifications** | A toast when a new task is assigned to you, and an hourly nudge when no focus is set. |
| **Rename-proof** | Properties and status options are stored by ID, so renaming them in Notion breaks nothing. |

## Install

Requirements: macOS and Go 1.27+.

```sh
make install          # ~/.local/bin/skuld + zsh completion
skuld login           # Notion token + mapping of your task database
skuld daemon install  # optional: the watcher (starts at login)
```

`~/.local/bin` must be on your `PATH`. `make update` pulls, tests and reinstalls;
`make uninstall` removes the binary, completion and watcher (config and state stay).

<details>
<summary><b>Setting up the Notion token</b></summary>

skuld uses a Notion **personal access token**. It acts as you, so it sees what you can see.

1. In Notion, open Settings → Connections → *Develop or manage integrations*.
2. Create a personal access token. Its name is what Notion shows as the editor of changes
   made through skuld.
3. Run `skuld login` and paste it (hidden input). It is stored in the macOS Keychain
   (service `skuld`, account `notion`). If a token is already there, skuld offers to reuse it.

`skuld login` then asks for the task database (its URL is fine). It reads the schema, maps the
properties by type (title, status, assignee, project lead, due date, prio, project relation,
file relations), shows the mapping and writes it to `~/.config/skuld/config.toml`.

</details>

## Command line

```sh
skuld                         # the TUI (same as `skuld ui`)
skuld ls                      # my open tasks, newest first
skuld ls --all                # … plus the 100 newest done ones
skuld show otter              # fields and rendered page content
skuld add Call the printer    # new task: default status, assigned to me, me as lead
skuld status otter arbeit     # loose match → "In Arbeit"; no status → picker
skuld done otter              # mark done (prints how to undo)
skuld rm otter                # delete: to Notion's trash · `skuld rm --undo otter`
skuld focus otter             # set the focus task · `skuld focus --clear`
skuld now                     # "otter · Logo anpassen" for your prompt; exit 1 if none
```

A task can be named by its **word**, a **Notion URL or page ID**, or **words from its title**
(`skuld done "logo anp"`). Several matches open a picker, or list the candidates when piped.
Words stay with their task until 14 days after it is done. Every command takes `--json`.

## TUI keys

| Key | Action |
|---|---|
| `j` `k` · `g` `G` | move · top / bottom |
| `tab` · `enter` | into the content pane and back |
| `f` | set / clear the focus task (local only, never written to Notion) |
| `s` | change the status |
| `d` | mark done, `u` undoes it within 10 s |
| `D` | delete (moves it to Notion's trash), `u` brings it back within 10 s |
| `e` | edit title, project, assignees, lead, due date, prio |
| `n` | append a note to the page (one paragraph per line, `ctrl+s` saves) |
| `a` | add a task |
| `space` | tick / untick a to-do (in the content pane) |
| `o` | open in Notion |
| `/` | filter by title, project or word |
| `E` | show / hide done tasks |
| `r` | refresh |
| `?` | help, including a colour table for your terminal theme |
| `q` | quit |

Due dates understand `today`, `tomorrow`, `fri`, `+3`, `+2w`, `12.12.`, `2026-12-12` and `none`.
Project and people pickers let you pick several: type to filter, `space` toggles, `enter` saves.

## Watcher

```sh
skuld daemon install     # LaunchAgent skuld.daemon
skuld daemon status      # running? last check, last nudge
skuld daemon logs -f     # ~/Library/Logs/skuld/daemon.log
skuld daemon test        # send a test notification
skuld daemon uninstall
```

Every 2 minutes the watcher checks your open tasks. A new one shows up as
**New task · *title*** with the project and who created it; several at once become one
notification. Tasks you create yourself stay silent. On workdays from 08:00 to 17:00 it nudges
once an hour if no focus task is set. Each check also refreshes the TUI's cache.

Notifications go to macOS Notification Center or to [herdr](https://github.com/herdrdev/herdr)
toasts, with skuld's own short sound.

## Configuration

`skuld config` prints `~/.config/skuld/config.toml`; `skuld config edit` opens it.

```toml
[watcher]
poll = "2m"
nudge_every = "60m"
nudge_days = ["mon", "tue", "wed", "thu", "fri"]
nudge_from = "08:00"
nudge_to = "17:00"

[notify]
channel = "auto"   # auto (herdr, else macOS) | herdr | macos | off
sound = ""         # a sound file · empty = Tink · "none" = silent
```

The `[notion]`, `[properties]` and `[status]` sections are written by `skuld login`.

<details>
<summary><b>Notification tips</b></summary>

- **macOS:** notifications are sent through AppleScript, so macOS lists them under
  **Script Editor**. Allow them there; choose *Alerts* if they should stay until dismissed.
- **herdr:** toasts only appear if herdr has them switched on (`[ui.toast] delivery = "herdr"`
  in herdr's config). herdr can't show only some toasts: that setting applies to its own agent
  popups too.

</details>

## Good to know

- **Offline:** reading falls back to the cache (`skuld ls` says so, the TUI shows `OFFLINE`).
  Writes need Notion: if it can't be reached, nothing changes and skuld tells you. There is no
  write queue.
- **Edits are signed by the token:** Notion shows changes made through skuld as made by the
  token's integration. That field can't be set through the API.
- **Local files:**

  | | |
  |---|---|
  | `~/.config/skuld/config.toml` | settings and property mapping |
  | `~/.local/state/skuld/state.json` | focus, words, seen tasks, watcher state |
  | `~/.local/state/skuld/cache.json` | last loaded tasks, projects, names, page content |
  | Keychain `skuld` / `notion` | the token |

- **Shell completion:** `make install` adds zsh completion. Words complete with the task title;
  `skuld status <word> <Tab>` completes status names. Completion never goes online.

## Development

```sh
make test      # go test ./...
make vet       # go vet ./...
make build     # bin/skuld
make smoke     # read-only calls against the live API
```

Tests never touch a real workspace: `internal/fakenotion` is an in-memory Notion API with
anonymised fixtures. Design decisions and their reasons are listed in
[DECISIONS.md](DECISIONS.md).

<details>
<summary><b>Code layout</b></summary>

| Package | |
|---|---|
| `cmd/skuld` | entry point |
| `internal/cli` | commands (cobra) |
| `internal/tui` | full-screen interface (bubbletea) |
| `internal/tasks` | domain: tasks, cache, writes, undo, references |
| `internal/notion` | API client |
| `internal/schema` | property mapping, status groups |
| `internal/blocks` | page content rendering |
| `internal/handles` | word handles |
| `internal/dates` | natural date input |
| `internal/notify` | herdr / macOS notifications |
| `internal/daemon` | watcher |
| `internal/store` · `config` · `secrets` | local files, settings, Keychain |

</details>

## License

MIT. See [LICENSE](LICENSE).
