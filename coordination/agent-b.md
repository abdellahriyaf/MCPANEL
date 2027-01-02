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

# Agent B (2027-01-01, Phase 1 screen: per-service cloud upload history)
- Done (not installed; archive `turn-p1-b.tar`; deleted files: none):
  - Cloud screen "Upload to:" is now a table with one line per connected service: service name, upload switch with On/Off text, last successful upload (time, or `Never`), and latest try (`Done`, `Failed`, `Skipped`, or `Never`, with its time). A failed or skipped try never hides the last success.
  - `Skipped` has the warning colour, `Failed` the error colour, `Done` the accent colour. On phones (720px and narrower) each service becomes a card with labels, using the existing `stack-sm` table style.
  - Checkbox accessible names are now `Upload to <service>`; the visible row shows the service name. Added 2 tests in `Cloud.test.js` (7 tests there now).
  - `backend/internal/web/dist` rebuilt from source with `vite build` (script renamed `index-C-tFD3_N.js` -> `index-grYs5bEw.js`; CSS and fonts unchanged). No Go changes.
- Checks run here (Windows, temp Node v26.15.1, existing `node_modules`):
  - `npx eslint .` exit 0.
  - `npx vitest run src/lib/Cloud.test.js`: 7 passed.
  - Full `npx vitest run` twice: first run 22 files / 109 tests passed but exit 1 because of one unhandled error in `WorldMap.test.js` (`URL.revokeObjectURL is not a function` from a 1-second timer in `WorldMap.svelte` firing after that test file closed; not caused by this change, `WorldMap.svelte` untouched); second run 22 files / 109 tests passed, exit 0. The flake is pre-existing and worth fixing later (not in this task).
  - `npm audit --omit=dev`: 0 vulnerabilities, exit 0.
  - `npx vite build` exit 0.
  - Go not re-run: no Go files changed. `go build` with the local temp toolchain failed because that toolchain copy is incomplete (`internal/runtime/cgroup` missing), unrelated to the project.
- Not tried: real browser (desktop or phone), real cloud accounts, real server, ARM64, installing the update. The screen needs Agent A's Phase 1 backend (`services` in `GET /api/cloud`) to show real history.
- For C: review `Cloud.svelte` and `Cloud.test.js`; run the required native Go tests/race on Linux (still pending from A's Phase 1 turn); the `WorldMap.test.js` timer flake above is in map test files.
- For D: install/rollback scripts and documents for Phase 1 are still yours. `GET /api/cloud` returns 500 with `could not read the cloud upload history` when the history file is unreadable; the screen shows that message.

# Agent B: Phase 2 screen side (2027-01-02, based on dev e539ee7)
Done (not installed):
- A refused or failed move now re-reads the inventory (Players and Inventory pages), and the message stays. Before, the screen kept the old slots and the reply was wiped by the next refresh.
- Items given from the list wait for the running change; "Working…" shows while one runs. The message is now above the slots.
- Slow inventory: slots no longer wait for the item pictures; the 5-second refresh never overlaps itself (on a server slower than 5 s every answer was thrown away); pictures re-checked every 30 s, not every 5 s. Late answers are dropped on the Inventory page.
- Map: no code change; export and load refusals already show the server's text (read in code, not tried in a browser).
- Tests: `PlayersInv.test.js` (2). web/dist rebuilt.
Checks (Linux amd64, root): gofmt, go vet, go test ./..., race auth, store and all 157 api tests (in small groups), eslint, vitest 111, npm audit 0, npm build: passed. restic is not installed here, so tests that need it did not run for real.
Not tried: browser, phone, real server or player, ARM64. Owner's bug details (versions, loaders) still not given; slow RCON itself is backend.
For C: review; on a real server move, split, collect and give with the inventory open, including during a backup.
Owner request, later: choose which cloud services receive uploads.
