# Update 129 (2027-01-02, Agent C): inventory controls; installed, owner reports all good (2027-01-02)
- u129 includes u127 and u128, so the Phase 1 and Phase 2 entries below are installed too, although their headings record the earlier state. Individual test items were not reported.
- Left click picks up again; dragging moves without spreading; messages no longer push the slots down.
- Middle click copies a full stack (owner only; items with extra data are refused).
- Shift+click and dropping onto a part-filled stack only ask for what fits.
- Not included: Q / click outside to drop (it would delete items for good).

# Phase 2 review (2027-01-02, Agent C)
- No code changed. Both Phase 2 halves reviewed; build as u128. NOT installed.

# Phase 2 screens (2027-01-02, Agent B), NOT installed
- Refused inventory moves now show and the slots are re-read. One change at a time. Inventory opens and refreshes without waiting for item pictures.

# Phase 2 back end (2027-01-02, Agent A); NOT installed
- Item duplication: online move, split and collect (1.13+) re-check the first stack before removing or reducing it. A very small timing window remains.
- A backup and a start of the same server can no longer overlap, also with `mcpanel backup` running as its own process. Starting the service outside the panel is not covered.
- Chunk export now needs a stopped server and holds it until the download ends.
- A cloud upload shows as finished only after its audit line and `cloud.last` are written.
- Not changed: slow inventory, enchanted books, Paper map. Not tried on a real server. Checks: `coordination/agent-a.md`.

# Update 127 (2027-01-01, Agent D): Phase 1 release; NOT installed yet
- Contains the Phase 1 changes below: each cloud service shows its own last success and last try, plus the small safety fixes.
- One install script for this and later updates: `make VERSION=u127 backend`, then `sudo sh scripts/install.sh`. If a step fails, the old panel is put back.
- Undo: `sudo sh scripts/rollback.sh` keeps current panel data (u126 ignores the new `cloud-status.json`). `--restore-data` also brings back the data from before the install, which undoes account and password changes made since.
- Cloud history starts with this version: every service shows "Never" until its first upload afterwards.
- Backups page: safety copies older than 30 days are cleared at the first normal backup after that.
- `deploy/mcpanel.service.example` and `docs/INSTALLATION.md`: allow the folder above the server folder, so the trash works. Installed service files are not changed.
- Checks (amd64): see `coordination/agent-d.md`. Not tried: real server, real systemd, ARM64 build of this version, browser or phone, real cloud accounts.

# Phase 1 screen (2027-01-01, Agent B): per-service cloud upload history; NOT installed
- Online backup: the "Upload to" list is now a table with one line per connected service: its upload switch (On/Off), last successful upload (or "Never"), and latest try (Done, Failed, Skipped, or Never, with the time). A failed or skipped try never hides the last success. On phones each service becomes a card.
- Needs the Phase 1 backend (Agent A) for the history; without it every service shows Never. Screen files rebuilt; no server code changed.
- Map: the save/export cleanup timer no longer throws in test or browser-like environments without `URL.revokeObjectURL` (it was the cause of the occasional WorldMap test error). No visible change in normal browsers.
- Checks: eslint, vitest (22 files, 109 tests), npm audit 0, vite build; on the Linux ARM64 server `go vet ./...`, `go test ./...` and the race tests for `auth`, `store` and `api` (api in three parts) all passed after fixing a test-helper timing flake in `cloud_status_test.go`; details in `coordination/agent-c.md`. Not tried: real browser (desktop or phone), real cloud accounts, real server install, ARM64 install.

# Phase 1 backend (2026-12-31, Agent A): cloud upload history and small safety fixes; NOT installed
- Cloud: `GET /api/cloud` now includes `services` for every connected service, each with `lastSuccess`, `lastTry` and `result` (`ok`, `failed`, `skipped`, or empty if never tried). It is saved as `cloud-status.json` in the panel data folder, so it survives restarts, disconnects and reconnects. A failed or skipped try never changes `lastSuccess`; no tokens or raw errors are stored.
- An upload reports `nothing was uploaded: every service was switched off` when every service was switched off before its turn, and does not write `cloud.last`, so the next daily upload is not delayed. The overall result is `ok` only when at least one service was uploaded and none failed.
- Settings: `rclone.conf` and `oauth.json` share one lock; read errors or damaged content fail instead of counting as empty; writes use a unique private temporary file and keep the old settings if sign-in or the folder check fails.
- Accounts: password, two-step login and staff edits update only their own fields instead of writing the whole account back.
- Logs: a requested log is opened once inside the server's `logs` folder, so a swapped symlink or a path name cannot be read.
- Pack rollback now reports any newly copied files it could not remove, including the file whose copy failed.
- File-operation errors in rebuild, mod, console and inventory actions are logged and answered in plain words instead of raw paths.
- Checks passed here: `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go vet ./...`, `go build ./...`, compile-only `go test -c` for `internal/api` and `internal/store`; frontend `npm ci`, `npx eslint .`, `npx vitest run` (22 files, 107 tests), `npm audit --omit=dev` (0 vulnerabilities) and `npm run build` (regenerated `web/dist` identically). NOT run here: native `go test ./...` and `go test -race ./internal/api ./internal/auth ./internal/store` (Windows host without cgo/SQLite), real server or cloud accounts, ARM64.

# Update 126 (2026-12-31, Agent D): choose which cloud services get uploads; NOT installed yet
- Online backup: an on/off box per connected service. All on by default. Applies to daily and manual uploads.
- A switched-off service keeps its copy (it gets older) and can still be restored from.
- Switching off during an upload skips that service if it has not started yet; an upload already running finishes.
- If the saved switches cannot be read, nothing is uploaded and the screen says so.
- Not tried: real cloud accounts, real server, ARM64, browser look (phone or desktop).
- Install: `make VERSION=u126 backend`, then `sudo sh scripts/install-u126.sh`; undo: `sudo sh scripts/rollback-u126.sh` (the old program ignores the switches and uploads to all).

# Update 125 (2026-12-31, Agent B): trash screen, installed; owner reports all good (2026-12-31)
- New owner-only Trash tab under Backups & Files: list, restore, delete forever (both ask first).
- Delete messages on Files, Worlds and Servers now say items go to the trash for 7 days. Backups page explains safety copies.
- Screen files rebuilt. No server code changed.
- Install: `make VERSION=u125 backend`, then `sudo sh scripts/install-u125.sh`; undo: `sudo sh scripts/rollback-u125.sh`.

# Update 124 (2026-12-31): safety fixes, installed; owner reports all tests passed (2026-12-31)
- Sign-in tries are counted before the password or code is checked. An IPv6 /64 counts as one address.
- Backup limits never count or remove pre-restore and pre-mod-install snapshots. Those older than 30 days are cleared after the next normal backup; they can also be deleted on the Backups page.
- Deleted worlds, files, leftover folders and servers go to a 7-day trash (`.mcpanel-trash` beside the server folder). If they cannot be moved there, nothing is deleted. There is NO trash screen yet.
- B2: permanent delete is off (also for saved settings); removed files stay as hidden versions. See `docs/CLOUD-B2.md`.
- Rolling back: the old program may list `.mcpanel-trash` as a leftover folder (do not delete it) and its limits can remove safety snapshots again.
- Screen files unchanged. Not tried: real server, ARM64, real cloud accounts.
Install: `make VERSION=u124 backend`, then `sudo sh scripts/install-u124.sh`; undo: `sudo sh scripts/rollback-u124.sh`.

# Update 123 (2026-12-30): four owner-reported bugs, built and tested off-server, NOT installed
- Online moves, splits and collects undo the new copy if the old slot cannot be changed. If that cannot be confirmed, the panel says to check for an extra copy (it never deletes the only copy).
- A confirmed move leaves nothing on the mouse; late refreshes are ignored; no refresh while an item is held.
- Potions, arrows and enchanted books can be dragged onto a slot, online and offline (offline writes the save after a backup).
- 1.12 online moves and splits keep item data.
- Still refused: splitting or collecting items with data while online on 1.17+.
- Faster: server detection cached 10 s; inventory is re-read every 5 s only for online players.
- Map: also looks in Bukkit's world-container and says which folder it searched. Paper's standard folders were already covered, so the cause of the missing terrain is NOT confirmed.
- Includes Update 122. Not tried on a real server.
Install: `make VERSION=u123 backend`, then `sudo sh scripts/install-u123.sh`; undo: `sudo sh scripts/rollback-u123.sh`.

# Update 122 (2026-12-30): version detection and 1.12 enchanted books, built and tested off-server, NOT installed
- Version detection order: the active world save's save number (`level.dat`), then version folders on disk, then the running server's reply (loopback only, port 25565 always skipped), then the older file clues. The owner's "Set version" choice still wins.
- A world save the panel does not know (snapshot, pre-release or newer than 26.4.1) leaves the version unknown with an explanation; version-specific actions stay off until the owner sets the version.
- Built-in vanilla gear, enchantments, effects, potions and the Log4Shell start flags now use the one central version check (including 26.x) instead of their own tables.
- Enchanted books work on 1.12: giving to an online player uses the old give syntax with numeric enchant ids; offline editing writes `StoredEnchantments` (not `ench`).
- The `fabric-1.20.1` profile is removed; every Fabric version uses the one wildcard Fabric profile. The optional bridge mod is still 1.20.1 only.
- Screen files (web/dist) not changed. Not tried on a real server: new detection clues, Set version on such a server, and 1.12 book giving/editing.
- Follow-up (2026-12-30, docs only): owner-reported bugs from real testing are recorded in `HANDOFF.md` (slow inventory on some versions, enchanted books not giving/placing, moving an item can leave/duplicate it, Paper map missing Overworld/End terrain). Not fixed yet.
Install: `make VERSION=u122 backend`, then `sudo sh scripts/install-u122.sh`; undo: `sudo sh scripts/rollback-u122.sh`.

# Update 121 (2026-12-30): phone screen fixes, built and tested off-server, NOT installed
- Players, Backups, Accounts and Audit rows show as cards on phones.
- Backup limit shows empty (not 0) and cannot be saved when it cannot load.
- Power buttons show words on phones; buttons and boxes are at least 40 px tall (tight item grids unchanged).
Install: `make VERSION=u121 backend`, then `sudo sh scripts/install-u121.sh`; undo: `sudo sh scripts/rollback-u121.sh`.

# Update 120 (2026-12-29): built and tested off-server, NOT installed
- Includes Phase 2 step 1: one version check. With an unknown version, version-specific actions are refused.
- "Set version" box for such servers (owner). Config-file servers are told to edit the config file.
Install: `make VERSION=u120 backend`, then `sudo sh scripts/install-u120.sh`; undo: `sudo sh scripts/rollback-u120.sh`.

# Phase 2 step 1 (2026-12-29): central version check, NOT for install yet
- One place decides what each Minecraft version can do.
- If the version cannot be read (or is a weekly snapshot), version-specific commands are refused instead of assuming the newest.
- Install waits for the "Set version" screen. Tested with automatic tests only.

# Update 119 (2026-12-29): built and tested off-server, NOT installed
- After a restore from a cloud copy, the Cloud screen lists shortcuts that were left out.
- Includes everything in Updates 117 and 118. Screen files (web/dist) rebuilt.
Install: `make VERSION=u119 backend`, then `sudo sh scripts/install-u119.sh`; undo: `sudo sh scripts/rollback-u119.sh`.

# Update 118 (2026-12-28): screen fixes, built and tested off-server, NOT installed
- Progress bar and cloud status stop checking in hidden tabs; progress checks slowly when idle. Map checks for players only while the server is on.
- Live log: Pause, keeps your place, Reconnect after a lost connection.
- Restoring a backup from this computer lists shortcuts that were left out.
- New screen audit: docs/UI-AUDIT.md.
The screen files (web/dist) are rebuilt. While an online upload runs, manual backup and restore are refused.
Install: `make VERSION=u118 backend`, then `sudo sh scripts/install-u118.sh`; undo: `sudo sh scripts/rollback-u118.sh`.

# Update 117 (2026-12-28): safety fixes, built and tested off-server, NOT installed
- A backup with shortcuts (symlinks) can now be restored. Shortcuts that stay inside the server folder are kept; others are left out and listed in the audit log.
- Online upload and backups take turns. The backups are checked before each upload.
- Files an upload would delete are moved to `mcpanel-backup-removed/<date>` in the cloud (B2 keeps old versions itself).
- Live status and log close after sign-out.
- The export zip upload has 10 minutes instead of 30 seconds.
Not tried: real server, ARM64, real cloud accounts.
Install: `make VERSION=u117 backend`, then `sudo sh scripts/install-u117.sh`; undo: `sudo sh scripts/rollback-u117.sh`.

# Update 116: built and tested off-server, NOT installed
- Potions, splash, lingering, tipped arrows and enchanted books (each level) are tiles inside All Items; clicking gives to an online player. The separate panel is removed.
- Beds and banners use pictures drawn by the panel.

# Update 115: built and tested off-server, NOT installed
- New panel: give potions, splash, lingering, tipped arrows and enchanted books to an ONLINE player.
- Not done: offline players, these items as tiles inside All Items, potions tab stripes. Commands not tried on a real server.

# Update 114: built and tested off-server, NOT installed
- Potion effects: one icon per potion, then Normal / Longer / Stronger.
- Beds and banners show their wool colour with a word (stand-in picture).
- Spawn eggs use the latest release's coloured picture if it has been downloaded (not confirmed on a server).
- Not done: potion, arrow and book items; potions tab stripes.

# Update 113: built and tested off-server, NOT installed
- All Items tabs and order follow the Minecraft 26.1 creative menu (list from github.com/destruc7i0n/item-groups-dumper). Items the server lacks are hidden.
- Not done: potion, arrow and book variants, blank pictures, spawn egg colours, potions tab stripes. 1.12 names may differ and land in "Not in the creative list".

# Update 112: built and tested off-server, NOT installed
- Potion list in the effects panel is now a grid of effect icons (+ longer, II stronger).
- Not done: potion, splash, lingering, tipped arrow and enchanted book ITEMS in All Items.

# Update 111: built and tested off-server, NOT installed
- All Items: each tab is ordered by kind, colour, wood and material. "Other" tab removed (leftovers go to Ingredients).
- 3D block pictures are smoothed; Heavy Core drawn from the correct parts of its texture.
- Not done: potion and tipped arrow variants, enchanted books per enchantment, spawn egg colours, effect/brewing panel redesign.
Install: `make VERSION=u111 backend`, then `sudo sh scripts/install-u111.sh`; undo: `sudo sh scripts/rollback-u111.sh`.

# Update 110: built and tested off-server, NOT installed
- Item list now reads the game file of the detected version (it showed only 36 gear items). Creative-style tabs, mod tabs, scrolling grid.
- Fixed dark text on dark in the potion list and result message; enchanting panel polished.
- Not done: potion variants and per-enchantment books in the item list.

# Update 109: built and tested off-server, NOT installed
- Shield picture drawn from the game files; any picture that cannot load is left blank. Includes 108.

# Update 108: built and tested off-server, NOT installed
- Enchant, effects and item panels restyled after the owner's picture; effect icons come from the game files. Includes 107.

# Update 107: built and tested off-server, NOT installed
- Enchanting, effects and potions use a built-in vanilla list chosen by the Minecraft version. No export zip, mod or game jar needed; game files still win when readable.
- Effect levels stop at what vanilla play can give (for example Speed II), checked on the server too.
- Enchant, Effects and All items use the panel's theme. Export upload removed from the screen.
- Offline effects still wait in the queue and are given at next login.
- Item pictures missing for the server's version now come from the latest release (downloaded onto the server), with a list of renamed items.
Not tried: browser, real server, real Mojang download.
Install: `make VERSION=u107 backend`, then `sudo sh scripts/install-u107.sh`; undo: `sudo sh scripts/rollback-u107.sh`.

# Update 106 (2026-12-27): built and tested off-server, NOT installed
- Map: Nether, End and Overworld now read the region folder with the newest saved chunks, not just the first folder that exists (likely cause of the Paper map problem; not confirmed on a Paper server).
- Owner reports 1.12 and other versions good.
- Checked in code: staff two-step login (My account) and per-address login limits already exist.
- Still open: NBT editor, safer secret storage, remaining security review items.

# Update 105 (2026-12-27): built and tested off-server, NOT installed
- Own block-style design for All Items, Enchanting and Brewing. No game pictures used.
- All Items has the panel's own groups when the server's creative tabs are unknown.
- Drawn item icons removed; an item without a real picture is blank.
- Owner dropped modded enchantment/effect support and the original-textures look. export-mod/core is unused.
Install: build ./mcpanel with VERSION=u105, then `scripts/install-u105.sh`; undo: `scripts/rollback-u105.sh`.
Not tried: browser, real server.

# Unfinished inventory redesign, fixes (2026-12-27): checked off-server, NOT installed
- Fixed: enchanting failed on 1.13+ with an export ("no 1.12 number"); item data keys were needlessly quoted in live commands.
- Added: built-in vanilla effects and potions, and enchantments before 1.21, when the game jar is readable and no export is uploaded.
- Corrected wrong expectations/sample data in several new tests.
- Checks: go vet and go test ./... pass (Linux amd64); frontend 95 tests and build pass.
- NOT done: client export mod; original Minecraft GUI textures and creative/enchanting/brewing look. Not tried on a real server or browser.

# Update 104 (2026-12-27): installed on the server and running (u104, service active)
- Go vet and all Go tests passed on the Ubuntu ARM64 server (`go test ./...`: api, audit, auth, bridge, config, curseforge, mc, migration/crafty, modrinth, profiles, restic, store, svc all ok); `make VERSION=u104 backend` built the binary there and `scripts/install-u104.sh` installed it. Backup at `/root/mcpanel-before-u104`.
- Enchant and item list are safer:
  - Before enchanting, the panel asks the server for the slot and refuses if it is empty, changed, or holds an item with extra data (name, wear, enchantments, custom or mod data), so items can no longer be overwritten or duplicated. The chosen slot is cleared when the inventory refreshes with different content or another player is picked.
  - Enchant asks for confirmation first. Enchantments and effects that the server version does not have are hidden in the panel and refused by the server.
  - Sweeping Edge uses the right id: `minecraft:sweeping` before 1.20.5 (also 1.12, id 22), `minecraft:sweeping_edge` from 1.20.5.
  - An item picked from the list is disarmed when dropped outside a slot or on player change. A plain click stays armed for click-then-click and shows a Cancel button; list buttons work from the keyboard.
- Audit log keeps the full `ban`, `ban-ip`, `pardon`, `pardon-ip`, `op`, `deop`, `kick` and `whitelist` commands again; other free-form owner commands stay redacted.
- Removed the leftover `backend/internal/api/files_test.go` (`TestSecretLinesHidden`) that still referenced the deleted `secretLine` and broke test compilation.
- Checks run on the Windows workspace (Go 1.27.5, Node 22/26): `gofmt -l .` clean; `GOOS=linux CGO_ENABLED=0 go vet ./...` passed; `go test -c` compiled `./internal/mc` and `./internal/api`. Frontend: `npm ci`, `npm run lint`, `npm test` (18 files, 86 tests passed), `npm run build` (embedded web files refreshed).
- Not run: anything on a real Minecraft server. The 1.12 slot check reads a fresh save; it still needs a real-server click test.
- Install: `scripts/install-u104.sh` (needs 95 to 103; build `./mcpanel` first with `VERSION=u104`); undo: `scripts/rollback-u104.sh`.

# Update 103 (2026-12-27): built and tested off-server, NOT installed
- Review fixes: long backups no longer report "failed"; uploads/deletes stay on the server they started on; owner can edit server.properties and other files with passwords (they now show on screen).
- Phase 3 (part): popups close with Escape, more confirmations, clearer errors and role text, cloud sign-in shows the reason, free-form owner commands are not logged in full.
- Phase 4 (part): two doc corrections, CI on newer Go. Install: `scripts/install-u103.sh`; undo: `scripts/rollback-u103.sh`.

# Update 102 (2026-12-27): built and tested off-server, NOT installed
- Owner only, in the inventory view: item list to drag into a slot, enchant panel (online; remakes the item), effects panel (online). Includes 101. Install: `scripts/install-u102.sh`; undo: `scripts/rollback-u102.sh`.
- Still open: 3D item pictures, Paper Overworld/End terrain (need screenshots).

# Update 101 (2026-12-27): built and tested off-server, NOT installed
- Biome map: uses the colours mods and datapack zips give their biomes, where they include them; other mod biomes (also numbered ones before 1.18) get their own colour. Includes 100. Install: `scripts/install-u101.sh`; undo: `scripts/rollback-u101.sh`.

# Update 100 (2026-12-27): built and tested off-server, NOT installed
- Biome map: mod biomes (such as BetterEnd) each get their own colour again. Includes 99. Install: `scripts/install-u100.sh`; undo: `scripts/rollback-u100.sh`.

# Update 99 (2026-12-27): built and tested off-server, NOT installed
Update 98 plus 1.12 stack splitting. Install: `scripts/install-u99.sh`; undo: `scripts/rollback-u99.sh`.

# Update 98 (2026-12-27): built and tested off-server, NOT installed
Update 97 plus 1.12 plain-item moves. Install: `scripts/install-u98.sh` (needs 95, 96 or 97); undo: `scripts/rollback-u98.sh`.

# Update 97 (2026-12-27): built and tested off-server, NOT installed
- 1.12 online moves of plain items to an empty slot (server saves, panel reads the file, copy is checked). Splitting still needs the player disconnected.
- Mods marked by Modrinth as not running on servers are no longer offered or installed.
- Online move and split on 1.13-1.16 now keep names, enchantments and damage (copy is read back before the original is emptied). Still refused: mod data outside the tag, very large items.
- The bridge heartbeat accepts higher health, XP, height and more players than the slot limit.
- Includes 96. Web files unchanged.
- Not done: add-on builds for other versions, map colours/textures, other-version inventory problems (need examples).
- Not tried: a real server.
Install: `scripts/install-u97.sh` (needs 95 or 96); undo: `scripts/rollback-u97.sh`.

# Update 96 (2026-12-27): built and tested off-server, NOT installed
- Armor slots accept only fitting items (checked by the server). Owner toggle "Anything goes" on the Inventory page allows any item; off by default, all servers. Off-hand is not limited. Items already in armor slots stay and can be taken out.
Install: `scripts/install-u96.sh` (needs 95); undo: `scripts/rollback-u96.sh`.

# Update 95 (2026-12-27): built and tested off-server, NOT installed
- Includes the 94 additions below.
- Phase 2 items 10-13, 15, 16: Folia separate from Paper; snapshot/pre-release versions; unknown server types run with basic features; memory limit follows the machine; more Java installs found; no older build offered as an update; Quilt uses Fabric files on CurseForge; mod names with spaces/brackets/@; nested modded dimensions.
- Kept on purpose: ports 25565/25575 blocked; Paper stable builds only.
- Not done: item 14, item 15 server-side check, extra Phase 2 points.
Install: `scripts/install-u95.sh` (needs 94); undo: `scripts/rollback-u95.sh`. Practice run with a stand-in systemctl; not tried on a real server.

# Update 94, additions (2026-12-27): built and tested off-server, NOT installed
- Fixed a broken line in `scripts/install-u94.sh` that stopped the install.
- Phase 2 items 7-9: worn armour and off hand for online players on 1.21.5+; Forge/NeoForge mod details no longer replaced by dependency details; old numbered enchantments and item IDs no longer vanish.
- Not tried: real server, real old worlds. Web files unchanged.

# Update 94 (2026-12-26): Phase 1, built and tested off-server, NOT installed
- Inventory edits, file saves and file deletes now lock the server (no overlap with start, backup, restore).
- Double-click on an empty inventory slot no longer crashes.
- Confirmation popups close when you switch servers.
- Rebuild server asks first.
- Expired login during upload, replace or chunk export returns to Login.
- Replaced uploads keep the file group.
- Offline inventory "permission denied": player files are also repaired when a server stops, and once at install. Cause inferred from the code, not confirmed on the server.
Install: `scripts/install-u94.sh`; undo: `scripts/rollback-u94.sh` (both syntax-checked only). Units are in `deploy/u93/`.
Checks (Linux amd64, Go 1.22.2): gofmt, go vet, go test, frontend lint, 82 tests, build. Not tried: real server, ARM64, browser.

# Update 93 (2026-12-26): built and tested off-server, NOT installed

## Done
- Fixed four missing `)` in `backend/internal/mc/globalpalette.go` (the build failed without them).
- The player-file permission helper now runs as the game user (`minecraft` for main, `mcservers` for added servers), not root. It only changes files that user owns.
- Rebuilt the web files; ran gofmt; added `scripts/install-u93.sh` and `scripts/rollback-u93.sh`.
- Already in the source before this pass, and passing its tests: 1.13-1.15 global-palette maps, in-place offline player saves, streamed downloads, Fabric jar content check, page URLs/sidebar/expired session, per-server locks, secret-storage design (document only).
- Includes Update 92 (graceful shutdown, 1.13-1.16 online item moves).

## Skipped
- `HANDOFF-CODING.md` was not in the archive, so any task listed only there was not done.
- The server units' own `ExecStartPre`/`ExecStopPost` repair lines still run as root (they cover panel-written files).
- Kept as refusals: 1.12 online move/split/collect; items with extra data before 1.17.
- Secret storage is designed, not implemented.

## Untested
- Anything on the real server or ARM64; install and rollback scripts (syntax check only); the new systemd units under a running systemd.
- The new pages and URLs in a real browser; global-palette maps on a real world.

Checks (Linux amd64, Go 1.22.2, Node 22): go vet, go test ./..., race tests (mc, svc, store, selected api), 82 frontend tests, lint, build. Helper run as an unprivileged user; it refuses root.

# Update 92 (2026-12-26)
Graceful shutdown: `systemctl stop/restart mcpanel` now stops the schedulers and samplers, ends open live status and live log streams, lets requests in progress finish (60 s at most), closes the internal bridge listener, then waits for a running cloud upload (up to 12 h) or cloud restore (up to 6 h) to finish before exiting. New upload/restore jobs are refused once shutdown has started. The daily upload runs on the shutdown context instead of inside the HTTP handler's startup. `deploy/mcpanel.service.example`, `docs/SYSTEMD.md` and `docs/RESTIC.md` document the required `TimeoutStopSec=13h` (systemd's default 90 s would kill the panel mid-transfer).
Older versions: online move, split and collect now work on 1.13-1.16 as well as 1.17+, using `replaceitem entity <player> <slot> <id> <count>` (cleared with `minecraft:air 1`). Before 1.17 only plain items can be handled this way; a stack with extra data (custom name, enchantment or damage in `tag`) is refused untouched with a message to disconnect the player, instead of losing the data. 1.12 still needs the player disconnected for move/split/collect because its live inventory cannot be read. `docs/VERSIONS.md` updated.
Tests: `TestInstallFabricServer` no longer depends on host ports 25567/25568 (the port probe is replaceable and the busy-port refusal is tested); new tests cover open-stream shutdown, idempotent shutdown start, cloud job locking/tracking across shutdown, a real slow fake-rclone upload awaited by `WaitCloudJobs`, and 1.13-1.16 `replaceitem` move/split/collect plus 1.12 refusal.
Checks (Linux arm64, Go 1.22.2, Node 24.24.0): gofmt, go vet ./..., go test ./... passed (including shutdown tests repeated 10x); race tests passed for internal/mc and the changed internal/api tests; frontend npm test (17 files, 73 tests), lint and build passed and dist is unchanged. Not tried: stopping/restarting the service during a real cloud upload or restore (fake slow rclone only), the old `replaceitem` forms on a real 1.13-1.16 server, or the service with the `TimeoutStopSec` drop-in installed.

# Update 91 (2026-12-26)
Fixed: creating or reinstalling a server deadlocked the panel (RCON setup re-took the server-list lock); uploads no longer hold the global lock while transferring; closing the tab no longer cancels a backup or restore; graceful shutdown on SIGTERM; RCON is no longer set up on `kill`; role test paths.
Checks (amd64): `go vet`, `go test ./...`, race tests for the changed areas, 73 frontend tests, lint, build. Not done: full race run of internal/api (times out), ARM64 build, anything on a real server.
Still open: offline-player inventory (needs a reproduction), online move/split/collect and 1.12 live inventory, 1.13-1.15 global palette, modded dimensions, remaining item pictures/textures, Fabric server jar checksum (not verified), secrets stored beside their key, per-server locks, streaming jar downloads, UI routing/sidebar/expired session, staff 2FA.

# Update 86 (2026-12-26)
Cloud and local restore safety backups: restic can write an incomplete snapshot and exit with status 3 when it cannot read some files (for example world files the game made owner-only). The panel now removes that partial snapshot at once and reports whether removal worked, so it is never listed, restored or picked as the newest. A safety-backup failure caused by unreadable files now says `permission denied` and that nothing was changed. The `main` drop-in and the `mcserver@.service` template/doc now repair group read access after stop. Settings: opening and saving `server.properties` on versions without `simulation-distance` (older than 1.18) no longer fails. Datapack browse/install is refused on 1.12 and older. `docs/VERSIONS.md` now audits every feature for 1.12 to 26.x.
Server-side repair already done 2026-12-25 (verified): playerdata files made group-readable; `main` drop-in replaced; partial snapshots for `main` removed; real backup `83e9540d` made; all four cloud copies synced; installed `/etc/systemd/system/mcserver@.service` patched (backup `.bak-before-u86`).
Checks: gofmt, go vet, go test ./... on Linux arm64; frontend unchanged this round (npm not run). Not tried on the real server: clicking Restore from a cloud copy again after the fix; a real 1.12.2 or 26.x server.

# Update 85 (2026-12-25)
One slot of an online player can be set on 1.12-1.16 (`replaceitem`). Moving and splitting still need 1.17 or a disconnected player. New `docs/VERSIONS.md` records the 1.12-to-latest rule and feature status.
Checks: gofmt, go vet, go test (amd64). The old commands were not tried on a real server.
Installed on the server 2026-12-25 23:19 UTC (owner confirmed 2026-12-26; `mcpanel.service` active and running, 0 restarts).

# Update 84 (2026-12-25)
1.12 and newer: item and block pictures are read from the pre-1.13 `textures/items` and `textures/blocks` folders; editing an online player before 1.17 now says to disconnect first (the command it needs does not exist there).
Checks: gofmt, go vet, go test (amd64). Not tried on a real 1.12.2 server or ARM64. Items whose picture file has a different name, or colour variants, may still have no or the wrong picture.

# Update 83 (2026-12-25)
Minecraft 26.x: inventory, map and chunk export read the new folders (`players/data`, `dimensions/minecraft/...`). Paper's separate `world_nether` / `world_the_end` folders also draw. Inventory now works from 1.8 up (was 1.13), and 1.21.5+ saves can be edited (armour and off hand stay in `equipment`).
Checks: gofmt, go vet, go test (amd64). Frontend unchanged. Not tried on the real server, ARM64, or real 1.8, 1.21.5 or 26.x saves. Not done: 1.7 and older inventory, modded dimensions, 1.13-1.15 global-palette sections.

# Update 82 (2026-12-25)
Map Biomes view: each unknown (modded) biome now gets its own colour, worked out from its name, instead of one shared neutral colour. These are not the mod's real colours. Only biome pictures are drawn again.
Checks: gofmt, go vet, go test (amd64). Not tried on the real server, ARM64 or a real modded world.

# Update 81 (2026-12-25)
Files: every file has a **Replace** button (old version kept as `.bak`, server stopped). Upload limit 200 MB -> 4 GB, editor limit 5 MB -> 20 MB, CurseForge zip downloads (maps, modpacks) 128 MB -> 2 GB; jars stay at 128 MB.
Checks: `go vet`, `go test ./...` (amd64), frontend test, lint and build passed. Not tried: the Replace button in a browser, a real large upload or map, or on ARM64.

# Update 80 (2026-12-25)
Map: worlds before 1.13 draw too (numeric `Blocks`/`Data`/`Add` sections and the very old `Level.Blocks` layout; common blocks get their usual colours, unknown modded ids a neutral colour). A new **Biomes** button colours the map by biome instead of blocks (1.18+ section biome palettes, 1.15-1.17 integer arrays, 1.13-1.14 and pre-1.13 byte arrays); height is ignored in biome view. The tile cache moved to `v3`, so existing maps are drawn once more after the update. Sections that still use the 1.13-1.15 global palette (no `Palette` list) are still skipped.
Inventory: viewing now works for every 1.13+ save (was 1.20.1-1.21.4). 1.21.5+ saves read armour and the off hand from the `equipment` compound and are shown view-only; offline editing of those saves is refused with a clear message and the page says why. 1.13-1.20.4 saves can still be edited. 3D pictures for modded blocks were already present (Updates 22/55/76), so no change was needed.
Checks: frontend `npm test` (17 files, 73 tests), `npm run lint` and `npm run build` passed; on the server `gofmt`, `go vet ./...` and `go test ./...` passed, including a synthetic 1.12 region map, biome fixtures for 1.18+, 1.15-1.17 and pre-1.13 layouts, and 1.13 / 1.21.5 inventory tests. Not tried: a real pre-1.13 world on the map, the Biomes view clicked in a real browser, or real 1.13-1.20.4 and 1.21.5 player saves. No live server files were changed. Still not tried from earlier: staff login and limits, Mods tabs, My account password/2FA, the real CurseForge API, real MEGA/Dropbox/B2 accounts, and cloud restore clicked in a real browser.

# Update 79 (2026-12-25)
Online backup: the Backups page now has **Restore from a cloud copy** for each connected service (Google Drive, MEGA, Dropbox, Backblaze B2). Stop the server and confirm: the panel downloads the cloud copy into a temporary folder, checks it has snapshots for this server, saves a safety snapshot locally, then restores the newest snapshot from the copy. Progress and the last result are shown on the page.
Cloud services: connecting now checks the `mcpanel-backup` folder (create + list) before saving, so missing permissions are refused at once; MEGA and B2 use `hard_delete = true` so pruned repository files do not stay in the trash or as old versions; B2 gets its bucket created explicitly; MEGA and B2 forms say what to enter; the Dropbox hint lists the permissions rclone needs; a build without a backend gives a clear error. On the server, Ubuntu's rclone 1.60 (no MEGA backend) was replaced by official rclone 1.76.1 in `/usr/local/bin/rclone`.
Checks: frontend npm test (72), lint and build passed; on the server `go vet ./internal/api ./internal/svc ./internal/mc` and `go test ./...` passed, including an end-to-end cloud upload + restore-from-cloud test with real restic and rclone; the Google Drive copy was downloaded and read with restic (93 files, 19 snapshots). Not tried: real MEGA/Dropbox/Backblaze B2 accounts (none connected yet), the restore button clicked in a real browser, or a restore on the live main server.

# Update 78 (2026-12-25)
Map: worlds from 1.13 to 1.15 now draw too (older Palette/BlockStates packing that spans longs); sections using the global palette and worlds before 1.13 are still skipped. docs/RESTIC.md now has the step-by-step restore from a cloud copy. Owner confirmed the Google Drive restore on 2026-12-25: RESTORE OK, 184 files, world/level.dat present. Frontend tests (69), lint and build passed; on the server `go vet` and `go test ./...` passed (Linux arm64). The CurseForge install test now sends `type: mod`, which was missing after the API started requiring it. Not tried: a real 1.13-1.15 world map.

# Update 77 (2026-12-25)
"Connect with Google/Dropbox" sign-in buttons (needs the https address and your own app keys). Not tried against Google or Dropbox.

# Update 76 (2026-12-25)
Online backup (Google Drive, MEGA, Dropbox, Backblaze B2 through rclone, daily and on demand). CurseForge modpack install. Progress bar for modpack installs and uploads. Map for 1.16-1.17 worlds. Modded block pictures also use block models. HTTPS script, git history guide, catalogue tests. Cloud services, the HTTPS script and the real APIs were not tried. Not done: maps before 1.16.

# Update 75 (2026-12-25)
My account page (staff/viewer: password and two-step login; owner can reset it). Modrinth modpack install (server files only, keeps existing files, safety backup). CurseForge map install as a new world. LZ4-compressed chunks show on the map. New tests for pack paths, map unpacking and LZ4. Not tried against real services, a real server or a browser. Not done: older-version inventory/map, 3D modded blocks, CurseForge modpacks.

# Update 74 (2026-12-25)
One "Add content" panel with Modrinth and CurseForge buttons. CurseForge has Mods, Plugins, Datapacks, Modpacks and Maps (last two browse only). CurseForge section ids not checked against the real API.

# Update 73 (2026-12-25)
CurseForge: sort, category filter, Show more, version picker, required/suggested/incompatible mods. Both catalogues say which loader and version are used. CurseForge not tried against the real API.

# Update 72 (2026-12-25)
Mods page: tabs for Mods, Plugins, Datapacks and Modpacks (browse only), sort and category filters, Show more, version picker, required/suggested/incompatible projects, missing dependencies listed by Check for updates. Datapacks install into the active world and can be removed. Paper also accepts Spigot and Bukkit plugins. Go vet/tests, frontend tests, lint and build passed on Linux amd64; the new features have no new tests. Not tried against the live Modrinth API, a real server or a browser. No Maps tab (Modrinth has no maps).

# Update 71 (2026-12-24)
Accounts page (owner): add, change and remove staff and viewer accounts. Staff may start/stop/restart, back up, send safe commands and see players; no Kill, files, mods, settings or restore. Staff and viewers use password only. Database gains a users.staff column (older binary still opens it and treats staff as viewer). Mods page: CurseForge search and install with the owner API key (stored in dataDir/curseforge.key), SHA-1 checked, required mods included, safety backup first. Go vet/tests, frontend tests, lint, build and an upgrade from an Update 70 database passed on Linux amd64. CurseForge tested only against a fake server. Not tried on the real server or in a real browser.

# Update 70 (2026-12-24)
Files: editor with line numbers, colouring for config types, Find, Ctrl+S, JSON mistake check and a warning before leaving unsaved changes. Backups page: full guide for the automatic PC copy (script downloads, Windows steps, Mac/Linux manual copy, restore note). Frontend tests, lint, build and Go tests passed; editor layout checked in headless Chromium with a static page. The guide steps were not run from the downloaded scripts; Mac/Linux copy not tried.

# Update 69 (2026-12-24)
Delete, upload, save and manual backup/restore now also work when the server is shown as Crashed (the error now names the state). Backups page: Download button (ZIP of a snapshot, owner), exact maximum of backups (1-200, keep-last), collapsed steps and commands. PC backup accepts -Keep N (default 2). Go vet/tests including a real restic 0.16.4 download, frontend tests, lint and build passed on Linux amd64. Not tried on the real server or in a real browser.

# Update 68 (2026-12-24)
Files page: delete selected files and folders (owner, server stopped, asks first, permanent). Checkboxes line up with their rows. Backups page: today's performance log download, and PC backup commands with explanations for the owner. PC backup task runs without a window. Restore notes in docs/RESTORE-FROM-PC.md. Go vet/tests (Linux amd64), frontend tests, lint and build passed. Not tried on the real server or in a real browser.

# Update 67 (2026-12-24)
Automatic backup to the owner's PC over SSH (scripts/pc-backup). Restore not tested yet.

# Update 66 (2026-12-24)
Kill was refused: the polkit rules did not allow the kill and reset-failed verbs. Setup script and example rule fixed; existing servers need the installed rule files edited. No program change.

# Update 65 (2026-12-24)
Map: grid lines now sit on chunk borders. With a mouse, the map moves with the middle button (touch drag unchanged). Frontend only. Not tried on the real server or in a real browser.

# Update 64 (2026-12-24)
One RCON connection is now kept open per server instead of a new one for every reading (less log noise). Server downloads are limited to the official addresses, including redirects; Quilt, Forge and NeoForge installers are checked against their published SHA-1. Fabric publishes no checksum for its server jar. Docs now describe RCON and the owner console as they really work. Go vet/tests passed on Linux amd64. Not tried on the real server or against the real download sites.

# Update 63 (2026-12-24)
Live performance chart: range buttons Today, 12h, 6h, 1h, 30m, 10m, 1m and Seconds; zoom +/- still narrows the view; hover/tap any point, click or drag to pin, Clear button, and keyboard arrow/Home/End/Escape access; themed pixel-font chart, presets and readout. New backend sampler records machine memory/load and per-server TPS every 3 seconds (`RunPerf`), keeps 24 hours in memory, and appends each reading to an owner-only daily file `<dataDir>/perf/YYYY-MM-DD.jsonl` (kept 31 days, loaded back on restart). Served by `GET /api/instances/{id}/live/history?range=...` (read role; 30m and longer are averaged into buckets). Map grid lines and frame now share the map box edges, and the viewBox is fitted to the rendered map box so the map fills border to border. Panel-wide pixel checkboxes/radios, consistent row/button spacing, themed History sparklines, and Quick actions polish (Save World shows saving state and why it is disabled). Frontend tests (66), lint and build passed. Go vet, gofmt and test-binary compile passed with the sandbox stub; Go tests were not run on the Windows sandbox. Not tried on the real server; visual map fit, real browser pointer/touch/keyboard use, and an actual midnight rollover were not run.

# Update 62 (2026-12-24)
Crash analyzer in Maintenance (and on Overview when the server crashed): reads the newest crash report and the end of the log for wrong Java, low memory, missing/incompatible/duplicate mods, mixin crashes, port in use, EULA, bad jar, world data and permission problems. Start clears systemd's failed state and 3-crash start limit first. Kill button (owner only, asks first, does not save). Mods: required Modrinth dependencies are installed automatically with the mod (verified, one safety backup; already enabled dependency jars are skipped). Adding a server checks again that its port is not used by another server or program. Ctrl+K now also finds servers. Added docs/AI-AGENT-DESIGN.md (design only, awaiting approval). Frontend tests (61), lint and build passed. Go vet and test-binary compile passed with the sandbox stub; Go tests were not run on the Windows sandbox. Not tried on a real server.

# Update 61 (2026-12-24)
Overview now shows the same live performance chart as Maintenance (TPS, memory and CPU load, zoom, time pick) in place of the old TPS telemetry chart. Not tried on a real server.

# Update 60 (2026-12-24)
Live performance: one chart with TPS, memory and CPU load in different colors, axes and grid, zoom in/out buttons, live values, and exact values by hovering or clicking a time. Map: Select chunks is a toggle button; Export chunks (.zip) saves the selected chunks as region files. Frontend tests, lint and build passed; Go tests were not run in the Windows sandbox. Not tried on a real server.

# Update 59 (2026-12-24)
Live performance charts on Maintenance; TPS works on every version with RCON. Mod update check and update. Text files up to 5 MB. Map axis numbers. Not tried on a real server.

# Update 58 (2026-12-24)
Upload many files or folders (also drag and drop). Performance check on any version or loader. Mod on/off switches. Text files up to 1 MB. Map grid and chunk selection with picture export. Not tried on a real server.

# Update 57 (2026-12-24)
Performance check works before 1.20.3 (TPS only). Files page: select several items, download folders as .zip. Not tried on a real server.

# Update 56 (2026-12-24)

Double click now collects stacks while the player is online. Items with names, enchantments or damage are left alone.
Backend only.

# Update 55 (2026-12-24)
Fixed splitting a stack for online players. Mod blocks without a drawn picture now show as cubes. Tested off-server only.

# Update 54 (2026-12-24)
Split a stack in an online player's inventory (1.20.5 and newer). Player heads on the map. Not tried on a real server.

# Update 53 (2026-12-24)
Inventory Inspector: find which players have an item. Not tried on the real server.

# Update 52 (2026-12-24)
Inventory icons and map colors come from the game's, mods' and resource packs' textures. Tested with a made-up mod only.

# Update 51 (2026-12-24)
RCON is set up for added servers (restart them once). Better map colors for dyed blocks and more. Not tried on the real server.

# Update 50 (2026-12-24)
Delete a server with its files, clean up leftover folders, delete unused worlds, change a server's type, version and Java. Not tried on the real server.

# Update 49 (2026-12-24)
Interface rebuilt on the owner's design. Fixed meters and inventory icons blocked by the security policy. Checked in dev mode only.

# Update 48 (2026-12-23)
New layout from the owner's design: grouped sidebar, top bar with power buttons, three themes, phone drawer. Fixed squashed page headers. Checked in dev mode only.

# Update 47 (2026-12-23)
Files: upload a whole folder. Existing files are left as they are. Not tried in a real browser or on the server.

# Update 46 (2026-12-23)
A removed server's id can be used again (old files are kept). For testing, several servers may use one port; run one at a time.

# Update 45 (2026-12-23)
One-click setup for Vanilla, Fabric, Paper, Quilt, Forge and NeoForge, with the matching Java. Player faces on the Players page. Run scripts/setup-new-servers.sh again.
Tested off-server only; real downloads and first starts were not tried.

# Update 44 (2026-12-23)
One-click Fabric server: pick version, port and memory, accept the EULA, then press Start. Run scripts/setup-new-servers.sh once. Clearer message for empty-folder servers.
Tested off-server with fake downloads. Not tried on a real server.

# Update 43 (2026-12-23)
Adding servers: scripts/enable-add-servers.sh turns on "Add server" (new empty folders in /srv/minecraft-servers); --off undoes it. Added docs/AI-AGENT-BRIEF.md (a request, nothing built).
Tested with a stand-in for systemctl. Not tried on a real server.

# Update 42 (2026-12-23)
MCP SSH key: scripts/setup-mcp-key.sh lets one key run the MCP tools and nothing else (--remove undoes it). Fixed a tool list that some MCP clients could reject.
Tested with a real SSH server off the panel host. Not tried on the real server or with Claude Desktop.

# Update 41 (2026-12-23)
Discord alerts (Overview page, owner only): server stopped or back, TPS under 15 for 3 minutes (needs RCON), disk 90% full.

# Update 40 (2026-12-23)
Fixes from the review of Updates 36-39: map picture cache limited to 512 MB per server; History shows no old TPS as current; bounded region listing; export says when areas are missing; a revisited Y level is kept. Not tried on a real server.

# Update 39 (2026-12-23)
UI pass. Dashboard: cards for players and TPS next to memory. Phone: the menu folds behind a Menu button, the map zooms with two fingers. Search in the console, logs and the current folder in Files. Loading and success messages for chat, files, settings and map marks. Same spacing for buttons and search boxes. No backend change.
Tested with automated tests and headless Chromium with sample data. Not tried on a real server, a real phone or with touch.

# Update 38 (2026-12-23)
Map: choose a height (Y) for the Overworld, Nether or End and see the highest block at or below it; lower blocks are darker. "Surface" returns to the normal view. Marks have an optional Y. Pictures for the last 8 levels of each dimension are kept.
Tested with automated tests. Not tried in a browser, on a real server or on a real world.

# Update 37 (2026-12-23)
Map: click a spot to see its coordinates, copy them, or add a mark of a chosen type there (the "Add mark" button is gone). Marks keep the same size at every zoom and have a white badge, outline and shadow, also in the downloaded picture, which now shows their names with an outline. Live player dots also keep one size.
No backend change. Tested with automated tests and in headless Chromium with sample data. Not tried on a real server or a real phone.

# Update 36 (2026-12-23)
Map: zoom and drag, coordinates (block, chunk, region, Nether portal side), your own marks with type, name and comment, Nether and End, download as PNG (longest side at most 4096 pixels). Marks are saved in <dataDir>/marks.json.
Worlds: a new world shows in the list right away. History: TPS graph (needs RCON).
Not tried on a real server.

# Update 35 (2026-12-23)
Security and bug fixes from the review of Update 34. No new features. Includes Updates 33 and 34.
Changes you may notice:
- An owner account without an authenticator code can no longer sign in (run set-owner to add one).
- Viewers can list folders but no longer open files.
- Claude (MCP) sees counts of log events and players, never log text or names.
- Changing the days or time of a risky scheduled command asks for confirmation again.
- A scheduled restart or backup is skipped if players may be online and cannot be warned.
- Jobs for one server run one at a time; unfinished ones are dealt with after a panel restart.
Also: limits for damaged world files and very large worlds, files opened without following swapped links, safer file saving, login locks that a stranger cannot use against the owner.
Not done: asking for a code again when saving a risky job, login alerts, removal of the server address from older git commits.
Tested with automated tests. Not tried on a real server or on ARM64 hardware.

# Update 34 (2026-12-22)
Includes Update 33 (map). Schedules: up to 20 jobs per server, each with a time, weekdays, an on/off switch and an action: restart, backup or command. Commands outside the safe list need confirmation when saved. The old daily job carries over (saved in jobs.json; schedules.json is left as it was).
Tested with automated tests and in headless Chromium. Not tried on a real server.

# Update 33 (2026-12-22)
Map, stage 1: a top-down picture of the explored Overworld, read from the world's own region files. One pixel per block, with simple slope shading. Pictures are cached in <dataDir>/map and redrawn when a region file changes. Unfinished chunks stay blank.
Colors are a small built-in table; unknown (mostly mod) blocks are grey-purple. Real textures come in stage 2, biomes in stage 3, pan/zoom/Nether/End in stage 4.
Tried in headless Chromium with sample region files from other projects. Not tried on a real server, on ARM64 or with mods.

# Update 32 (2026-12-22)
Worlds page: make a new world (the game creates it on the next start).

# Update 31 (2026-12-22)
Includes Update 30. Starting a drag on a slot with another item no longer costs one share (8 held can fill 8 slots).

# Update 30 (2026-12-22)
A picked stack no longer shows in its slot. Dragging skips slots that hold other items.

# Update 29 (2026-12-22)
Includes Update 28. A picked item stays visible (dimmed) in its slot until put down. Dragging shows see-through items and counts where they will land.

# Update 28 (2026-12-22)
The held item now follows the mouse.

# Update 27 (2026-12-22)
Includes Update 26. Bundles hold what they do in game: 64 normal items, 16 of a 16-stack item, or one unstackable.

# Update 26 (2026-12-22)
Dragging over the slot you picked from now gives it a share too.

# Update 25 (2026-12-22)
Game mouse controls: left drag shares evenly, double click collects, Shift+click (and hold, or double) moves, 1-9 and F swap the pointed slot, swapping leaves the other item on the mouse.
Merging now respects stack limits (64, 16, 1).
Not included: Q or click outside to drop (the panel cannot drop on the ground), creative middle click.
Automated tests pass; the new controls are not tried in a real browser or on a server.

# Update 24 (2026-12-22)
Includes Update 23. Right click: no browser menu while a stack is on the mouse, anywhere on the page. Fixed a wrong stack count after splitting several times.
Chests, trapped chests and ender chests are drawn as 3D chests (redrawn after the panel restarts).
Mouse checked in headless Chromium, chest checked with a 1.21.1 texture. Not tested on a real server.

# Update 23 (2026-12-22)
Mouse works like the game: left click picks up and places, right click takes half or places one, right drag puts one in each slot. No browser menu on slots. Splitting needs the player offline.
A failed text file save now restores the original.

# Update 22 (2026-12-22)
Blocks are drawn as 3D cubes from the game and mod model files; mod blocks and items too. Hearts, food and empty armor slots use the game pictures.
Pictures go to the data folder (rendered). Chests, beds, banners and heads stay simple. Not tried with real game or mod jars.

# Update 21 (2026-12-22)
Drag and drop between slots, armor, off hand, ender chest, boxes and bundles (swaps need the player offline).
Redesigned inventory: pixel hearts and food, armor silhouettes, larger slots, boxes and bundles open as grids.
Offline edits need write access to playerdata. Not tested on a real server.

# Update 20 (2026-12-22)
Edit inventory and ender chest while the player is offline; the save file is backed up first (data folder, playerdata-backups).
Shulker boxes and bundles open and close at any depth, and can be edited while offline. Player inventory can be closed.
Needs write access to the playerdata files. Not tested on a real server.

# Update 13 (2026-12-22)
Open inventory re-reads the saved player file every 5 seconds (as fresh as the server's last save). Minecraft theme polish (first pass).
Live player positions on Map through vanilla RCON, no mod needed.
Not tested on a real server.

# mcpanel 0.x-pre test release, update 7 (2026-12-21). Test servers only.
Inventory: read-only view now also works on Minecraft 1.20.2 to 1.21.4.
Added: 24-hour memory and disk history with warnings and server support notes on Overview; live player dots on Map (Fabric bridge, Overworld).
Players: refreshes by itself every 5 seconds, player cards with Online/Offline, Operator and Whitelisted tags, and a search box.
Console: the command box is now part of the live log card.
Fix: the "Run this command?" box was hidden behind the logs. The command box now sits under the live log.
Fix: status updates no longer reset Files, the live console or other pages.
New: full log viewer with older logs and search (Console page), layout and animation pass, aligned file list, save refused if the file changed since it was opened.
Not built: Players/Approvals redesign, live player data, terrain map, all versions/server types, performance history, alerts, scheduled commands.
Still open: file saves are not atomic; no security review.
Untested on a real server: this update.
