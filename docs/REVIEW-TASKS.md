# mcpanel-u93 — Review & AI Agent Handoff

This file gives an AI coding agent everything needed to fix, improve, and test **mcpanel-u93** while working with a non-technical owner.

---

## 1. How We Work Together (Read First)

- **Owner's role:** See, test, review, and approve.
- **Agent's role:** Search, read code, plan, edit, run checks/tests, and explain results.
- **Language rules (strict):**
  - Talk in **plain, simple, everyday language**.
  - Avoid code jargon; if a technical word is truly needed, explain it in one short sentence.
  - Never dump large code blocks unless asked.
  - **Before** each batch of edits, share a short plain-English plan:
    1. What is broken (in terms I can see or feel as a user).
    2. How you will fix it.
    3. What could go wrong or what stays unchanged.
    4. How I can test it myself.
  - **After** each batch of edits, share:
    1. What changed (in plain words).
    2. Which checks/tests you ran and whether they passed.
    3. Click-by-click steps for me to test it on the panel.
  - When a choice is needed, give **2–3 simple options** and recommend one.

---

## 2. Project Goal

**mcpanel** is a self-hosted Minecraft Java Edition control panel (Go backend, Svelte 4 frontend, SQLite, systemd, Restic backups, optional Fabric bridge, and SSH-stdio MCP).

Goal: **Every option in the panel works reliably with any Minecraft Java version, loader, update, mod, or world — while staying secure, working, and user-friendly.**

### Rules to never break
- **Do not weaken existing security protections.** The baseline already has strong security:
  - PBKDF2-HMAC-SHA256 passwords (600,000 iterations, concurrency-capped)
  - RFC 6238 TOTP 2FA with atomic replay protection and AES-GCM encrypted secrets at rest
  - Opaque SHA-256-hashed sessions, CSRF token + same-origin checks
  - `O_NOFOLLOW` / symlink guards and atomic temp-file writes
  - Hash-chained audit log
  - Scrubbed Restic wrapper (strips ambient `RESTIC_*` env vars, checks `0600` password file)
  - Loopback-only bridge listener
  - Prompt-injection-resistant MCP stdio (counts only, owner-approved proposals)
- **Zero third-party Go modules** in `backend/go.mod` and **zero runtime npm dependencies** in `frontend/package.json`. Keep it that way unless the owner explicitly approves adding one.

---

## 3. Verified Baseline (Before Any Edits)

- Archive inspected: `mcpanel-u93.tar.gz` (nothing modified during review).
- Size: ~23k Go LOC (+ ~7.3k test LOC), ~4.4k frontend LOC.
- `go vet ./...`: **0 warnings** (`go1.24.3 linux/amd64`).
- `go test ./...`: **All 13 tested Go packages passed:**
  - `internal/api` (~117.9s)
  - `internal/audit`, `internal/auth`, `internal/bridge`, `internal/config`, `internal/curseforge`, `internal/mc`, `internal/migration/crafty`, `internal/modrinth`, `internal/profiles`, `internal/restic`, `internal/store`, `internal/svc`
  - (`cmd/mcpanel` and `internal/web` have no test files.)

---

## 4. Prioritized Task List

### Phase 1 — Data Safety & Crash Bugs (Do First)

| # | Severity | What's Wrong (Plain Words) | Exact Location |
|---|---|---|---|
| 1 | High | **Two actions can collide and corrupt files.** Editing player inventory offline, saving a file, or deleting files checks if the server is stopped, but doesn't lock the server while working. A backup, restore, world switch, or server start can run at the same time. Fix by acquiring `s.busy(w, i.ID)`. | `backend/internal/api/ops.go:803` (`setSlot`), `backend/internal/api/files.go:140` (`saveFile`), `backend/internal/api/files.go:192` (`deleteFiles`) |
| 2 | High | **Inventory crashes on double-click of an empty slot.** Reads `item.kind` when `item` is empty. Fix with `!item?.kind`. | `frontend/src/lib/Inventory.svelte:146` |
| 3 | High | **Confirmation popups can hit the wrong server.** Switching servers while a "Are you sure?" popup is open runs the action on the *new* server. Fix by capturing `inst.id` when the popup opens (matching `Power.svelte:12`). | `frontend/src/lib/LiveLog.svelte:7-11,43`, `Players.svelte:39-43,83`, `Mods.svelte:48-67,135`, `CurseForge.svelte:34-40,81`, `Backups.svelte:24-31,49`, `Cloud.svelte:33-39,83` |
| 4 | High | **"Rebuild server" wipes without asking.** The UI warns that the world and mods are not carried over, yet runs immediately on click. Add the standard `Confirm` popup. | `frontend/src/lib/Servers.svelte:37-41,66-75` |
| 5 | High | **Session expiry during upload/replace/export doesn't return to Login.** Raw `fetch()` skips `api()`'s 401 redirect. | `frontend/src/lib/Files.svelte:38,57`, `frontend/src/lib/WorldMap.svelte:58` |
| 6 | Medium | **Replaced uploads can lose server write permission.** Unlike `replaceFile` in `files.go:115`, `upload?replace=1` doesn't preserve the old file's group (`Chown(-1, old.Gid)`). | `backend/internal/api/transfer.go:201-223` |

---

### Phase 2 — Universal Version / Loader / Mod / World Compatibility

| # | Severity | What's Wrong (Plain Words) | Exact Location |
|---|---|---|---|
| 7 | High | **Online armor & offhand disappear on 1.21.5+ / 26.x.** Live inventory and slot checks only read `Inventory` and `EnderItems`, ignoring the newer `equipment` compound. Offline reads already handle it, so online players look naked and slot moves can treat occupied armor/offhand slots as empty. | `backend/internal/mc/rcon.go:166-172`, `backend/internal/mc/edit.go:70-88` |
| 8 | High | **Forge/NeoForge mod details get overwritten by dependencies.** `inMod` is never reset when a new `[table]` or `[[dependencies.*]]` header starts, so a dependency's `modId`/`version` replaces the mod's own info. Also support single-quoted strings, inline `#` comments, and `${file.jarVersion}`. | `backend/internal/profiles/profile.go:719-765` (`parseModsTOML`) |
| 9 | High | **Pre-1.13 enchantments & pre-1.8 items vanish silently.** `itemTags` only reads string-ID `Enchantments`/`StoredEnchantments` (misses lowercase `ench` with numeric IDs). `readItem` skips non-string item IDs. | `backend/internal/mc/tags.go:65-71`, `backend/internal/mc/nbt.go:238-241` |
| 10 | Medium | **Folia is treated like Paper.** Installing non-Folia Paper/Spigot/Bukkit plugins on Folia can crash or corrupt worlds. Separate Folia from Paper. | `backend/internal/profiles/profile.go:196-197`, `backend/internal/modrinth/modrinth.go:204-212` |
| 11 | Medium | **Snapshots, pre-releases, and release candidates are blocked** in 5 places (strict `X.Y` / `X.Y.Z` checks). | `config.go:55`, `profile.go:411,421`, `newserver.go:300-304`, `bridge/protocol.go:21`, `ops.go:682-690` |
| 12 | Medium | **Closed loader list rejects hybrids/proxies/custom loaders** (e.g., `arclight`, `mohist`, `catserver`, `magma`, `babric`, `sponge`, `velocity`) instead of falling back to safe basic mode. | `backend/internal/config/config.go:205-212` |
| 13 | Medium | **Server creation has author-specific hardcodes:** blocks ports `25565` and `25575`, caps RAM at `4` GB, only scans `/usr/lib/jvm/java-*-openjdk-*` (misses Temurin/Corretto/Zulu/GraalVM), and Paper v3 only accepts `Channel == "STABLE"`. | `backend/internal/api/newserver.go:57-69,218-221,412-417` |
| 14 | Medium | **Fabric bridge is 1.20.1 / Java 17 only** and heartbeat validation rejects valid modded/plugin states (`Online > MaxPlayers`, `Health > 1000`, `XPLevel > 10000`, `Y` outside `[-2048, 2048]`). | `fabric-bridge/src/main/resources/fabric.mod.json:11`, `backend/internal/bridge/protocol.go:92,105` |
| 15 | Medium | **Mod catalogue & detection edge cases:** `LatestVersion` skips `server_side` checks; CurseForge doesn't fall back Quilt → Fabric; newer beta/alpha builds get flagged as "updates" (actually downgrades) to an older release; log substring matching can false-positive on mod/MOTD names. | `modrinth.go:239-250`, `curseforge.go:35`, `modupdates.go:94`, `profile.go:308-322` |
| 16 | Low | **Modded dimension regex rejects `.` and `/` and only searches 2 folders deep;** profile regexes are recompiled inside loops on every call; `modrinth.ValidJar` rejects spaces/`[`/`]`/`@`; `plainName` ignores `extra`/`translate`/`with` JSON text. | `mc/layout.go:53,60`, `profile.go:535,545`, `modrinth.go:172`, `mc/tags.go:13-29` |

---

### Phase 3 — Security Polish, Diagnostics & Friendlier UI

| # | Severity | What's Wrong (Plain Words) | Exact Location |
|---|---|---|---|
| 17 | Medium | **Cloud sign-in hides the real error reason** (including why Dropbox sign-in fails in `CURRENT_STATE.md`). Surface a safe, scrubbed explanation without leaking secrets, audit-log failed OAuth callbacks, and cap `oauthPending` map size. | `backend/internal/api/oauth.go:103,135,144-181`, `cloud.go:186` |
| 18 | Medium | **Owner console commands are logged verbatim** (up to 200 chars) — secrets typed in commands could end up in the audit log. Also align `features()` text (`"no shell or free-form input"`) with actual owner behavior. | `backend/internal/api/ops.go:711-714,742`, `api.go:461` |
| 19 | Medium | **API errors shown in green success box** instead of red error box. | `frontend/src/lib/Players.svelte:42,56` |
| 20 | Medium | **Server-switch & upload UX bugs:** `FullLog` keeps old server's archived log filename; `Files` shows both success & error banners on partial upload failure and silently drops unsaved edits on server switch; `WorldMap` polls `/players` even when stopped and lacks a server-ID race guard; `Chat` never clears its `setTimeout`. | `FullLog.svelte:6-16`, `Files.svelte:48,94-95,101`, `WorldMap.svelte:234-241`, `Chat.svelte:15` |
| 21 | Medium | **Misleading role copy & inconsistent Save World permissions:** `InventoryPage` and `Maintenance` say *"Only the owner..."* when staff also have access; `Overview` restricts Save World to owners while `Maintenance` allows staff. | `InventoryPage.svelte:44`, `Maintenance.svelte:18-19`, `Overview.svelte:69` |
| 22 | Medium | **Missing confirmations & native popup:** Cloud Disconnect and Map Mark Delete run immediately; `CraftyMigration` uses browser `confirm()` instead of `Confirm.svelte`; `Accounts`, `Inventory`, and `LiveLog` lack `busy` button locks. | `Cloud.svelte:60,67`, `WorldMap.svelte:340`, `CraftyMigration.svelte:20`, `Accounts.svelte:6-18,35`, `Inventory.svelte:244-245`, `LiveLog.svelte:7-11` |
| 23 | Medium | **Accessibility & laptop friendliness:** `Confirm.svelte`, `Servers.svelte:117`, and command palette lack focus traps/restoration (`Confirm` lacks `Escape`/backdrop close); `WorldMap` pan requires middle-mouse drag; `Files.svelte:121` hides file input from keyboard tab order. | `Confirm.svelte:5-10`, `Servers.svelte:117-119`, `WorldMap.svelte:111`, `Files.svelte:121` |
| 24 | Low | **Small polish & safety items:** allow changing role or resetting 2FA without forcing a new 12-char password; replace global 5-viewer SSE cap; validate `localStorage` theme against `['overworld','nether','end']`; narrow overly broad `secretLine` regex; remove unused `Soon.svelte`; rename "Forget" to "Delete" in `Backups.svelte`; fix `"OP"` avatar for staff/viewers; add `type="number"` in `Settings.svelte`; deduplicate SVG data URIs in `app.css`. | `users.go:44`, `ops.go:598`, `App.svelte:87-88,134`, `files.go:23`, `Soon.svelte`, `Backups.svelte:45,51`, `Settings.svelte:35`, `app.css:918-925,1355-1368` |

---

### Phase 4 — Docs, Deploy & CI

| # | Severity | What's Wrong (Plain Words) | Exact Location |
|---|---|---|---|
| 25 | Medium | **Docs disagree with the code (and themselves):** `README.md` omits `staff` role; `docs/COMPATIBILITY.md` claims NBT inventory is Fabric 1.20.1 only; `docs/LIMITATIONS.md` claims no CurseForge; `docs/VERSIONS.md` contradicts itself on modded dimensions, 1.13–1.15 RCON positions, and pre-1.20.3 TPS. | `README.md:12`, `docs/COMPATIBILITY.md:18,32`, `docs/LIMITATIONS.md:58`, `docs/VERSIONS.md:53-55,74-76,243-295,375-390` |
| 26 | Low | **Audit log & deploy hardening:** `loadHead` re-reads the entire audit log from line 1 on startup/`refresh()` and `Log()` silently drops errors; `mcpanel.service.example` `ReadWritePaths` omits Restic repo and `instancesRoot`; `TimeoutStopSec=13h` can stall restarts for hours; `install-u93.sh` hardcodes host-specific users/paths. | `audit.go:81-132,214-220`, `deploy/mcpanel.service.example:22,25`, `scripts/install-u93.sh` |
| 27 | Low | **CI gaps:** `-race` only runs on `api`, `auth`, and `store`; `fabric-bridge` is never built in CI; devDeps aren't audited. | `.github/workflows/ci.yml` |
| 28 | Note | **Public repo warning:** `CURRENT_STATE.md:8` notes the GitHub repo was publicly cloneable and a review note contained the server address. Remind the owner to check and lock that down manually. | `CURRENT_STATE.md:8` |

---

## 5. How the Agent Should Start

Do **not** edit any files yet. First reply with:
1. Confirmation that you will explain everything in plain, simple language.
2. A short plain-English plan for **Phase 1 only** (items 1–6).
3. Simple click-by-click steps showing how I will test Phase 1 once you finish.
4. Ask for my go-ahead.
