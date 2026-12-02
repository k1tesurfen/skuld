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
- `skuld done` prints an undo hint (`skuld status <word> "<old status>"`) — the CLI has no 10-second undo bar.
- `skuld now` and shell completion read only local files and never touch the Keychain — they run in prompts and on Tab.
- `skuld focus` refuses tasks that aren't in my open list — the focus is cleared automatically once a task leaves that list anyway.

## Phase 4 (content writes)

- A note becomes one paragraph block per non-empty line, sent in chunks of 100 blocks, long lines split into 2000-character rich-text pieces — the API limits.
- Appending a note drops the cached content of that page so it is reloaded — the new block IDs come from Notion.
- Toggling a to-do updates the cached block in place (also nested ones) — no reload needed, the TUI stays instant.
- Writes are retried only for idempotent requests (GET, property PATCH, to-do PATCH) on 5xx/429; appending is never retried on 5xx — a retry could duplicate the note.
