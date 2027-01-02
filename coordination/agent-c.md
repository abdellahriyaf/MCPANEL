# Agent C (2026-12-28)
- Done: review of A and B off-server (amd64). go vet, go test, race tests (run in parts), eslint, vitest (98), npm audit and build passed. Each of A's five fix tests fails when its fix is switched off. No blocking bug found.
- Done: `scripts/test-servers.sh` (vanilla 1.12.2, 1.16.5, 1.20.1, 1.21.1, 1.21.11, newest). Dry-run with stand-ins only; Owner ran it on the ARM server: all six PASS.
- Done: pre-generation spike PASS on the ARM server (Fabric 1.20.1 + Chunky, radius 500, 2 cores, seed 12345): 4225 chunks in 258 s (about 16 chunks/s), world 6 to 69 MB (about 15 KB per chunk), "Can't keep up" once. Overworld only, no other mods.
- Waiting: owner reads docs/UI-AUDIT.md (Phase 1 gate).
- Not done: screens not looked at in a browser (no browser here).
- For A: rebuild web/dist and add u118 install/rollback scripts; cloud restore should return leftOut. While an upload runs, manual backup and restore are refused: say so in the UI/notes. Add the above to HANDOFF.md.
- For B: after Reconnect, mark the gap in the live log (optional).

# Agent C (2026-12-29, u119 check)
- Done: go vet, go test, race tests for cloud/sign-out/locking, ARM64 cross-build, eslint, vitest (99) passed. Rebuilt web/dist matches the shipped one. u119 scripts read, not run. No blocking bug.
- The "For A" and left-out items above are done.
- Waiting: owner installs u119, tries it, reads docs/UI-AUDIT.md.

# Agent C (2026-12-30, Phase 2)
- Owner installed u121 and passed his click test (HANDOFF/RELEASE-NOTES still say not installed; A to update).
- Checks on u121: go vet, go test, eslint, vitest, build passed; shipped web/dist matches. Unknown versions are covered by mcversion tests. Phone layout not viewed here.
- Added (owner approved a robot player): backend/internal/compat/live_test.go, scripts/item-bot.js, scripts/item-tests.sh. Uses mineflayer 4.39.1 and Node 22 kept in ~/mcpanel-testservers only; nothing added to the panel.
- Covers slot give (live) and slot edit (offline) on vanilla. Not potions, enchants, moves, or other loaders. Robot tops out at 26.1, so 26.4.1 stays unverified.
- Run by the owner, see RESULT below.
- RESULT (owner ran it on the ARM server): item test PASS on 1.12.2, 1.16.5, 1.20.1, 1.21.1, 1.21.11, 26.1.2. Table: docs/COMPATIBILITY-RESULTS.md.
- Owner approved Fabric, Paper, Forge, NeoForge, Quilt runs. item-tests.sh extended (LOADERS).
- Result: 31 PASS, 0 FAIL, 5 skipped (no such server, or NeoForge 1.20.1 not scripted). See docs/COMPATIBILITY-RESULTS.md.
- Next for C: potions, enchants, moving items, ender chest, boxes (owner go-ahead needed).

# Agent C (2026-12-31, review of u125 and trash code, commit 1531da6)
- Passed: go vet, go test (Go 1.22, restic 0.16.4, amd64), eslint, vitest (105), build; rebuilt web/dist matches the committed one.
- No blocking bug in Trash.svelte, api/trash.go or expired(). Owner installed u125: all good.
- Checked on the server: the service may write to /srv/minecraft, and .mcpanel-trash there is private.
- Limit found (reproduced in a test, does NOT affect this server): if ReadWritePaths lists only the server folder, moving to the trash fails ("invalid cross-device link"); nothing is lost.
- Not tried: race tests, ARM64 test run.
- Not approved yet: (1) Backups note: safety copies are cleared at the first normal backup after 30 days; (2) deploy/mcpanel.service.example and INSTALLATION.md: allow the folder above the server.
- Minor, no change planned: the hourly purge and "Delete forever" hold the trash lock while removing large folders.

# Agent C (2027-01-01, Phase 1 review of A's backend and B's Cloud screen, commit 1662a71 base)
- Review of `Cloud.svelte` / `Cloud.test.js`: no blocking bug. Matches A's `GET /api/cloud` contract (`services` keyed by connected service, `lastSuccess`/`lastTry`/`result`); missing or empty fields show `Never`; a failed/skipped try never hides the last success; unknown result values fall back to `Never`; all text is escaped, no `style=`, no secrets shown; owner-only server routes unchanged. Phone layout uses the existing `stack-sm` table (cards at 720px and below) with `data-label`s.
  - Small wording change in `Cloud.svelte`: the note now explains what "Skipped" means (switched off before its turn in an upload) and that history survives restarts/disconnects. `Cloud.test.js` also checks the `Done` badge class.
  - Minor, not blocking: `cloud-status.json` timestamps are not validated on read (A), so a hand-edited bad timestamp would show "Invalid Date"; the file is private and written by the panel.
- WorldMap test flake fixed in `frontend/src/lib/WorldMap.svelte`: the three `setTimeout(() => URL.revokeObjectURL(a.href), 1000)` calls are now `URL.revokeObjectURL?.(a.href)`. In `WorldMap.test.js` the stubbed `URL` is removed before the 1-second timer fires, so the timer threw `TypeError: URL.revokeObjectURL is not a function` after the test file closed. Normal browsers have this function, so behaviour is unchanged; environments without it no longer throw. Full `vitest run` after the fix: 22 files, 109 tests, exit 0.
- Native checks on the ARM64 Ubuntu 24.04 server (Go 1.22.2 linux/arm64, gcc 13.3, restic 0.16.4, source copied from this working tree to `~/mcpanel-p1bc-check`, no install, `/srv/minecraft` and the running panel untouched):
  - `go vet ./...`: pass.
  - `go test ./...`: all packages pass (`api` 86.4s; audit, auth, bridge, compat, config, curseforge, mc, mcversion, migration/crafty, modrinth, profiles, restic, store, svc all ok).
  - `go test -race -count=1 ./internal/auth ./internal/store`: pass.
  - `go test -race -count=1 ./internal/api`: run in three parts of 51 tests (same method as C's earlier turn), no data race reported.
    - Part 1 (00): 384 s, 1 failure: `TestCloudUploadSkipsServiceSwitchedOffDuringRun` (`cloud.last not written ... no such file`). Cause: `cloudUpload` sets `cloudState.Running = false` before it writes the audit line and `cloud.last`, and the test helper `waitCloudIdle` only waited for `CloudJobRunning()` to turn false. Test timing bug, not a product failure; normal `go test` passed only because the write usually wins the race.
    - Fix (test only, `cloud_status_test.go`): `waitCloudIdle` now also calls `s.WaitCloudJobs()` so it waits for the upload goroutine itself.
    - Part 2 (01): 516 s, ok. Part 3 (02): 398 s, ok.
    - With the fixed helper: `go test -race -count=1 -run 'TestCloudUpload|TestCloudStatus|TestCloudGet' ./internal/api` passed (46 s); normal run of the same tests passed (11.7 s); `gofmt -l` clean; `go vet ./internal/api` pass.
  - Note for A (minor, not blocking, not changed by C): in `api/cloud.go` the upload goroutine clears `cloudState.Running` before the audit line and `cloud.last` write. Moving that status change after the write (or writing `cloud.last` before clearing Running) would make "not running" mean fully finished and stop a new upload being claimed during that tail.
  - Server temp copy `~/mcpanel-p1bc-check` and helper files removed after the checks; `/srv/minecraft` and the running panel were not touched.
- Frontend checks here (Windows, Node v26.15.1): eslint exit 0; `vitest run` 22 files / 109 tests exit 0; `npm audit --omit=dev` 0 vulnerabilities exit 0; `vite build` exit 0, `web/dist` rebuilt (`index-Cxfpa5FD.js`).
- Not tried: real browser/phone, real cloud accounts, installing the update.

# Agent C (2027-01-02, Phase 2 review, dev 1740769)
- Reviewed A (e539ee7) and B (1740769): no blocking bug.
- Passed (Linux amd64): go vet, go test, race (auth, store, api 157 tests in batches), eslint, vitest 111, build (matches committed web/dist), npm audit --omit=dev 0. Full npm audit warns about build/test tools only.
- Findings, no item loss, not fixed:
  1. mc/edit.go SpreadLive: when the first stack changed, undo stops at the first slot it cannot restore; later slots keep their copies (message says to check for extras).
  2. Inventory.svelte: owner-tool Save/Remove do not wait for a running change; the server lock refuses the overlap.
  3. docs/RESTIC.md still says the lock is process-local.
- Note: a chunk export holds the server until the download ends.
- Not tried: ARM64, real server or player, browser, phone.
- Owner test after installing u128: with the player's inventory open, move, split, collect and give (also move an item while the player moves it in game: no duplicate). With the server stopped, try an edit during a backup: a refusal message should show.

# Agent C (2027-01-02, u129 inventory controls, owner-approved)
- Changed: Inventory.svelte, items.js (maxStack), Inventory.test.js, mc/nbt.go (`data` flag), mc/itemdata_test.go (new), web/dist.
- Passed: go vet, go test, eslint, vitest 116, build; Chromium with a pretend server: pick, place, drag, right half/one, left and right drag, Esc, middle click and drag, double click, Shift+click, 1-9, F, slots do not move. Race tests not rerun.
- Not tried: real server, real player, Ender chest and boxes in the browser, phone/touch.
- maxStack is a name list; modded items count as 64.
- Open: Q / drop (owner to decide).
