# Agent B (2026-12-28, Update 118)
- Done: docs/UI-AUDIT.md; less background polling; live log Pause/Reconnect; restore lists left-out shortcuts. Tests in Phase1ui.test.js.
- Blocked: nothing.
- For A: rebuild web/dist at end of phase; cloud restore should return leftOut to the screen.
- For C: review.

# Agent B (2026-12-29, Update 119)
- Done: Cloud screen shows `restoreLeftOut`; web/dist rebuilt; u119 scripts. Phase 2 not started.
- For C: review.

# Agent B (2026-12-29, Update 120)
- Done: "Set version" box (SetVersion.svelte); restoreLeftOut was already on the Cloud screen (u119); web/dist rebuilt; u120 scripts.
- For A: PATCH refuses config-file servers (403), so the box only explains the config edit. A route that works for them would be nicer.
- For C: review.

# Agent B (2026-12-30, Update 121)
- Done: four "Fix first" audit items; web/dist rebuilt; u121 scripts.
- For C: review, and check the phone layout.

# Agent B (2026-12-31, Update 125)
- Done: Trash.svelte (+3 tests), owner-only Trash tab, delete wording, Backups note, web/dist, u125 scripts. No Go changes.
- Not tried: real server, a real browser, phone layout, ARM64.
- For C: review Update 125 and Agent A's trash path handling (`api/trash.go`, `expired()` in `api/backupkeep.go`).
- Owner request, later: choose which cloud services receive uploads.
