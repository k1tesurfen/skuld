# Decisions

Implementation decisions taken while building skuld v1 (open details and places where the plan
turned out wrong). One line each: decision — reason.

## Phase 0 (spike)

- Pin `Notion-Version: 2025-09-03` — it's the version verified live; newer ones (`2026-03-11`, `2026-12-01`) exist but weren't needed.
- "Me" comes from `bot.owner.user` of `/v1/users/me` — a personal access token is a bot owned by the person.
- Property IDs are URL-decoded before they're stored or compared — the API returns them encoded (`MW%7DA`), filters accept the decoded form.
- "Open" = AND of `does_not_equal` per Complete-group option — the API has no status-group filter; the options are still read from the schema, so new ones are picked up.
- Drop the `ntn` fallback from v1 — `ntn` isn't installed and the PAT works.
- User names are harvested from people properties of tasks — PATs can't call `GET /v1/users`.
- Project names come from querying the Projekte data source (paginated) — far fewer requests than one `GET /pages` per relation, and it feeds the project picker.
- `PLAN.md` stays gitignored (like in moco-cli) — it contains workspace IDs.

## Phase 1 (skeleton)

- `skuld login` reuses the token already in the Keychain after a yes/no question — the token is usually stored before the first login.
- `skuld login` accepts a data source ID, a database ID or a database URL (then takes the database's first data source) — no workspace IDs hard-coded in the code.
- Status kind is taken from the group name (To-do / In progress / Complete), falling back to group position — Notion always has those three groups in that order.
- Optional properties (lead, due, prio, project, figma, drive) may be empty in the config — skuld then hides those fields instead of failing.
- Default notification sound is the macOS system sound Tink.aiff (configurable, `"none"` for silence) — avoids bundling an audio file; it's short and calm.

## Phase 2 (client, fake server, ls/show)

- The block renderer landed in phase 2 instead of 4 — `skuld show` needs it; phase 4 adds the write side (to-dos, notes).
- `skuld ls` always asks Notion (≈1 s) and falls back to the cache with an "Offline — showing the cache from …" note — the CLI should show the truth; the TUI is the cache-first one.
- The schema is cached for 1 h, project names and harvested users for 6 h (or until a task points to an unknown project) — keeps a normal refresh at a single query request.
- Projects whose status is in the Complete group are hidden from the project picker (still shown on tasks that use them) — the Projekte database has 100+ pages.
- `ls --all` adds the 100 newest Erledigt tasks — enough to look something up without paging through years of history.
- Titles are capped at 56 characters and rows clipped to the terminal width in `ls` — long titles and project lists made rows wrap.
- Inline links are shown underlined, without the URL — low noise; `o` in the TUI opens the page in Notion.
- Toggles are always rendered expanded — no fold state to manage.
- Images and files show as one muted line (caption or name) — Notion's file URLs expire after an hour, so linking them is pointless.
- Content is cached per page with its newest `last_edited_time` and reused while the task's `last_edited_time` isn't newer.

## Phase 3 (handles, refs, writes)

- Word handles are assigned only to open tasks; Erledigt tasks keep theirs for 14 days but get no new one — keeps the 576-word list for what matters.
- The start word is derived from a hash of the page ID (then the next free word) — the same task tends to get the same word after a state reset.
- References resolve against the cache first and refresh only if nothing (or several) matched — `skuld done otter` stays fast; the task itself is always re-read from Notion before a write so undo values are current.
- Title matching: all query words as substrings first, fuzzy only as a fallback — "logo" shouldn't fuzzily match unrelated titles when exact hits exist.
- Several matches: a picker on a terminal, otherwise an error listing the candidates with their words — scripts never block on a prompt.
- Status input is matched ignoring emoji, case and spaces (exact → prefix → substring → fuzzy; "done" = Complete group) — the option names carry emoji.
- Status and Prio names are shown without emoji (`notion.NoEmoji`), everywhere. Notion filters still send the raw name, which they need.
- `skuld done` prints an undo hint (`skuld status <word> "<old status>"`) — the CLI has no 10-second undo bar.
- `skuld now` and shell completion read only local files and never touch the Keychain — they run in prompts and on Tab.
- `skuld focus` refuses tasks that aren't in my open list — the focus is cleared automatically once a task leaves that list anyway.

## Phase 4 (content writes)

- A note becomes one paragraph block per non-empty line, sent in chunks of 100 blocks, long lines split into 2000-character rich-text pieces — the API limits.
- Appending a note drops the cached content of that page so it is reloaded — the new block IDs come from Notion.
- Toggling a to-do updates the cached block in place (also nested ones) — no reload needed, the TUI stays instant.
- Writes are retried only for idempotent requests (GET, property PATCH, to-do PATCH) on 5xx/429; appending is never retried on 5xx — a retry could duplicate the note.

## Phase 5 (TUI)

- The TUI renders the cache immediately and refreshes in the background (also re-reads the schema once at start), then every 2 min while open — instant start, current data.
- A refresh keeps the cursor on the selected task, even when new tasks appear above it — the list never jumps under the cursor.
- "New" dots are marked seen when the cursor rests on a task for 150 ms (the same debounce that loads its content) — scrolling past with j doesn't count; the first start seeds all existing tasks as seen.
- Status, done and field edits are optimistic: shown at once, reverted with a plain message if the write fails ("Notion not reachable — nothing was changed.") — instant but honest.
- The undo bar ("Marked Erledigt ✔️ · u undo") lasts 10 s and covers every property write (status, done, title, project, people, due, prio); creating tasks, notes and to-do toggles have no undo — to-dos toggle back with space, notes would need block deletion (out of scope).
- Project and people pickers are multi-select (space toggles, enter saves) — Kunde / Projekt often holds several projects and zuständig several people; replacing them with one would lose data.
- Pickers filter by substring first, then fuzzy; a space in a multi-select toggles instead of typing — names are found by their first letters anyway.
- The people picker offers everyone skuld has seen in tasks (harvested names) — PATs can't list workspace users.
- Notes: ctrl+s saves, esc cancels (twice if text was typed) — enter must insert newlines; a typed note is never lost to a single esc.
- The cursor never blinks — calmer screen.
- `o` runs `open <page url>` — macOS hands it to the Notion app if it's set to open links, else the browser.
- The content pane moves a block cursor (j/k) and space toggles only to-dos — simplest model that matches the plan; other blocks are read-only.
- With `E`, Erledigt tasks are appended (muted) below the open ones instead of a separate view — one list.

## Phase 6 (watcher, notifications)

- The LaunchAgent is labelled `skuld.daemon` (no account prefix) — there is one Notion account; moco needed the subdomain, skuld doesn't.
- The plist sets `PATH=/opt/homebrew/bin:…` and nothing else — the spike showed herdr needs no `HERDR_*` variables from a clean environment.
- herdr's JSON answer decides success (`shown: true`); when it didn't show the toast (e.g. rate limited) skuld falls back to a macOS notification — exit code 0 alone means nothing.
- macOS notifications go through `osascript` with title/body passed as arguments — no helper app, no AppleScript injection.
- Several new tasks in one poll become one toast ("3 new tasks" + titles) — herdr rate-limits rapid toasts and it's calmer.
- Tasks created by me (in Notion or via skuld) never trigger a toast; a task that leaves my list and comes back does — it is on my plate again.
- The creator's name appears in the toast only if skuld has seen that person in a people property — PATs can't look up users.
- The nudge only fires when there are open tasks, and the first one of the day comes at the start of the window — a nudge with nothing to pick is noise.
- The watcher loop wakes every 30 s and re-reads the config each time — edits to `[watcher]`/`[notify]` apply without a restart.
- Each poll also refreshes the TUI cache — the next `skuld` start is current.
- `skuld daemon test` sends a test notification through the configured channel — to check herdr/sound without waiting for a task.

## Phase 7 (README, polish)

- README follows moco-cli's structure (install, daily use, TUI, watcher, configuration, files, offline, completion, development) — same reader, same habits.
- `make smoke` runs only read commands (`ls`, `ls --json`, `now`) — live writes stay manual.

## Polish round 1 (after first use)

- New tasks get me as Projektleitung explicitly — left empty, Notion filled in the creator, which is the token's "skuld" bot.
- "Zuletzt bearbeitet von" stays the bot — it's a read-only system property; the API attributes every change to the token's integration.
- The focus row is painted full width in the focused-border colour (ANSI 2; yellow in the user's theme) with black text, the star stays (now black) — it has to pop; when the cursor is on it, the row keeps its colour and turns bold (+ underline in the focused list) instead of the blue cursor bar.
- Info pane: the title uses the brighter colour (bold cyan), the project the calmer one (blue) — the eye should land on the title first.

## Polish round 2 (the user's palette)

- Colours are chosen by the user's actual palette (picked hex values), not by ANSI names — in their theme ANSI 8 "bright black" is pure white and ANSI 2 "green" is yellow.
- The quiet colour (muted text, borders, word handles, hints, grey Notion colours, ticked to-dos) is ANSI 4 (#787878) instead of 8 (#FFFFFF) — muted things must recede.
- Key letters in hints use ANSI 7 (#C8C8C8) — ANSI 5 is the same #787878 as the muted descriptions.
- Headings (Notion headings, help and picker sections) are bold in the normal text colour — ANSI 4 is now the quiet grey.
- `skuld ls` / `show` use the TUI hierarchy: title in ANSI 6 (#C8C8C8, bold), project in ANSI 4.

## Polish round 3 (before main)

- Delete = Notion's trash (`in_trash`), with `D` in the TUI and `skuld rm` — no confirmation, like `d`: the 10-second undo (`u`, or `skuld rm --undo <word>`) restores it, and Notion keeps it in the trash for 30 days.
- A deleted task keeps its word for 14 days like a done one — so `skuld rm --undo otter` works.
- skuld's own chrome has no emoji either: callouts get a `▌` bar instead of their icon, images and files read `image · caption`, links/pages/databases are labelled with words. Emoji typed into page text stay — that's the author's content.
- UI text is English: the done group is "done" ("Showing done tasks…", "+ done") — a German status name doesn't take a plural; a single task's status still shows its Notion name ("Marked Erledigt").
- "edited … by" is shown only when a person made the last edit — every skuld write is signed by the token's bot, which made the line noise.
