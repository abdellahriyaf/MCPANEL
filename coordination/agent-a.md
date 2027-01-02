# Agent A (2026-12-28, Update 117)
- Done: Phase 1 fixes 1-4 with tests. Not installed.
- Blocked: nothing.
- For B: show `leftOut` from the restore response; cloud restore reports it only in the audit log.
- For C: review the fixes (`safety_test.go`, `restic/symlink_test.go`).

# Agent A (2026-12-28, after C)
- Done: web/dist rebuilt, u118 scripts, cloud status has `restoreLeftOut` (list of paths, or null).
- For B: show `restoreLeftOut` on the Cloud screen.

# Agent A: Phase 2 step 1 (2026-12-29)
Done: `backend/internal/mcversion` decides versions; an unknown one blocks version-specific commands. Not installed.
For B:
- Server status now has `versionKnown` (bool) and `versionGroup` ("1.12", "1.13-1.16", "1.17-1.20.4", "1.20.5-1.21.4", "1.21.5-1.21.11", "26.x" or "").
- When `versionKnown` is false, show why and offer "Set version": `PATCH /api/instances/{id}` with `{"mcVersion":"1.21.1"}` (existing route, "config" permission). **Needed before this is installed.**
- Blocked actions answer with an error text that says to set the version.
For C: test unknown versions (empty, weekly snapshot) on throwaway servers, and each group.
Still open for A: read level.dat version, enchanted books on 1.12, Fabric 1.20.1 special case, gear tables in `mc/vanilla.go` still hold their own version numbers.

# Agent A (2026-12-30, Update 122, Phase 2 backend)
- Done (not installed; archive `mcpanel-u122.tar.gz`):
  - Version detection order: active world `level.dat` `DataVersion` (new bounded reader) -> `versions/<v>/` or Forge library folder -> running server reply on loopback (port 25565 always skipped, short deadlines) -> old fallbacks (`version.json`, startup log, jar name). Owner override still wins. Unknown/snapshot/newer save number stops detection and leaves the version unknown with an explanation, so version-specific actions stay off.
  - Central version check: `mc/vanilla.go` gear/enchant/effect/potion tables and `api/log4shell.go` now use `mcversion` (incl. 26.x); new `mcversion/data_version.go` release table 1.12 to 26.4.1.
  - 1.12 enchanted books: online give uses old `give` syntax with numeric ids under `StoredEnchantments`; offline edit writes `StoredEnchantments` for books (`ench` for other items, removing the other key); reading accepts either. Unknown/modded names refused.
  - Removed `profiles/fabric-1.20.1.json` and the `java-player-nbt-1.20.1` checks in `api/ops.go` and `api/itemsearch.go`. All Fabric versions use wildcard `fabric`. Bridge mod stays 1.20.1-only (no profile depends on it).
  - Docs: `docs/VERSIONS.md`, `HANDOFF.md`, `RELEASE-NOTES.md`, `scripts/install-u122.sh`, `rollback-u122.sh`. `web/dist` and frontend unchanged.
- Checks run: gofmt clean; `GOOS=linux CGO_ENABLED=0 go vet ./...` pass; `go build ./...` pass; all 17 package test binaries compile. Unit tests run with `GOOS=js GOARCH=wasm` + Node on a throwaway shimmed copy (never delivered): `mcversion` and `profiles` pass (symlink subtest skipped: wasm cannot make symlinks); `mc` passes except environment-only failures (symlinks, O_DIRECTORY, chmod bits, glob under wasm); changed `api` tests (`TestReadableInventory`, `TestSlotCommand`, `TestCountItems`, `TestJavaForVersion`, `TestLog4jFix`) pass. NOT run: native `go test`/`-race` (cgo/SQLite and Application Control block it here), full `api`/`store` tests (need SQLite/cgo), frontend checks (frontend untouched), and any live server.
- Not tried: detection on a real world save / folder / ping reply, owner "Set version" on such a server, 1.12 book give/edit on a real server.
- For B: no screen change needed for u122. When a save is unknown/newer, status has `versionKnown:false` and `detectionConfidence` names the save number; the existing "Set version" box works unchanged.
- For C: please review u122; update the "Detection and limits" paragraph in `docs/COMPATIBILITY.md` (it is yours) to the new trust order; test detection clues and 1.12 enchanted books on the throwaway servers; the `fabric-1.20.1` label in `scripts/compat-smoke.sh` is only a test folder name and is fine.

# Agent A (2026-12-30, docs only after owner testing)
- Owner reported real-testing bugs; recorded in `HANDOFF.md` > "Owner-reported bugs" and `docs/VERSIONS.md` gaps 13-15. No code changed.
  1. Inventory slow on several versions.
  2. Different enchanted books cannot really be given/placed.
  3. Moving an item on some versions leaves it in the old slot / on the cursor and can duplicate it (high priority).
  4. Paper servers: Map shows only player markers, no Overworld/End terrain in several versions.
- Asked owner for exact versions/loaders, online vs offline, error texts and steps; not received yet.
- For C: bug 4 is in your worldmap/layout files (Paper region lookup); please also add these cases to the compatibility tests when versions are known.
- For B: bug 3 may need a screen check (drag/drop vs buttons) once backend is checked; bug 1 may need lighter inventory polling.
- For next A: start with bug 3 (duplication) and bug 2 (books); ask owner for the missing details before editing.

# Agent A (2026-12-31): Update 124, safety fixes
- Done: login limit, safety snapshot retention (30 days), 7-day trash, B2 keeps removed files, workflow docs.
- Checks: go vet, go test, race tests (api in three parts), eslint, vitest 102, npm audit, npm build: all passed. `web/dist` not changed.
- Not tried: real server, ARM64, real cloud accounts, B2 key or Object Lock steps.

## For Agent B: trash screen (owner only, CSRF as usual)
- `GET /api/trash` -> array, newest first: `{id, kind: "files"|"world"|"leftover"|"server", server, name, path, bytes, deletedAt, expiresAt, by}`
- `POST /api/trash/{id}/restore` body `{"confirm":true}` -> `{"ok":true}`; 409 `{error}` when it cannot be restored (name taken, server running, folder missing).
- `DELETE /api/trash/{id}` body `{"confirm":true}` -> `{"ok":true}` (permanent).
- Without confirm: 409 `{code:"confirmation_required", risk}`.
- Delete calls are unchanged; replies add `trashId` (world, leftover, server) or `trashIds` (files).
- Change the wording that says deletion is permanent: `Files.svelte`, `Worlds.svelte`, `Servers.svelte`.
- Backups page: say that safety copies are outside the limit and are cleared after 30 days.

## For Agent C
- Please review the trash path handling (`api/trash.go`) and `expired()` in `api/backupkeep.go`.

# Agent A (2026-12-31, Phase 1 backend: cloud status + fixes C, D, E, I, J)
- Done (not installed; archive `turn-p1-a.tar`; deleted files: none):
  - Per-service cloud upload history saved in `cloud-status.json` (mode 0600, atomic write) with only `lastSuccess`, `lastTry`, `result`. Survives restart and disconnect/reconnect; failed/skipped tries keep `lastSuccess`.
  - Upload outcomes recorded per service (`ok`, `failed`, `skipped`); repository/switch read errors mark the current and remaining services failed. `cloudUploadResult` never returns `ok` with zero sent; all-off during a run reports `nothing was uploaded: every service was switched off` and does not write `cloud.last`, so the next daily upload is not delayed. Pre-start all-off still refuses before claiming a job.
  - C: `logfile.go` validates the name/suffix and opens once with `mc.OpenInside`; non-regular files/symlinks outside are 404, permission errors 403.
  - D: `cloudSettingsMu` locks read-modify-write and rollback for `rclone.conf` and `oauth.json`; missing files mean none, read/damaged content is an error; `writePrivateFile` uses a unique 0600 temp, syncs and renames; failed open restores previous section; `oauthAppsLocked` rejects damaged JSON.
  - E: `store.go` targeted updates `SetPassword`, `SetTOTP`, `UpdateStaffUser` (transactional UPDATE + `SELECT changes()` check + session delete); `account.go`/`users.go` use them and no longer write whole user records.
  - I: `rollbackAdded`/`rollbackMessage` report new files left behind; `copyNew` reports its own failed cleanup; both modpack paths include leftovers in the reply and audit detail.
  - J: rebuild/mod/console/inventory file errors go through `plainFileError` (raw `*fs.PathError`/`*os.LinkError`/`*os.SyscallError` logged, plain reply); `nbtedit.go` wraps its open error so the API can hide raw paths; rebuild rollback failures have distinct plain messages.
- Checks run here:
  - `gofmt` clean; `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go vet ./...` exit 0; `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./...` exit 0; `go test -c ./internal/api` and `go test -c ./internal/store` (Linux/amd64, CGO off) compile exit 0.
  - Earlier in this turn, a throwaway wasm+Node copy passed `TestPackRollbackReportsFilesLeftBehind`, `TestPlainFileErrorHidesRawFileErrors`, `TestCloudReadErrorsAreNotTreatedAsEmpty`, `TestOAuthSettingsReadErrorsAndPrivateSave`, `TestCloudUploadResultNeverOkWhenNothingSent`, `TestCloudStatusRecordKeepsLastSuccessAndRejectsDamage`. Final edits were only vetted/compiled.
  - Frontend (unchanged): `npm ci` exit 0 (used temp Node v26.15.1; Node 22 npm was missing node-gyp), `npx eslint .` exit 0, `npx vitest run` 22 files / 107 tests passed, `npm audit --omit=dev` 0 vulnerabilities exit 0, `npm run build` exit 0 and regenerated `backend/internal/web/dist` with no diff.
- NOT run here: native `go test ./...` and `go test -race ./internal/api ./internal/auth ./internal/store` (Windows host, no cgo/SQLite or Linux runtime); these need Agent C/D on Linux. Not tried: real server, real cloud accounts, ARM64, browser.
- For B (`GET /api/cloud` addition):
  - `services` is an object keyed by each currently connected service (same names as `connected`; unconnected services are omitted even though history is kept on disk for reconnect).
  - Each value is always `{"lastSuccess":"","lastTry":"","result":""}` with empty strings when never tried. Timestamps are RFC3339 UTC (`Z`); `result` is `"ok"`, `"failed"`, `"skipped"`, or `""`.
  - `lastSuccess` moves only for `ok`; `lastTry` moves for every recorded try. `skipped` means the service was switched off during an upload before its turn. There is no separate older-failure timestamp: show the latest failed/skipped try from `lastTry` + `result`; show `Never` when `lastSuccess` is empty.
  - `GET /api/cloud` returns 500 if `rclone.conf` or `cloud-status.json` is unreadable/damaged.
- For C: please review the changes and tests (`cloud_status_test.go`, `cloud_config_test.go`, `api_fixes_test.go`, `store/users_update_test.go`), run native `go test ./...` and the required race tests on Linux, and cover one failing + one off service, restart, disconnect/reconnect and each fix. Added tests include an all-off-mid-run upload (no `cloud.last`) and disconnect/reconnect history retention.

# Agent A: Phase 2 (2027-01-02, based on dev 56e9d9e)
Done, each with a test:
- F: `api/oplocks.go` adds a file lock (`server-<id>.lock` in the data folder) to the per-server lock. `lockServer` now returns an error and fails closed. `BackupServer` takes it (waits up to 1 minute).
- G: confirmed (no stopped check). `api/chunkexport.go` now requires a stopped server and holds the lock for the whole download.
- Duplication: `mc/edit.go`, `mc/collectlive.go` re-read before removing. A copy is taken back only if its slot still holds what was placed. `mc/dupe_test.go` doubled items on the old code.
- `api/cloud.go`: Running is cleared last.

Refusal texts (HTTP 409, field `error`):
- "another operation on this server is running (for example a backup); try again when it has finished"
- "stop the server before exporting chunks"
- "the player changed that slot during the move; ..." and similar for split and collect

Checks (Linux amd64, Go 1.22.2, Node 22, restic 0.16.4, normal user): gofmt clean; go vet; go test ./...; race auth and store; race api all 157 tests, run in small groups; npm ci, eslint, vitest 109/109, npm audit 0, build (same files as on dev). All passed.
NOT run: ARM64, real server or player, real systemd, `mcpanel backup` from a timer, browser.

Limits: a player acting between the last re-read and the removal can still duplicate; systemctl, boot and crash restarts ignore the lock; a slow export download keeps Start refused; each move sends two or three more RCON commands.
Not changed: slow inventory, enchanted books (owner details were not given).

For B: check that the refusal texts show on Players and Map. The export already shows `error`; no code change expected there.
For C: review; test move, split, collect on a real 1.13-1.16 and 1.17+ server while the player has the inventory open; books, potions, enchants. Paper Overworld and End map: cause unconfirmed, get the folder named on the Map page and the list of `region` folders from the owner.
For D: `mcpanel backup` must run as a user that can write the data folder.
