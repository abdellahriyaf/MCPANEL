# mcpanel: plan for three Claude agents, three phases

Written 27 December 2026, from a review of u116.

## 0. Read this first (every agent)

1. Read `HANDOFF.md`, `CONTRIBUTING.md`, then this file. Ignore `outdated/`. If they conflict, `HANDOFF.md` wins.
2. The owner, Abdellah, is a beginner. Use plain words and no large code dumps.
3. Before editing: give a short plan (what is broken, the fix, risks, how to test) and **wait for his go-ahead**.
4. After editing: what changed, what you ran and the results, click-by-click test, what you did not try.
5. Never touch Crafty or port 25565. Never weaken security. No new dependencies without approval. No server addresses, keys or passwords in the repo.
6. Never call your own work approved. Abdellah approves it.
7. Check the code before trusting this file. Line numbers and findings may be out of date.

**Goal:** works with Minecraft 1.12 through 26.x, not tied to one version or loader.

## 1. The team

| Agent | Job | Owns (only this agent edits) |
|---|---|---|
| **A: Core** (also coordinator) | Backend, security, version logic | `backend/` except C's files; `HANDOFF.md`, `RELEASE-NOTES.md` |
| **B: Interface** | Screens, usability, accessibility | `frontend/` |
| **C: World and Proof** | Terrain map, tests across versions, review of A and B | `backend/internal/mc/worldmap*`, new `backend/internal/api/pregen*`, `scripts/`, compatibility docs |

### Working together

- Start from the GitHub `dev` branch or the newest archive. Never change `main`, never push; hand back a TAR. Only one agent works at a time, in the order A, B, C, D.
- Keep changes small.
- Each agent keeps `coordination/agent-x.md` in the project: doing, done, blocked, needs from others.
- Need a change in another agent's files? Write the request there. Do not edit them.
- B and C get new API shapes from A in writing **before** building on them.
- Only A rebuilds `backend/internal/web/dist`, once, at the end of each phase.
- A phase ends only when its gate passes and Abdellah approves. Do not start the next one early.

### Checks before every delivery

Run everything under "Required checks" in `CONTRIBUTING.md`. Go needs `gcc` and `libsqlite3-dev`; on Windows use WSL.

### Seeing the UI

Use the Playwright plugin with a local dev panel (`make dev`, sample data only). Screenshot each changed screen at desktop width and at 390 px. Never point the browser at the live server.

Agent D was added on 2026-12-30, fourth in order. Its job and files are not defined yet; ask the owner.

## 2. Phase 1: safety

**A**

1. A backup containing a symlink saves but cannot be restored (reproduced). Make backup and restore follow one safe policy. Add a round-trip test.
2. Cloud `rclone sync` can run during a local backup or prune. Add a shared lock and a repository check; propose a non-destructive copy.
3. Status and log streams stay open after a session is revoked. Re-check on each tick.
4. The export-zip upload is cut at the 30 s read timeout. Extend the deadline.

**B**

1. Screenshot every screen and write `docs/UI-AUDIT.md`: what is confusing, broken on phones, or unreadable.
2. Stop polling in hidden tabs and when no job is running (`Progress`, `WorldMap`).
3. Live log: pause, keep scroll position, offer reconnect.

**C**

1. Write failing tests for A's items 1 and 3, then review A's fixes.
2. Set up disposable test servers for 1.12.2, 1.16.5, 1.20.1, 1.21.1, 1.21.11 and the newest 26.x. Abdellah must accept the Minecraft EULA first.
3. Spike: prove pre-generation works on one disposable Fabric server and measure disk and time.

**Gate:** all checks pass, the four fixes are tested, Abdellah has seen the UI audit.

## 3. Phase 2: any version, any loader

**A**

1. New package `mcversion`: parses releases, pre-releases, snapshots and 26.x, and returns capabilities. No other code compares version numbers.
2. Groups: 1.12; 1.13–1.16; 1.17–1.20.4; 1.20.5–1.21.4; 1.21.5–1.21.11; 26.x. Check each boundary against real behaviour.
3. Trust order: the file's `DataVersion`, folders on disk, the server's reply, then the version table.
4. Unknown version: do **not** assume newest. Disable version-specific writes and ask the owner to set it.
5. Loaders add features and never block basic ones. Remove the `fabric-1.20.1` special case once tests cover it.
6. Support enchanted books on 1.12.

**B**

1. Show version, loader and confidence on Overview, with an owner override.
2. Every unavailable feature says why.
3. One job bar on all pages; large tap targets on phones; keyboard pass through inventory and map.

**C**

1. Automated test per group: give an item, read it, edit it offline, restart, read again.
2. Repeat on Fabric, Paper, Forge and NeoForge where each exists.
3. Publish a per-feature table. "Verified" only for combinations that really ran.

**Gate:** every group passes on vanilla; failures are listed honestly.

## 4. Phase 3: ready-made terrain map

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

## 5. Abdellah's requests

Write what you want here. A assigns each to one agent and one phase.

- [ ]
- [ ]

## 6. Start messages (copy one into each Claude session)

**Agent A:** You are Agent A (Core and coordinator). Read `docs/AGENT-PLAN.md` and follow it. Start Phase 1: give me your plan and wait.

**Agent B:** You are Agent B (Interface). Read `docs/AGENT-PLAN.md` and follow it. Start Phase 1: give me your plan and wait.

**Agent C:** You are Agent C (World and Proof). Read `docs/AGENT-PLAN.md` and follow it. Start Phase 1: give me your plan and wait.

## Next task: latest update for each cloud service (owner request, 2026-12-31)

Goal: on Online backup, every connected service shows its name, on or off, when it was last updated successfully, and whether the latest try failed.

- **Agent A (backend):** save per service: last successful upload time, last try time and result. Keep it after a restart. A failed or skipped try never moves the success time. No tokens or raw error text in it. Return it from `GET /api/cloud` and write the shape in `coordination/agent-a.md`. Also fix: if every service is switched off during an upload, do not report "done" or delay the next daily upload.
- **Agent B (screens):** one line per service, readable on a phone. Show "Never" when there is no successful upload, and "Off" with the old date for a switched-off service. No `style="..."`.
- **Agent C (proof):** test one service failing, one off, a restart, and disconnect then reconnect.
- **Agent D (release):** release notes, install and rollback steps.

Accept when: each service's date changes only after its own successful upload, and all checks in `CONTRIBUTING.md` pass.
