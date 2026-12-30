# Known limitations and validation still required

**This is an experimental `0.x-pre` test build. Experimental. For test servers only.** It is not certified for a production server. This page describes limitations honestly; the top-level [`REPORT.md`](../outdated/REPORT.md) records the commands and results for this delivery.

## Source changes completed, but host validation remains

- **Fabric bridge:** metadata is targeted at Minecraft 1.20.1 / Java 17 and the default endpoint is the dedicated loopback listener. Gradle was unavailable in the sandbox, so the bridge was not compiled, packaged, or loaded by a real Fabric server. No Gradle wrapper was generated. Build and test it on a disposable Fabric 1.20.1 / Java 17 instance.
- **Compatibility matrix:** the disposable smoke script is present. Only syntax and the explicit EULA refusal guard were run here. No Minecraft software was downloaded or launched. The owner must review and accept the EULA before opting in to the matrix.
- **Host integration:** no real systemd service, polkit rule, socket-activated FIFO, reverse proxy, SSH forced command, Restic repository, or Minecraft server was operated. The service examples were syntax-checked with placeholder commands/paths substituted; behavior on the target Ubuntu/systemd/polkit versions remains unverified.
- **ARM64:** this sandbox produced a Linux amd64 binary only. Build natively on the Ubuntu ARM64 host and verify `libsqlite3.so.0` there.
- **Modrinth and Restic:** the mod-install workflow is tested with a local fake Modrinth endpoint and a fake Restic executable. A real Modrinth download, real repository snapshot, failure recovery, and staged apply still require a disposable host.
- **Audit export:** the chain, CLI, sender, and receiver have automated/local checks. A separately administered collector host, pinned host key, dedicated SSH account/key, append-only filesystem protection, and real timer execution have not been provisioned here.
- **Full API race run:** the broad `go test -race ./internal/api` attempt exceeded the sandbox time limit. Targeted API race coverage for staged mod install passed; auth and store race suites passed separately.

## Frontend build blocker

The Svelte source contains the updated support profile, proposal approval, mod-install warning, and pre-release footer UI. However, repeated `npm ci --no-audit --no-fund` attempts timed out because DNS lookups for `registry.npmjs.org` returned `EAI_AGAIN`. The partial `node_modules` directory did not contain Vite. As a result:

- `npx eslint .` and `npx vitest run` were not run in this continuation.
- A current `npm audit --omit=dev` was not completed in this continuation. A check in the earlier imported baseline reported zero production vulnerabilities, but that is not a new result for these edits.
- `npm run build` could not be run.
- The embedded JavaScript under `backend/internal/web/dist/assets/` remains the imported prototype bundle. The embedded HTML title and static release footer/CSS were updated, but the JavaScript bundle does not contain all current Svelte source changes.
- The delivered Go binary therefore embeds that older JavaScript bundle. It is useful for backend/source inspection and disposable backend testing only; rebuild the frontend and binary before relying on the updated UI.

On a machine with npm registry access, run from the repository root:

```sh
cd frontend
npm ci
npx eslint .
npx vitest run
npm audit --omit=dev
npm run build
cd ..
make release
```

## Security design limits still documented

- F5 is implemented: TOTP counters are atomically consumed, and persisted TOTP secrets use AES-GCM with a key in `dataDir/totp.key`. Protect and back up that key separately; losing it invalidates stored TOTP secrets. Legacy plaintext values migrate on database open.
- F6 is implemented: pending proposals are capped at ten, requester cooldown is enforced, approval requires a fresh unconsumed owner TOTP, and stop/restart requires acknowledgement when players are online or status is unknown. The updated Svelte approval flow has not been rebuilt into the embedded bundle.
- F7: MCP returns no log text and no player names or positions, only counts. The requester identity remains the fixed `mcp-ssh` label because the current forced-command protocol does not provide a trusted SSH key comment.
- F8 is implemented: new audit JSONL records are hash-chained and checked on startup; `mcpanel audit-head` exports a verified head. Old unchained lines are treated as a legacy prefix anchor and are **not** retroactively authenticated. Audit DB/JSONL writes are not atomic together. Off-host collector provisioning remains the operator's task.
- F9 is implemented: mod installation is owner-only, privately staged, SHA-512 verified, requires a successful pre-install Restic snapshot, rechecks server stopped state, and applies atomically without overwriting an existing JAR. Real Modrinth and Restic integration remain untested.
- F10 is implemented in the sample panel service: empty capability set, restricted address families, system-service syscall filter, memory cap, personality lock, kernel protections, and restrictive umask. Actual compatibility and the resulting `systemd-analyze security` score depend on the host.
- F11 is implemented: `whitelist off` is high-risk and requires explicit confirmation.

## Product and operational limits

- Backups require the Minecraft service to be stopped; there is no live `save-off`/flush bridge path. Restic operations are synchronous and process-local locking does not coordinate with a second panel process or external administrators.
- Online move/split/collect is refused on 1.12 (no safe way to read the live inventory there) and for items with extra data before 1.17 (`replaceitem` would drop custom names, enchantments or damage). Saved-file edits while the player is offline cover these versions without losing data.
- Player files that Minecraft writes owner-only (0600) need group write for offline edits while the server runs. The provided systemd path unit and oneshot (see `docs/SYSTEMD.md`) repair that; a custom `level-name` or a non-systemd setup needs an equivalent repair outside the game write.
- Restore may not preserve original owner/group, ACLs, capabilities, or SELinux labels when executed as an unprivileged panel account. Verify ownership and filesystem access before restarting the server.
- Player lists inferred from logs are best-effort; they are not authoritative live state. The optional bridge supplies heartbeat telemetry only.
- Unknown server/loader combinations stay at Core tier. Profiles are not labeled `verified` without real-server evidence; synthetic parser fixtures do not constitute a verified server profile.
- mcpanel does not install Java or infer a compatible Java runtime for every arbitrary mod.
- The bridge must remain bound to a literal loopback address. A Minecraft server on another host needs a separately reviewed SSH tunnel terminating on the panel host loopback; do not proxy `/internal/` through the public reverse proxy.
- No general-purpose terminal, privileged file editor, in-panel AI chat, or public MCP listener is included. CurseForge works with your own API key. RCON: the panel turns it on for managed servers to read TPS, players and inventories, and connects only to 127.0.0.1. Minecraft itself may listen on every network interface, so the RCON port (game port + 10000 when the panel sets it) must stay blocked by the firewall.
