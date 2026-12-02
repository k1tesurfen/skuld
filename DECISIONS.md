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
