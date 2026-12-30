# mcpanel handoff

Last updated: 2026-12-26. Update 93 built off-server, NOT installed; see the top of RELEASE-NOTES.md (supersedes "Code still to do" and the Update 92 install steps below). HANDOFF-CODING.md was not in the archive.

## Current state (2026-12-26): read this first
This section supersedes older status and task lists below.

**Update 91 is installed and running** (`active`, `u91`). Old binary: `~/mcpanel-before-u91`. Panel db copy: `/root/mcpanel-db-before-u91`. Source: `~/u91`.
The owner confirmed the post-install checks work, including a backup continuing after the tab was closed.

**Update 92 is built on the server at `~/u92/mcpanel` (sha256 `7078baaf...`), source `~/u92`, NOT installed.** It fixes the shutdown gap: stop/restart now stops schedulers and samplers, ends live status/log streams, closes the bridge listener, then waits for any running cloud upload or restore before exiting; new cloud jobs are refused once shutdown starts. It also adds online move/split/collect on 1.13-1.16 (`replaceitem`, plain items only; extra-data items refused, 1.12 still needs disconnect) and makes `TestInstallFabricServer` independent of host ports 25567/25568. Install commands are in "Install Update 92" below; stop the panel for that install only while no cloud upload/restore is running, because Update 91 does not wait for them.
Passed on Linux arm64 (Go 1.22.2, Node 24.24.0): gofmt, go vet ./..., go test ./... (shutdown tests repeated 10x), race tests for internal/mc and changed internal/api tests, frontend npm test (17 files, 73 tests), lint and build (dist unchanged). Not tried: service stop during a real cloud job, the old `replaceitem` forms on a real 1.13-1.16 server, the `TimeoutStopSec` drop-in on the live service.

**Rules**: do not touch Crafty or port 25565. Back up first. Try risky things on a spare server.

**Test next**
1. Player inventory, online and offline; change one item on a spare server or test player.
2. Cloud restore per service (Drive, MEGA, Dropbox, B2), spare server only.
3. Upload over 200 MB (check free disk; nginx needs `client_max_body_size 4g`).
4. Map and Biomes views, modded dimensions.
5. Install a mod or modpack from CurseForge.
6. Staff and viewer limits.
7. Paper, Forge, NeoForge, Vanilla 1.12.2 and 26.x when available.

**Code still to do**
1. Offline inventory not opening or not editable (needs version, loader, symptom).
2. 1.12 live inventory for move/split/collect (needs a way to read slots without `data get`); extra-data items before 1.17 still need disconnect.
3. 1.13-1.15 missing map sections, modded dimensions, item pictures and textures.
4. Staff 2FA, Fabric jar checksum, safer key storage.
5. UI: fewer pages, URL routing, expired session.
6. Later, only if wanted: NBT editor, AI assistant (design not approved).

## Install Update 92
Not installed yet. Do this only while no cloud upload or restore is running (Update 91's stop does not wait for one).
```sh
# 1. Backups and the stop-timeout drop-in
sudo cp -a /usr/local/bin/mcpanel ~/mcpanel-before-u92
sudo cp -a /var/lib/mcpanel /root/mcpanel-db-before-u92
printf '[Service]\nTimeoutStopSec=13h\n' | sudo tee /etc/systemd/system/mcpanel.service.d/70-shutdown.conf
sudo systemctl daemon-reload
systemctl show mcpanel -p TimeoutStopUSec        # expect 13h (or 46800000000)
# 2. Install and start
sudo systemctl stop mcpanel
sudo install -m 0755 ~/u92/mcpanel /usr/local/bin/mcpanel
sudo systemctl start mcpanel
systemctl is-active mcpanel                     # expect: active
/usr/local/bin/mcpanel version                  # expect: u92
```
Rollback: `sudo systemctl stop mcpanel && sudo install -m 0755 ~/mcpanel-before-u92 /usr/local/bin/mcpanel && sudo systemctl start mcpanel` (the drop-in can stay).
What to see: panel opens; live log and status still work. Optional safe check: start a cloud upload, then in a second terminal run `sudo systemctl restart mcpanel` and watch `journalctl -u mcpanel -f` show "waiting for the running cloud upload or restore to finish before exit", then "mcpanel stopped"; after it returns, the upload has finished and the button works again. Do not stop the Minecraft server for this.

## Where we are
- Update 91 installed (2026-12-26): includes Updates 87-90 (Log4Shell fix for old Vanilla, 1.8-1.12 item pictures, live data over RCON without the bridge, gap fixes) and the per-service cloud checks; binary backup `~/mcpanel-before-u91`, source `~/u91`.
- Update 86 installed and cloud restore worked (owner, 2026-12-26); this supersedes the pending items below.
- Standing rule (owner, 2026-12-25): all features for 1.12 through 26.x and future releases; status in docs/VERSIONS.md.
- Update 86 (cloud restore failure fix, full version audit):
  - Root cause found on the server 2026-12-25 23:27 UTC: `world/playerdata/*.dat` were owner-only (`-rw-------`, ACL mask `---`),
    so restic run as `mcpanel` exited 3 (`permission denied`) and cloud restore stopped at "could not save a safety backup".
    Restic exit 3 still writes a partial snapshot; partial snapshots for `main` were removed.
  - Server-side repair already live (verified): playerdata files made group-readable; `main` drop-in changed to repair
    group read on every stop; real backup `83e9540d` made; all four cloud copies synced (rc=0); installed
    `/etc/systemd/system/mcserver@.service` got the `ExecStopPost` repair line (backup `.bak-before-u86`).
  - Code: partial snapshots removed at once and reported; permission-denied safety-backup message; Settings round-trip
    on versions without `simulation-distance`; datapacks refused on 1.12; `docs/VERSIONS.md` now audits all features.
  - Built at `~/u86/mcpanel` (sha256 `fdcb894c...`), source `~/u86`, **not installed yet**; commands in
    "Install Update 86" below.
  - Checks: gofmt, go vet ./..., go test ./... passed on Linux arm64 (Go 1.22.2), including new restic partial-snapshot
    tests, permission-message test, settings round-trip and datapack tests. Frontend unchanged; npm not run.
  - Not tried on the real server: clicking Restore from a cloud copy again after the fix; a real 1.12.2 or 26.x server.
- Update 85 (includes 83 and 84) installed; owner confirmed on 2026-12-26 and the server was checked:
  `mcpanel.service` active (running), started 2026-12-25 23:19:49 UTC, 0 restarts, binary
  `/usr/local/bin/mcpanel` dated 2026-12-25 23:19, backup `~/mcpanel-before-u85`, source `~/u85`.
- Owner confirmed on 2026-12-26: restic password file copy saved off the server; GitHub repo made private;
  cloud backups tested and Dropbox sign-in fixed. Server check: rclone 1.76.1, and four remotes are saved in
  `/var/lib/mcpanel/rclone.conf`: google (drive), mega, dropbox, b2 (hard_delete on mega and b2).
- Tests A2 (1.12.2 Forge) and A3 (26.x Vanilla) are blocked: the owner does not have those servers now.
- Update 84 (1.12+ support) and Update 83 (26.x folders, inventory 1.8+, 1.21.5+ editing) are inside Update 85.
- Update 82, 81 and 80 are on the server (`~/mcpanel-before-u80`, `~/u80`, `~/u81`, `~/u82` exist; Update 82
  install was confirmed by the owner on 2026-12-25). Update 82 gives stable distinct colours for modded biomes.
- 2026-12-25: the current task list is "Next steps" below.
- Update 81 (Replace button, 4 GB uploads, 20 MB editor, 2 GB CurseForge zips): checked off-server
  2026-12-25 on Linux amd64 (gofmt, go vet, go test, 73 frontend tests, lint, build; shipped dist matches).
  nginx needs `client_max_body_size 4g` in `/etc/nginx/sites-available/mcpanel` or large uploads are refused.
  Not tried: Replace in a browser, a real large upload, ARM64.
- Update 80 installed (2026-12-25): maps for pre-1.13 worlds, a Biomes view on the Map page, and
  inventory viewing for 1.13+ (1.21.5+ equipment layout shown view-only, offline editing refused).
  Map tile cache is now `v3`. Build binary backup: `~/mcpanel-before-u80`, source: `~/u80`.
- Update 79 installed (2026-12-25): Restore from a cloud copy button on Backups (Google Drive, MEGA,
  Dropbox, Backblaze B2), cloud connection checks, service hints, hard delete for MEGA/B2. Official
  rclone 1.76.1 installed at `/usr/local/bin/rclone` (Ubuntu's 1.60 package has no MEGA backend).
  Binary backup: `~/mcpanel-before-u79`, source: `~/u79`.
- Update 78 installed (2026-12-25): maps for 1.13-1.15 worlds, cloud restore notes in `docs/RESTIC.md`,
  and the CurseForge install test fixed (`type: mod`). Binary backup: `~/mcpanel-before-u78`, source: `~/u78`.
- Update 77 installed (2026-12-25). Owner tested CurseForge/modpack install.
- HTTPS works at https://<panel-domain>. nginx is shared with Crafty (<crafty-domain>).
  Panel file: `/etc/nginx/sites-available/mcpanel`, certificate by certbot. Do NOT run `scripts/enable-https.sh`
  (ports 80/443 belong to nginx). `trustedProxies` is 127.0.0.1/32; old config in `config.json.before-https`.
- `/about` and `/privacy` are static nginx pages in `/var/www/mcpanel-info` (needed by Google; not in this repo).
- Google Drive connected (Cloud project `mcpanel`). Upload and restore from the Drive copy tested 2026-12-25:
  RESTORE OK, 184 files, `/tmp/restore-test.6wlLjq/srv/minecraft/main/world/level.dat` present.
- PC backup (Update 67) and restore test done 2026-12-24. Live restore notes are in `docs/LIVE-TEST-NOTES.md`.

## Install Update 86

On the server (SSH as `ubuntu`), in this order:

```
cp -a /usr/local/bin/mcpanel ~/mcpanel-before-u86
sudo install -o root -g root -m 0755 ~/u86/mcpanel /usr/local/bin/mcpanel
sudo systemctl restart mcpanel
systemctl is-active mcpanel
/usr/local/bin/mcpanel version
```

Expect `active` and `u86`. `~/u86/mcpanel` sha256 is
`fdcb894ce7f6b29c3f31aa6202fecd901c482ef41086fa2a7fc854caf8a07ce9`. The old binary is kept at
`~/mcpanel-before-u86`; source is `~/u86`. No config, unit or frontend file changes are needed for
the code update (the `main` drop-in and `mcserver@.service` were already repaired on the server).

## Next steps (2026-12-26, the only current list; overrides CURRENT_STATE.md and TASK_TRACKER.md)

### A. Owner
1. Install Update 86: commands in "Install Update 86" above; expect `active` and `u86`.
2. Retry **Restore from a cloud copy** for `main` from Dropbox after installing: make sure `main` is stopped,
   Backups -> Restore from a cloud copy -> Dropbox. Expect the safety backup to succeed and the restore to finish.
   (Root cause and all four cloud copies were fixed and checked directly; the button was not clicked again yet.)
3. Test a 1.12.2 Forge server: blocked, owner does not have one now. When available: spare port (never 25565),
   Java 8; check inventory, set one slot while online, map, item pictures.
4. Test a 26.x Vanilla server: blocked, owner does not have one now. Needs Java 25; check inventory and map.
5. ~~Install Update 85~~ done; verified running on 2026-12-26.
6. ~~Keep a copy of the restic password file off the server~~ done (owner, 2026-12-26).
7. ~~Make the GitHub repo private~~ done (owner, 2026-12-26). Keep it private.
8. ~~Cloud: verify accounts, test cloud and Dropbox~~ done (owner, 2026-12-26). Server shows google, mega,
   dropbox and b2 saved. Optional later: restore from a MEGA/Dropbox/B2 copy clicked in a browser.

### B. Code, in this order
1. Fix whatever the tests in A find (waiting for owner tests 3 and 4).
2. ~~Audit every feature for 1.12 to 26.x and record it in docs/VERSIONS.md~~ done 2026-12-26 (Update 86):
   loader/version detection, server creation, mods/plugins/datapacks/modpacks/maps, console, settings, live
   player data, inventory, map/biomes/chunk export, pictures, backups/cloud, files and gaps/not-tried list.
3. Modded dimensions on the map.
4. Before 1.17 while online: move, split, collect (now the player must disconnect). 1.12 live inventory reading.
5. Vanilla 1.12-1.18 servers created by the panel: add the Log4Shell mitigation.
6. 1.13-1.15 global-palette map sections (rare). 1.12 item pictures with other file names or colour variants.
7. File editing for any type (DECISIONS.md). Modded block textures that look wrong (need mod + block name).
8. Staff 2FA setup.
9. Small cleanup: Support card says live positions need the Fabric bridge (1.16+ has RCON live positions) and
   has a garbled separator character; fix when the frontend is next rebuilt.

### C. Waiting
- Owner installs Update 86 and retries the Dropbox cloud restore of `main`.
- Owner tests A3 and A4, until the owner has a 1.12.2 Forge server and a 26.x Vanilla server.
- Browser tests: staff limits, Mods tabs, real CurseForge API, My account, pre-1.13 map, Biomes button,
  Replace, large upload, cloud restore button (after Update 86).
- AI assistant design: not approved, no code.

## Project
Self-hosted Minecraft Java control panel (pre-1.0). Go backend, Svelte 4 frontend embedded in the binary.
Owner: Abdellah (beginner). He wants direct, short, token-efficient work, several tasks per run, and upload and
install commands together, saying which window to use and what he should see.

## Environment
- Host: Ubuntu 24.04 ARM64, user `ubuntu`. SERVER_IP and KEY_FILE are in HANDOFF.local.md (never commit it).
- Panel: `mcpanel.service`, binary `/usr/local/bin/mcpanel`, config `/etc/mcpanel/config.json`, data dir `/var/lib/mcpanel`.
- Test server: `/srv/minecraft/main` (Fabric 1.21.1, port 25566). Added servers: `/srv/minecraft-servers`.
- A live Crafty server uses port 25565 on the same host. Never touch it.
- PC: PowerShell, key in `$HOME\Downloads`.

## Rules
- Run go vet, go test, npm test, npm run lint, npm run build. Ship `backend/internal/web/dist`.
- Update RELEASE-NOTES.md and this file. ZIP without node_modules and .git.
- Back up the binary before installing. State what was not tried on the real server.
- Keep the security model: roles, CSRF, confined paths, read limits. No `style="..."` in Svelte (CSP).
- Keep the repository private.

## Features
Servers (create for Vanilla, Fabric, Paper, Quilt, Forge, NeoForge), console, players, inventory, map, backups,
schedules, alerts, mods, files, MCP access. UI follows docs/design/mcpanel.html.

## Awaiting owner test (Updates 58 to 63)
Multi file/folder upload, mod on/off and update (Modrinth only, old file kept as .jar.disabled),
text files up to 5 MB, map grid, axes and chunk selection.
Update 60: one live performance chart (colors, axes, grid, zoom, time pick) and chunk export zip
(`POST /api/instances/{id}/map/export`, owner/config only, selected chunks as region files).
Update 61: Overview uses the same `Live` component (`embedded`) instead of the old TPS telemetry chart.
Update 62: crash analyzer (`GET /api/instances/{id}/crash`, card in Maintenance and on Overview when failed),
Start resets systemd failed/start-limit state, Kill button (`power` action `kill`, confirmed, no save),
automatic Modrinth dependency installs (up to 12, one pre-install backup, rollback of newly written files),
port checks restored in `checkInstall` (other server's `server-port` and local bind probe), Ctrl+K finds servers,
`docs/AI-AGENT-DESIGN.md` (design only). Stale docs note: `docs/LIMITATIONS.md` frontend-blocker section predates the
current build; `docs/IMPLEMENTATION-STATUS.md` is older than Updates 58 to 63.
Update 63: Live chart ranges (Today, 12h, 6h, 1h, 30m, 10m, 1m, Seconds), zoom +/- retained, pointer/touch
hover, drag/click pin, Clear and arrow/Home/End/Escape keyboard access; new 3-second perf sampler with daily JSONL
files `<dataDir>/perf/YYYY-MM-DD.jsonl` (owner-only, 31-day prune, loaded on restart) and
`GET /api/instances/{id}/live/history?range=...`; map grid/frame aligned to the map box and viewBox fitted to the
rendered box; panel-wide pixel checkboxes/radios, row/button spacing, themed History sparklines, polished Quick
actions (Save World saving/disabled state). The existing `/live` and one-minute in-memory History are unchanged.
Update 80 checks: frontend npm test (17 files, 73 tests), lint and build passed on Windows; on the server
`gofmt -l .` clean, `go vet ./...` and `go test ./...` passed (Linux arm64), including `TestRegionImageBefore113`,
`TestDrawBiomes`, `TestInventoryVersions`, `TestWorldMapEndpoints`. Not tried: real pre-1.13 world,
Biomes view in a browser, real 1.13-1.20.4 / 1.21.5 player files.
Update 86 checks (on the server, Linux arm64, Go 1.22.2): `gofmt -l .` clean, `go vet ./...` clean, `go test ./...`
passed all packages; targeted tests `TestBackupRemovesPartialSnapshot`, `TestBackupReportsUnremovedPartialSnapshot`,
`TestBackupFailureWithoutSnapshotDoesNotForget`, `TestSafetyBackupMessage`, `TestPropsRoundTripWhenKeysAreMissing`,
`TestDatapacksAvailable` passed. Binary `~/u86/mcpanel` built with `-trimpath -ldflags="-s -w -X main.version=u86"`,
`version` prints `u86`. Frontend unchanged, npm not run. Not tried: Dropbox restore button again, real 1.12.2/26.x.
Update 85 checks: gofmt, go vet, go test passed on Linux amd64; the old `replaceitem` command for 1.12-1.16 was not
tried on a real server. Update 84 / 83 checks: gofmt, go vet, go test passed on Linux amd64; not tried on a real
1.12.2, 1.8, 1.21.5 or 26.x save/server or ARM64. Not tried on the real server from Update 85: setting an online
slot on a pre-1.17 server, a 1.12 world map, a 1.13-1.20.4 save in a browser.
Update 79 checks: frontend npm test (72), lint and build passed on Windows; on the server `go vet` and
`go test ./...` passed, including `TestCloudUploadAndRestoreFromCopy` (real restic + rclone alias remote,
full upload and restore-from-cloud path). Google Drive copy downloaded and read with official rclone:
93 files, 19 snapshots. Not tried: real MEGA/Dropbox/B2 accounts, restore button clicked in a browser,
restore on the live main server (temp folder only).
Update 78 checks: frontend npm test (69), lint and build passed on Windows; on the server `go vet ./internal/api ./internal/svc ./internal/mc`
and `go test ./...` passed (Linux arm64). Checked: `TestCloudSection`, `TestOAuthToken`, `TestRegionImageBefore116`, full API suite.
Not tried: a real 1.13-1.15 world map.
Update 63 checks: frontend npm test (66), lint, build passed; gofmt, `go vet ./internal/api ./internal/svc ./cmd/mcpanel`
and `go test -c` for api and svc passed with the temporary store stub. Run on Linux first:
`cd backend && go test ./internal/api -run 'TestPerf|TestLiveHistory'`. Check in a real browser: map grid
on the box border at different window sizes, chart hover/touch/keyboard/zoom buttons, and file creation under the
panel data dir. A real day change was not waited out; unit tests cover day selection/bucketing and file reload.
Update 60 checks: frontend npm test, lint, build passed; Go vet and test-binary compile passed
using a temporary stub for store errNotFound under cgo-less Linux; Go tests could not run on the
Windows sandbox.
Update 62 checks: frontend npm test (61), lint, build passed; `gofmt`, `go vet ./internal/api ./internal/svc`
and `go test -c` for api and svc passed with the same temporary stub. Run on Linux first:
`cd backend && go test ./internal/api -run 'TestMapExport|TestCrash|TestKill|TestModInstall|TestInstallFabricServer'`.
Watch especially `TestInstallFabricServer` (port probe) and `TestModInstallAddsRequiredDependencies` (fake Modrinth).

## Open items (older background)
1. Off-server backup copy: Google Drive copy restored and checked 2026-12-25 (184 files, `world/level.dat`).
   Panel Restore from a cloud copy button added in Update 79. Owner confirmed cloud backups tested and Dropbox
   fixed on 2026-12-26; google, mega, dropbox and b2 are saved on the server. Update 86 fixed the cloud-restore
   failure (owner-only playerdata files; partial snapshots now removed; see `docs/RESTIC.md`). Retry the
   Dropbox restore of `main` after installing Update 86; still not tried again by the agent.
2. Accounts page exists (Update 71); TOTP setup for staff is not in the panel.
   Config files can already be edited on the Files page; Settings covers a safe subset of server.properties.
3. Older versions: Update 80 reads pre-1.13 maps and biomes; Update 84 extends pictures to 1.12; Update 83
   adds 26.x folders and 1.8+ inventory (including view and edit). Audit in `docs/VERSIONS.md` (Update 86)
   lists every feature, gaps and what was not tried on a real server. The rare 1.13-1.15 global-palette
   sections, modded dimensions and some 1.12 item pictures are still skipped/missing.
4. 3D pictures for modded blocks exist already (Updates 22/55/76); biome view added in Update 80.
5. AI operations agent: design proposed in `docs/AI-AGENT-DESIGN.md` (Option A, assistant inside the panel);
   awaiting owner approval before any code.

## Before real use
- Git history: checked server repos 2026-12-25, no server address found (old commits 628ae49 / e9c80e7
  are not present). Owner made the GitHub repo private on 2026-12-26. Keep it private.
- Run the Go tests on the server before installing later updates (see commands above).
