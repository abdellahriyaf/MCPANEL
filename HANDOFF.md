# mcpanel handoff (the only current one)

Last updated: 2027-01-02.

## How we work
- Owner (a beginner) sees, tests, reviews, approves. Agent searches, reads, plans, codes, checks, explains.
- Plain everyday language. No jargon, no large code dumps.
- Few updates: group related steps. Do not waste time or tokens.
- Before editing: short plan (what the owner sees broken, the fix, risks, how to test). Wait for go-ahead.
- After editing: what changed, checks run and results, click-by-click test, what was not tried.
- Choices: give 2-3 simple options and recommend one.
- Give upload and install commands together, saying which window to use and what to expect.
- Each delivery: TAR archive (no node_modules or .git), updated `HANDOFF.md`, `RELEASE-NOTES.md` and your `coordination/agent-x.md`.
- GitHub: https://github.com/abdellahriyaf/MCPANEL. Work starts from `dev`. Agents never change `main` and never push; the owner handles GitHub.
- Four agents work one at a time, in order: A, B, C, D. Agent D works under Agent S.
- Old documents go in `outdated/`. Never keep two current handoffs or task lists.

## Never break
- Never touch Crafty or port 25565 (a live server uses it on the same machine).
- Do not weaken security: passwords, 2FA, sessions, CSRF, safe file paths, read limits, audit log, loopback-only bridge, owner-approved MCP actions. No `style="..."` in Svelte.
- No third-party Go modules and no npm runtime packages without owner approval.
- No terminal, root file editor, public MCP or in-panel AI without approval (see `CONTRIBUTING.md`).
- Never put passwords, keys or the server address in the project or chat.
- Do not push, change `main` or open pull requests.
- Back up before installing.

## Current state
- **Installed and working: u129 (includes u127 and u128).** Owner reports all good (2027-01-02). Individual test items were not reported one by one. "NOT installed" in older entries below describes the state when they were written.
- u129 (Agent C, 2027-01-02): inventory mouse/keyboard fix after the owner found u128 controls broken (the earlier "no blocking bug" review was not tried in a browser). Installed later; see the line above. Details in `coordination/agent-c.md`.
- Phase 2 review (Agent C, 2027-01-02, dev 1740769): no blocking bug in either half. Ready to install as u128 (includes u127), NOT installed. Owner test and three small findings: `coordination/agent-c.md`. Next: Agent D.
- Phase 2 screens (Agent B, 2027-01-02, `turn-p2-b.tar`): refused moves re-read and stay visible; lighter inventory refresh. NOT installed; next is Agent C.
- Phase 1 backend (Agent A, 2026-12-31, `turn-p1-a.tar`): per-service cloud upload history plus fixes C, D, E, I, J are ready for Agents B and C; NOT installed. Linux `go vet`, `go build` and test compilation passed; native Go tests/race were not run on A's Windows host (no cgo/SQLite). Frontend checks passed unchanged. Agent C/D need to run native tests on Linux.
- Phase 1 screen (Agent B, 2027-01-01, `turn-p1-b.tar`): Cloud screen shows one line per connected service (name, On/Off, last success or Never, latest try Done/Failed/Skipped with time); `web/dist` rebuilt; NOT installed.
- Phase 1 review (Agent C, 2027-01-01, `turn-p1-c.tar` supersedes `turn-p1-b.tar`): no blocking bug in `Cloud.svelte` / `Cloud.test.js`; fixed the WorldMap cleanup-timer flake (`URL.revokeObjectURL?.(...)`); `web/dist` rebuilt again (`index-Cxfpa5FD.js`). Native Linux ARM64: `go vet ./...` and `go test ./...` passed; race tests for `auth`, `store` and `api` passed (api in three parts; one test-helper timing flake found and fixed in `cloud_status_test.go`, see `coordination/agent-c.md`). Still NOT installed; next is Agent D (install/rollback scripts, documents). No real browser/phone/cloud test.
- **Phase 1 complete (Agent D, 2027-01-01, `turn-p1-d.tar`, version u127): NOT installed.** Shared `scripts/install.sh` and `scripts/rollback.sh` (use these from now on, not per-update scripts), service example and `INSTALLATION.md` allow the folder above the server, Backups note corrected, `web/dist` rebuilt. Checks in `coordination/agent-d.md`. Owner still has to install it and do the Cloud screen click test. Next: Phase 2, Agent A.
- Installed and tested: Update 125 (trash screen). Owner reported all good (2026-12-31). Which of the four Update 123 bugs are fixed was not reported one by one.
- Agent C reviewed u125, `api/trash.go` and `expired()`: no blocking bug. Notes in `coordination/agent-c.md`. Two small fixes there are NOT approved yet.
- Installed and working: Update 126 (cloud service on/off switches). Owner reports they all work (2026-12-31). Agent S reviewed commit b0d6e4a: no blocking bug.
- Done in Phase 1, waiting for install (owner request, 2026-12-31): show each cloud service with its own latest update.
- Cloud backups work (owner). Target versions: Minecraft 1.12 through 26.x and later.
- Server: Ubuntu 24.04 ARM64. Test server: `/srv/minecraft/main` (Fabric 1.21.1, port 25566). Address and key: `HANDOFF.local.md` (keep it out of archives).

- Phase 2 back end (Agent A, 2027-01-02, `turn-p2-a.tar`): duplication fix for online move/split/collect, server lock across processes, chunk export needs a stopped server. NOT installed. Slow inventory, enchanted books and Paper map not changed. Next: Agent B. Details in `coordination/agent-a.md`.

## Current plan
`docs/AGENT-PLAN.md`: six phases, agents A, B, C, D in a loop (owner approved 2026-12-31). `coordination/TURN.md` says whose turn it is. The security findings in `docs/AUDIT-PLAN.md` are approved. While the loop runs, its go-ahead rule replaces "wait for go-ahead" above. Agent S reviews at the end.
While an online upload runs, manual backup and restore are refused.

## Owner-reported bugs (2026-12-30; changed in Update 123)
Update 123 changes all four (details in `RELEASE-NOTES.md`); waiting for the owner's real-server test. The Paper map cause is unconfirmed: if terrain is still missing, get the folder named on the Map page and the list of `region` folders.

Reported by the owner from real testing across versions and loaders. Exact versions, loaders, online/offline state, error texts and steps were not given yet: ask for them before fixing. Confirm with the owner which update is installed (u122 was delivered but not recorded as installed here).

1. **Inventory is slow on several versions.** Loading or refreshing a player's inventory feels slow in different versions. Likely area: live inventory over RCON (`api/ops.go` live player data) and repeated detection on status calls (A), screen polling (B).
2. **Enchanted books cannot really be given/placed.** Different types of enchanted books do not work (which enchantments, versions, loaders, online give vs offline edit not stated). Likely area: `api/magic.go`, `mc/variant.go`, `mc/enchant.go` (A).
3. **Moving an item leaves it behind and can duplicate it (high priority: item duplication).** On some versions a moved item is not removed from the previous slot and stays on the mouse cursor, and it can be duplicated. Likely area: move/split/collect commands and live inventory refresh in `api/ops.go` (A), inventory drag/drop on the Players screen (B). Ask: versions/loaders, online or offline move, drag or buttons, does the duplicate stay after reopening the inventory or restarting the server?
4. **Paper servers show no map terrain for Overworld and End in several versions.** The Map page shows only player markers, no terrain (Nether not stated). This confirms the earlier open item "Paper Overworld/End terrain (Update 106 fix not confirmed)". Likely area: Paper world layout / region lookup in `backend/internal/mc/worldmap*` and layout helpers (C); not changed in u122.

## Done since the older lists
- Older review Phase 1 (data safety and crashes): done and tested by the owner.
- Updates 95 and 97: review Phase 2 items 7-13, 15, 16, server-side mod check, heartbeat part of 14, 1.13-1.16 online moves with item data.
- Staff two-step login and per-address login limits exist (checked in code, Update 106).
- Enchanting, effects and potion panels, creative-style item list, potion/arrow/book giving to online players (Updates 107-116).
- Phase 2 backend (Update 122): version detection order (world save, folders, server reply, files), one central version check, 1.12 enchanted books, `fabric-1.20.1` profile removed.
- Modded enchantment/effect support and original-textures plan dropped by the owner (Update 105).

## Still open
Safety:
- Phase 1 fixes: owner approved; individual real-server test results were not recorded.
- Files in the cloud folder `mcpanel-backup-removed` (and hidden B2 versions) are never cleaned up automatically.
- B2 uses the fixed bucket name `mcpanel-backup`; B2 bucket names are shared by all users, so connecting may fail. Not tested.
- Removing one mod or datapack is still permanent.

Other (from earlier notes, not re-checked on 2026-12-28):
- Live add-on for other Minecraft versions; 1.12 online splitting (1.12 moves untested on a real server).
- Map colours/textures; 3D item pictures; Paper Overworld/End terrain (owner confirmed still missing on Paper, 2026-12-30; see bug 4 above).
- Effects, potions and books for offline players: check what Updates 107-116 cover.
- NBT file editor, safer secret storage (designed only).
- Review items: one user per server, root permission commands, NeoForge 1.20.1, 1.12 save interval, half-written audit line, Log4Shell on Forge, imported modded server version detection, top-bar TPS refresh, snapshot version list, editable staff inventory.
- Remaining `docs/REVIEW-TASKS.md` Phase 3-4 items (popups, map drag, docs that disagree with the code).

## Owner tests still wanted
- Real 1.12.2 Forge and 26.x Vanilla servers; cloud restore from MEGA/Dropbox/B2 in the browser; staff limits; mods tabs.

## Later (2.x)
- AI assistant. Needs owner approval of the design first (`docs/AI-AGENT-DESIGN.md`).
