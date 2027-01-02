# mcpanel: full plan, four agents in a loop

Written 2026-12-31 by Agent S at the owner's request. Replaces the 27 December plan (in `outdated/`).

## How the loop works

1. `coordination/TURN.md` says the phase and whose turn it is. If it is not your turn, say so and stop.
2. Order: A, B, C, D, then A again. Do only your own part of the current phase.
3. The owner approved this plan, so start without waiting for another go-ahead. Still stop and ask before: a new dependency, anything that weakens security, a change to how the live servers run, deleting owner data, or a choice this plan does not settle.
4. Agent S is not asked to review between turns. S reviews once, when all phases are finished. C is the reviewer inside the loop.
5. End your turn with: a TAR of changed and new files only, paths from the project root (no .git, node_modules or HANDOFF.local.md), named `turn-p<phase>-<letter>.tar`; a list of deleted files; real check results; your `coordination/agent-x.md`; and TURN.md set to the next agent.
6. Run all required checks in `CONTRIBUTING.md`. Never claim an untested thing works.
7. A phase is finished when D confirms: every item done, C has no open blocking problem, checks pass. If not, D keeps the same phase number and hands back to A. If so, D moves TURN.md to the next phase.
8. Nothing to do in your part? Say so, update TURN.md and pass on.

## Who does what

| Agent | Job | Files |
|---|---|---|
| A | Backend, security, version logic | `backend/` except C's |
| B | Screens, phone layout; rebuilds `web/dist` | `frontend/`, `backend/internal/web/dist` |
| C | Tests, review of A and B, map generator | tests, `worldmap*`, `pregen*`, test scripts, compatibility docs |
| D | Release: install and rollback, documents, closing the phase | install and rollback scripts, `docs/` |

Every agent may add to `HANDOFF.md` and `RELEASE-NOTES.md`. For another agent's files, write a request in your coordination note.

## Audit findings (owner accepted all, 2026-12-31)

Details are in `docs/AUDIT-PLAN.md`. A, B, C, D, E, F confirmed against current code. I, J confirmed on u121, check again. G not checked: check first. H is designed only.

## Phase 1: cloud status and small safety fixes
- **A:** per cloud service, save last successful upload, last try and result (survives restart; a failed or skipped try never moves the success time; no tokens or raw errors), return it from `GET /api/cloud`. Do not say "done" when nothing was sent. Fix findings C, D, E, I, J.
- **B:** one line per service: name, on or off, last success or "Never", latest failure. Readable on a phone.
- **C:** test one service failing, one off, restart, disconnect and reconnect; test each fix; review.
- **D:** one shared install script and one rollback script that restarts the old panel if any step fails. Backups note: safety copies are cleared at the first normal backup after 30 days. `deploy/mcpanel.service.example` and `INSTALLATION.md`: allow the folder above the server, so trash works.

## Phase 2: busy servers and the owner's four bugs
Ask the owner which of the four bugs (`HANDOFF.md`) still happen, with version, loader and steps.
- **A:** finding F (lock each server so a backup and a start cannot overlap, MCP process too) and G (stopped server for chunk export). Fix remaining inventory, enchanted book, duplication and Paper map problems (map code: C).
- **B:** screen side of those bugs; show why an action is refused.
- **C:** tests for moves (no duplication), books, potions, enchants, Paper Overworld and End map.
- **D:** release, plus a click test for the owner.

## Phase 3: separate servers and secrets
- **A:** finding A (per-server permission checked on every route, including add-ons, art and MCP; the owner sees all; existing accounts keep their access until the owner changes it; new accounts get none). Finding B (one system user per server). Finding H (cloud keys encrypted, following `docs/SECRET-STORAGE.md`).
- **B:** screen to choose each user's servers.
- **C:** prove one user cannot reach another server by changing an ID; prove one server cannot read another's files; review.
- **D:** careful move and undo steps for finding B. Owner tries it on the test server first. Never touch Crafty or port 25565.

## Phase 4: any version, any loader
- **A:** remaining version and loader gaps in `docs/VERSIONS.md`.
- **B:** show version, loader and confidence; say why a feature is unavailable; one job bar; large tap targets; keyboard use in inventory and map.
- **C:** tests per version group and loader; update `docs/COMPATIBILITY.md`; mark "Verified" only for real runs.
- **D:** release and owner test list.

## Phase 5: ready-made terrain map (appendix below)
- **C leads:** generator, limits, copy and transfer.
- **A:** security and job locking, mod install path.
- **B:** area selection, estimate, progress, pause and cancel, markers.
- **D:** release. Gate as in the appendix.

## Phase 6: finishing
- **A:** undo for inventory edits; automatic cleanup choice for removed cloud files; B2 bucket name clash; mod and datapack removal goes to trash.
- **B:** first-time setup page; inventory undo button; repair a damaged cloud switches file; remaining popup and map drag items in `docs/REVIEW-TASKS.md`.
- **C:** full final audit of the whole panel.
- **D:** make documents match the code; final report for Agent S and the owner, listing everything not tested on a real server.

Not in this plan (each needs the owner's separate approval): SFTP, outside API, Discord control, Bedrock, in-panel AI, licence and publishing.

## Appendix: terrain map specification (Phase 5)

### What it is

In the Map section the owner picks a dimension, a centre and borders, and presses **Generate**. The server creates that terrain without any player walking there, and the panel draws it. Because the real server generates it, mods and datapacks apply.

### Hard limits (show these in the UI)

- Terrain cannot be drawn accurately without being generated. The chunks are written into the world.
- Generated chunks keep that generation: later mod or datapack changes do not redo them.
- Needs the server running.
- Heavy on CPU and disk.

### Selecting an area

The owner clicks a first chunk and then a last chunk on the world map (the two corners; the map shows a chunk grid and highlights the rectangle), or types a number of chunks. Ungenerated space must be clickable. Then one **Pre-generate** button, with a confirmation. Use the generator's corner selection if it has one (check `chunky corners`). The UI shows the size in chunks and blocks (1 chunk = 16 x 16 blocks), and estimated disk and time.

### All versions: one screen, several generators

C builds one generator interface and picks the method that fits the detected server. Test every row before enabling it.

| Server | Method |
|---|---|
| Loader or plugin server, 1.13.2 to 26.x | Chunky, only where a build exists for that exact version and loader |
| Forge 1.12.2 | Chunk Pregenerator (evaluate) |
| Vanilla 1.13.1 to 26.x | Built-in `forceload` in small batches, unloading each after saving (to be proven) |
| Anything else, including vanilla 1.12 | Show "not supported yet" and why |

Optimise for each: batch size, pause when players are online or tick time rises, low-disk stop, resume after restart. Measure on the Oracle ARM server before choosing defaults.

### Build

**C (lead)**

1. Fixed, validated commands only, sent over the internal RCON (`chunky world`, `center`, `radius`, `start`, `pause`, `continue`, `progress`, `cancel`). Never pass user text through. Check the syntax of the installed version.
2. Do not hardcode world names: they changed in 26.1.
3. Before starting: owner-only confirmation, size limit, disk estimate and free-space check, backup.
4. Pause when players join or disk runs low. Resume after restart.
5. Map: modded block colours from the mods' own textures; unknown blocks shown clearly, never guessed silently.
6. Structure markers read from the structure data saved in chunks (works for modded structures that record it).
7. Draw in tiles and cache them, so the Oracle server stays light.

### Scheduling

**Pre-generate now** or **Schedule**: a start time and an optional nightly window (for example 02:00 to 07:00). Reuse the existing schedules (`api/schedule.go`). Pause at the end of the window or when players join, and continue next time until done. Never overlap a backup, restore or scheduled restart. If the server is stopped, skip and say so; do not start it without the owner's choice. Show the next run and progress; allow cancel. Use the server's time zone and show it.

### Generate on a copy, then Transfer

**Generate on a copy is the default**, so the original server is not overloaded. Chunky (or other generator mod) is installed only on the copy, never on the original unless the owner chooses direct generation. Build direct generation first as the engine, then this.

- Limit the copy so the original keeps priority (systemd `CPUQuota`, `MemoryMax`, `Nice`, low I/O priority). Pause it if the original's tick time rises.

- The copy has the same Minecraft version, loader, mods, datapacks, configs, seed and world-generation settings. It has no players, builds or player data. It generates only the chosen dimension and area.
- It listens on localhost only, on a free port (never 25565), with its own folder. Check RAM and disk first; if both servers do not fit, say so and offer to run when the original is stopped.
- **Transfer** is a separate button: original server stopped, backup taken, versions and mods compared (refuse on any difference), preview of how many chunks will be added.
- **Never overwrite a chunk that exists in the original.** Merge chunk by chunk (region files hold many chunks, so never copy whole files over existing ones), including the matching `entities` and `poi` data. Handle both old and 26.1 world layouts.
- If the merge fails, restore the backup. Test with player builds next to the new area, structures on the boundary, and mods that keep their own world data.
- Delete the copy only after the owner confirms the result.

**A:** review C's security, job locking (no backup or restore during generation), install path for the mod with owner approval.

**B:** area selection on the map, estimate before start, progress, pause and cancel, structure markers with a toggle, dimension picker including modded ones.

**Gate:** each enabled row above passes on a disposable server, including one heavily modded; the live server stays usable; limits shown in the UI.

## Later roadmap (added 2027-01-02, owner's ideas)

Phases 1 to 6 stay as written. Nothing below starts until the owner opens that phase. Research notes: `docs/PANEL-STUDY.md`.

### 1.0, after Phase 6
- **Change version in the same folder.** Before anything is touched: list mod, plugin, datapack and dependency problems, including unknown ones. Upgrade: warn that going back needs a backup, make one, ask about updating mods. Downgrade: strong warning; the person types the owner name and server name. Record who did it. One-button way back. Every loader. Unknown future versions stay blocked until checked. (Today "Change version" installs a fresh server.)
- Restore must clearly report success or failure; reliable uploads with drag and drop; better upload, download and link buttons.
- Server icon editor (64x64 PNG) and multiplayer-list text editor with colours, styles and symbols, limited to what Minecraft can show.
- Upload an existing server.
- Screen audit: accessibility, text and spacing rules (B).
- Readable version line, for example `1.0 · Minecraft 1.12.2–26.4.1 · update 150 · 2027-06-01`; list only tested versions.
- Public beta at the user's own risk with backups built in, then release.

### 1.x
- Backup copy to macOS and Linux computers: research scheduling, key storage and sleep; needs a tester with a Mac.
- Move from Crafty, Pterodactyl, AMP, PufferPanel and MCSManager.
- Panel update from inside the panel: confirm, back up servers and panel data, then update.
- Website on a machine or space separate from game servers; search visibility; social links in the panel.
- Remote control: installable web page first, app later.
- Languages (Arabic, French, English first), own logo, server groups, seasonal looks, new-Minecraft themes.

### 2.0
- AI helper with a choice of major AI services; acts only when asked, shows each change first, backs up before editing, strict limits. Checks, edits and creates mods and datapacks; reads player data when a modded server does not show inventories. Chat bubble with fix and speed advice. Say what data is sent to the AI service.
- Easy community skin customisation.

### 3.0
- Bedrock.

### 4.0
- Flexible in-game messages, bars and data displays with custom colours and styles, for owner and staff. Research what servers need; commands first, add-ons per loader only where needed.

### Rules for all of it
Lightweight, fast and easy to use. Backups and security stay free. Premium features get one page and small labels, never pop-ups.
