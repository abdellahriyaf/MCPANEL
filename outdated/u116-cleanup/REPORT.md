# mcpanel 0.x-pre — continuation and final sandbox verification report

**Build date:** 2026-12-20
**Environment:** Linux amd64 sandbox, Go 1.23.2, Node.js 22.16.0, npm 10.9.2, Java 21.0.12.
**Release label:** `0.x-pre`
**Warning:** **Experimental. For test servers only.** This is not certified for production.

## Executive summary

This continuation completed the remaining security-code work F5–F10 that was left outstanding in the earlier delivery. The repository now includes TOTP encryption and replay protection, stronger proposal approval safeguards, MCP log redaction and untrusted-output labeling, a hash-chained audit log and off-host export scripts, owner-only staged mod installation with a mandatory pre-install backup, and a hardened sample systemd unit. Additional tests were added for TOTP migration/concurrency, IPv6 redaction, and a fake-Modrinth/fake-Restic mod-install flow.

The latest backend verification passed: `go vet ./...`, `go test ./...`, fresh race tests for auth/store, and targeted race tests for the staged mod-install API. Shell syntax checks, compatibility EULA refusal guard, audit-head receiver checks, audit-head CLI, adapted systemd unit syntax, native amd64 build, binary version, dynamic SQLite linkage, and checksum also passed.

**This cannot honestly be called a zero-task or production-ready delivery.** npm package downloads repeatedly failed with `EAI_AGAIN`, so the Svelte bundle could not be rebuilt; the bundled JavaScript is still the imported prototype bundle and does not contain every updated Svelte screen. Gradle is not installed, so the Fabric mod could not be compiled. The full API race suite timed out. No Minecraft server, real Restic repository, systemd service, polkit authorization, reverse proxy, FIFO, SSH key, off-host collector, or ARM64 host was exercised. These require a disposable host and/or external services that are not present in this sandbox.

No real Minecraft server or production host was contacted or modified. No credentials were requested or used. No Minecraft server JAR was downloaded or launched. The only network attempts were npm package downloads, which failed at DNS resolution.

## Work packages completed

### Previously delivered work retained

| Work | Commit(s) | Current source status |
|---|---|---|
| Git import and history | `29a381f` onward | Original archive imported as a baseline; all subsequent work is committed. `.git` is included in the new archive. |
| F2 — separate bridge listener | `845e0b3`, `6fd5883` | Bridge route removed from the public mux; separate listener defaults to `127.0.0.1:8081`; config accepts literal loopback IPs only; public `/internal/` returns 404. Tests cover valid/bad token, stale/replay, protocol, public mux and configuration. |
| F3 — trusted proxy login limiting | `4676c5e` | `trustedProxies` CIDRs; XFF honored only from trusted immediate peer; right-most untrusted address is derived; malformed chains rejected; account limit remains 5 failures/5 min and IP limit is 40/5 min; audit stores derived IP only. |
| F1 — Fabric version target | `7d0a07f` | Fabric metadata targets Minecraft 1.20.1, Yarn `1.20.1+build.10`, Fabric API `0.92.11+1.20.1`, Java 17 and Loom 1.6.12. Default bridge URL points to port 8081. It is not compiled here. |
| WP4 — profiles and parsers | `41eb146` | Embedded versioned profile schema and data for Core, Vanilla, Fabric, Fabric 1.20.1, Quilt, Forge, NeoForge and Paper. Read-only detection, confidence/fallback, bounded JAR metadata parsers, Java hints, profile-driven log/console rules, loader/version-aware Modrinth filtering, and conservative inventory handling. |
| WP5 — compatibility checks | `28634f6`, `f6a2cce` | Disposable smoke script and GitHub Actions workflow included. It does not run without explicit EULA opt-in. |
| WP6 — packaging baseline | `8adb875`, `eedc45a` | Old imported binary removed; native build target, `0.x-pre` version command, prerequisite script, checksum generation and warning labels included. |
| F4 — provenance | `3719742` | `PROVENANCE.md`, `CONTRIBUTING.md`, pull-request template, required-check description and CI files included. |

### Continuation security work completed in this session

| Finding | Commit(s) | Change and evidence |
|---|---|---|
| F5 — TOTP replay and secret storage | `f447caf`, `796065e` | Last accepted TOTP time step stored and atomically consumed in SQLite. TOTP secrets encrypted with AES-GCM using a protected per-install `dataDir/totp.key`. Legacy plaintext secrets migrate on database open. Tests cover encryption, migration, key loss, symlink rejection, persistence and concurrent replay attempts. |
| F6 — MCP proposal safeguards | `ae02e76` | Maximum ten pending proposals, 30-second requester cooldown, fresh owner TOTP required for approval, OTP replay prevention, and explicit acknowledgement when stopping/restarting while players are online or status is unknown. Updated Svelte approval UI source. |
| F7 — MCP log safety | `8db80b3` plus current IPv6 test hardening | `tail_logs` marks server text as untrusted and redacts parseable IPv4/IPv6 addresses. Fixed requester label remains `mcp-ssh`; it is not asserted to be a verified SSH principal. Tests include compressed IPv6 and a clock-like string that must not be redacted. |
| F8 — audit integrity/export | `2b41c00`, `846df61` | New JSONL events use a SHA-256 hash chain; startup validates links and fails closed on malformed/tampered records. `mcpanel audit-head` exports the verified head. Sender, systemd timer/service examples and restricted SSH receiver script included. Legacy log entries are only a hashed prefix anchor, not retroactively authenticated. |
| F9 — mod install safety | `5dc95ad` plus current integration test | Owner-only check; private staging; existing HTTPS host/redirect/size/SHA-512 checks retained; mandatory successful pre-install Restic snapshot; server state rechecked; atomic no-overwrite apply. Local fake Modrinth and fake Restic integration tests prove success records the snapshot and failure does not install a JAR. |
| F10 — sample systemd hardening | `5dc95ad` | Empty capability set, restricted address families, `@system-service` syscall filter, memory cap, personality lock, kernel protections and restrictive umask added to sample panel unit. Syntax validated with placeholder command/path substitutions; actual host policy remains untested. |
| F11 — high-risk console command | Earlier WP4 commit | `whitelist off` requires explicit high-risk confirmation. |

The working-tree-only test/doc hardening after the continuation commits was committed before packaging; the final Git status is clean. See `git log --oneline` inside the ZIP for the complete sequence.

## Commands run and results

Commands were run in this sandbox on the current source tree unless noted. `GOPROXY=off GOFLAGS=-mod=mod` was used for Go builds/tests; Go module metadata has no third-party `require` directives.

### Backend

| Command | Observed result |
|---|---|
| `cd backend && GOPROXY=off GOFLAGS=-mod=mod go vet ./...` | **PASS**, no diagnostics. |
| `cd backend && GOPROXY=off GOFLAGS=-mod=mod go test -timeout=180s ./...` | **PASS**, all packages passed after the latest code/test edits. API took about 16.8 seconds; all remaining packages passed or were cached. |
| `cd backend && GOPROXY=off GOFLAGS=-mod=mod go test -race -count=1 -timeout=180s ./internal/auth ./internal/store` | **PASS**, auth 7.822s, store 1.287s. |
| `cd backend && GOPROXY=off GOFLAGS=-mod=mod go test -race -count=1 -run 'TestModInstallRequiresAndRecordsSafetyBackup\|TestInstallStagedJar' -timeout=90s ./internal/api` | **PASS**, targeted API race tests 7.056s. |
| `cd backend && GOPROXY=off GOFLAGS=-mod=mod go test -race -timeout=300s ./internal/api` | **UNVERIFIED / TIMED OUT** in an earlier attempt after exceeding the sandbox time allowance. No pass is claimed for the full API race suite. |
| `git diff --check` | **PASS**, no whitespace errors. |
| `cat backend/go.mod` | `module mcpanel`, `go 1.22`; no third-party Go requirements. |

### Frontend

| Command / attempt | Observed result |
|---|---|
| `cd frontend && npm ci --no-audit --no-fund` | **BLOCKED** on repeated attempts. A continuation attempt timed out after 180 seconds; npm logs repeatedly reported `EAI_AGAIN` resolving `registry.npmjs.org`. Partial `node_modules` had no Vite binary. |
| `npx eslint .` | **NOT RUN**; required package could not be installed/resolved. |
| `npx vitest run` | **NOT RUN**; required package could not be installed/resolved. |
| `npm audit --omit=dev` | **NOT RUN in this continuation**. The earlier baseline audit reported zero production findings, but this is not a fresh audit result for the current tree. |
| `npm run build` | **NOT RUN**; Vite unavailable because npm install failed. |

The Svelte source changes exist, but the embedded JavaScript bundle in `backend/internal/web/dist/assets/` is still the imported prototype bundle. The embedded `index.html` title and static experimental footer/CSS were updated. The sandbox-built Go binary embeds the old JavaScript. **Rebuilding the frontend is the main packaging blocker.**

### Fabric mod

| Command / inspection | Observed result |
|---|---|
| `./fabric-bridge/build.sh` | **BLOCKED**; exit 127 because Gradle is not installed. |
| `gradle wrapper --gradle-version 8.6` | **NOT RUN**; no Gradle executable. No wrapper was generated. |
| `java -version` | Java 21 is present in the sandbox; Java 17 runtime/build verification was not available. |

Fabric 1.20.1 / Java 17 mod compilation, JAR inspection and an in-game heartbeat remain untested.

### Scripts, audit export and service examples

| Command | Observed result |
|---|---|
| `sh -n scripts/build-from-source.sh` | **PASS**. |
| `sh -n scripts/export-audit-head.sh` | **PASS**. |
| `sh -n scripts/append-audit-head` | **PASS**. |
| `bash -n scripts/compat-smoke.sh` | **PASS**. |
| `bash scripts/compat-smoke.sh` with no EULA variable | **PASS (guard test)**; exited 2 and explicitly refused to start or download Minecraft servers. |
| `scripts/append-audit-head` with valid one-line test record | **PASS**; created a JSONL record with timestamp and 64-character SHA-256 field. |
| `scripts/append-audit-head` with invalid input | **PASS (rejection test)**; invalid record rejected. |
| `systemd-analyze verify` against temporary `.service` copies with `ExecStart` and placeholder `ReadWritePaths` substituted | **PASS (syntax only)**. No actual unit was installed or started; no systemd security score is claimed. |
| `./dist/mcpanel-linux-amd64 audit-head -config <temporary config>` | **PASS**; printed UTC timestamp and 64-character verified hash head and created the test audit log. |

The compatibility harness was **not** run beyond the refusal guard. No external game software, server jars, or EULA acceptance was involved.

### Release build and archive

The latest Linux amd64 binary was built after the final source edits with:

```sh
cd backend
GOPROXY=off GOFLAGS=-mod=mod CGO_ENABLED=1 \
  go build -trimpath -ldflags='-s -w -X main.version=0.x-pre' \
  -o ../dist/mcpanel-linux-amd64 ./cmd/mcpanel
cd ..
./dist/mcpanel-linux-amd64 version
ldd dist/mcpanel-linux-amd64
sha256sum dist/mcpanel-linux-amd64 > SHA256SUMS
sha256sum -c SHA256SUMS
```

Observed: version command printed `0.x-pre`; `ldd` resolved the expected system `libsqlite3.so.0`, libc and libm; the checksum check returned `dist/mcpanel-linux-amd64: OK`. This is a sandbox-built amd64 binary, not an ARM64 deliverable, and it embeds the old frontend JavaScript bundle. `make release` was not completed because its frontend prerequisite is `npm ci && npm run build` and npm downloads failed. `scripts/build-from-source.sh` only prints prerequisites and installs nothing. No ARM64 build was attempted.

The second ZIP was created separately from the earlier `mcpanel-0.x-pre.zip`, includes `.git` history, excludes partial `frontend/node_modules`, and contains no imported stale executable. ZIP integrity and inclusion of `.git/HEAD` were checked after creation.

## Verified / untested / not done matrix

| Status | Area | Exact status |
|---|---|---|
| **Verified in sandbox** | Go source | Vet and all Go tests pass. The full API race detector suite timed out; targeted API race tests and fresh auth/store race suites pass. |
| **Verified in sandbox** | F2/F3 | Separate bridge listener, public mux isolation, trusted proxy parsing, rate-limit and spoofing behavior covered by Go tests. |
| **Verified in sandbox** | F5 | TOTP encryption, legacy migration, key-loss/symlink handling and atomic replay counter covered by tests. |
| **Verified in sandbox** | F6 | Proposal cap, cooldown, fresh MFA and player-risk acknowledgement covered by tests. |
| **Verified in sandbox** | F7 | Untrusted log notice and IPv4/IPv6 redaction covered by tests. |
| **Verified in sandbox** | F8 | Hash chain/tamper tests, audit-head CLI, receiver valid/invalid-input checks, shell syntax. Off-host host/key not provisioned. |
| **Verified in sandbox** | F9 | Fake Modrinth/fake Restic integration tests, failure abort, atomic no-overwrite and path/symlink checks. Not a real external integration. |
| **Partially verified** | F10 | Sample unit syntax parsed with placeholders substituted. No actual host service or `systemd-analyze security` validation. |
| **Verified in sandbox** | WP4 parser fixtures | Synthetic fixtures for Fabric, Quilt, Forge, NeoForge, legacy Forge, Bukkit and Paper metadata; bounded parsing and Core fallback tested. |
| **Verified in sandbox** | Package metadata | Native amd64 source build, version, dynamic SQLite link and checksum. |
| **Untested** | Frontend | Current npm install, lint, Vitest, production audit and Vite build. Embedded JavaScript is stale. |
| **Untested** | Fabric mod | Gradle wrapper/build, JAR inspection and live MC 1.20.1 / Java 17 heartbeat. |
| **Untested** | Compatibility matrix | No Vanilla, Fabric, Paper or Forge/NeoForge server started. |
| **Untested** | System integration | Real systemd/polkit, FIFO console, reverse proxy, SSH forced-command MCP, real Restic backup/restore, real bridge and off-host audit collector. |
| **Untested** | ARM64 | Native build/run on the owner’s Ubuntu Oracle ARM64 host. |
| **Not done by design** | Production contact | No production or real server was touched, no credentials used, and no game server jars downloaded. |

## Remaining items — stated plainly

There are no known F5–F11 implementation gaps remaining in the source tree after this continuation. However, the project is **not complete in the sense of “zero remaining work”** because external verification and the frontend rebuild cannot be truthfully performed in this sandbox. The concrete remaining actions are:

1. On a network-enabled build machine, install frontend dependencies, run ESLint, Vitest and npm audit, build the current Svelte UI, then rebuild the Go binary so the embedded asset bundle matches source.
2. On a Gradle-enabled Java 17 build machine, generate the Gradle wrapper and compile the Fabric bridge; test its JAR on a disposable Fabric 1.20.1 server.
3. On disposable Linux staging, test the real panel/systemd/polkit/FIFO path, Restic backup and UI restore, SSH forced-command MCP, reverse-proxy behavior, bridge heartbeat, and daily off-host audit-head export.
4. Run `scripts/compat-smoke.sh` only after the operator has reviewed and accepted the Minecraft EULA; do not point it at any production instance.
5. Build and run natively on Ubuntu ARM64; confirm dynamic `libsqlite3.so.0` resolution.
6. Complete a fresh full `go test -race ./internal/api ./internal/auth ./internal/store` when a machine with enough time/resources is available.
7. Obtain the independent security review of areas the original reviewer did not inspect (instance lifecycle, world switching, properties writing, Crafty migration, NBT inventory reader, health handler, frontend, and Java mod runtime).

No software artifact can prove host deployment security without those environment-specific exercises. The project should remain an experimental test build until these checks pass and are recorded.

## Exact owner-side test commands

Run only on a separate, disposable test host. Do not use production data, production SSH keys, production Restic repositories, or the production Minecraft service.

### 1. Rebuild the complete frontend and native program

```sh
sudo apt-get update
sudo apt-get install -y golang-go gcc libsqlite3-dev nodejs npm restic curl jq
./scripts/build-from-source.sh              # prints prerequisites; installs nothing
cd frontend
npm ci
npx eslint .
npx vitest run
npm audit --omit=dev
npm run build
cd ..
make release
./dist/mcpanel-linux-$(cd backend && go env GOARCH) version
sha256sum -c SHA256SUMS
ldd ./dist/mcpanel-linux-$(cd backend && go env GOARCH)
```

On the owner's ARM64 Linux host, `make release` builds natively for ARM64. Do not copy the amd64 sandbox executable to ARM64.

### 2. Compile the Fabric 1.20.1 mod

Use a disposable Java 17 build/server environment and a trusted Gradle 8.6 distribution. Generate the wrapper once, then use the wrapper for repeatable builds:

```sh
cd fabric-bridge
gradle wrapper --gradle-version 8.6
./gradlew --no-daemon clean build
jar tf build/libs/mcpanel-fabric-bridge-*.jar
```

Install only into a disposable Fabric 1.20.1 server and verify the server starts on Java 17. Provide `MCPANEL_BRIDGE_TOKEN` (at least 32 random characters), `MCPANEL_SERVER_ID`, and `MCPANEL_BRIDGE_URL=http://127.0.0.1:8081/internal/bridge/v1/heartbeat` through the protected Minecraft service environment. Store the identical token in the panel's `bridgeTokenFile`, mode `0600`. Never commit or print the token.

### 3. Configure disposable systemd and polkit units

Review and replace every path, user, unit, Java command, memory limit and placeholder before installation. Create dedicated unprivileged `mcpanel` and `minecraft` accounts, protected config/data directories and the test server directory. Copy and edit the examples:

```sh
sudo install -o root -g root -m 0644 deploy/mcpanel.service.example /etc/systemd/system/mcpanel.service
sudo install -o root -g root -m 0644 deploy/minecraft-main.service.example /etc/systemd/system/minecraft-main.service
sudo install -o root -g root -m 0644 deploy/minecraft-main.socket.example /etc/systemd/system/minecraft-main.socket
sudo install -o root -g root -m 0644 deploy/50-mcpanel.rules.example /etc/polkit-1/rules.d/50-mcpanel.rules
sudoedit /etc/systemd/system/mcpanel.service
sudoedit /etc/systemd/system/minecraft-main.service
sudoedit /etc/systemd/system/minecraft-main.socket
sudoedit /etc/polkit-1/rules.d/50-mcpanel.rules
sudo systemd-analyze verify /etc/systemd/system/mcpanel.service /etc/systemd/system/minecraft-main.service /etc/systemd/system/minecraft-main.socket
sudo systemd-analyze security mcpanel.service
sudo systemctl daemon-reload
sudo systemctl enable --now minecraft-main.socket
sudo systemctl start minecraft-main.service
sudo systemctl enable --now mcpanel.service
sudo systemctl status mcpanel.service minecraft-main.service --no-pager
sudo -u mcpanel /usr/local/bin/mcpanel doctor -config /etc/mcpanel/config.json
```

The polkit rule must contain only the exact disposable unit (for example `minecraft-main.service`) and only start/stop/restart. No wildcard. Check the distro's polkit rule path and polkit API; restart/reload polkit according to that distro, then confirm the panel account cannot control any other unit. The panel service's `ReadWritePaths` must be narrowed to the data directory and exact required server paths.

### 4. Verify the FIFO console

The example server unit needs `Requires=minecraft-main.socket`, `Sockets=minecraft-main.socket`, `StandardInput=socket`, and suitable journal output after review. The panel config instance must set `commandFifo` to the matching FIFO path.

```sh
sudo systemctl daemon-reload
sudo systemctl restart minecraft-main.socket
sudo systemctl restart minecraft-main.service
sudo test -p /run/minecraft-main.stdin
sudo -u mcpanel sh -c "printf 'list\\n' > /run/minecraft-main.stdin"
sudo journalctl -u minecraft-main.service -n 80 --no-pager
```

Confirm the harmless allowlisted `list` command appears. Verify a disallowed command is rejected by the panel and `whitelist off` requires high-risk confirmation. Use only a disposable server/world.

### 5. Verify Restic backup and restore

Create a new throwaway Restic repository and password file; use restrictive ownership/modes and do not reuse any existing backup repository. Add those paths to the panel config. Back up the TOTP encryption key (`dataDir/totp.key`) along with panel database recovery material in a protected independent backup; without that key encrypted TOTP secrets cannot be recovered.

```sh
sudo -u mcpanel /usr/local/bin/mcpanel restic-init -config /etc/mcpanel/config.json
sudo systemctl stop minecraft-main.service
sudo -u mcpanel /usr/local/bin/mcpanel backup -config /etc/mcpanel/config.json -server main
sudo -u mcpanel restic -r /var/backups/mcpanel --password-file /etc/mcpanel/restic-password snapshots --tag server:main
```

The panel's restore action is an owner-confirmed UI/API operation, not a CLI command. In the disposable UI, select the test snapshot, confirm restore while the service is stopped, verify restored files and ownership, and only then restart the service. Confirm a pre-restore safety snapshot exists. Also test mod installation: force Restic failure and verify no JAR is installed, then allow a real successful pre-install snapshot and verify atomic apply.

### 6. Verify SSH forced-command MCP stdio

Generate a dedicated throwaway SSH key and use a disposable SSH account/key, not the production Claude key. Install the restricted line from `deploy/authorized_keys.example` with the actual command/config path; `.ssh` must be `0700` and `authorized_keys` `0600`. Check sshd logs and ensure the key cannot obtain a shell, PTY, forwarding, or agent access.

```sh
printf '%s\\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"mcpanel-smoke","version":"0.1"}}}' \
  '{"jsonrpc":"2.0","method":"notifications/initialized"}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}' \
  | ssh -T -o BatchMode=yes -o IdentitiesOnly=yes -i "$MCPANEL_TEST_KEY" mcpanel@STAGING_HOST
```

Check that only the intended read tools and `propose_action` are offered and that proposing an operation never executes it before owner approval with fresh TOTP.

### 7. Verify the bridge listener and heartbeat

Keep `bridgeListen` at literal `127.0.0.1:8081`. Test that the main public listener returns 404 for `/internal/`, and that the bridge listener rejects invalid token, wrong protocol, stale timestamps and replay. On the disposable Fabric host, inspect mod/panel logs for successful heartbeat. Do not place the token in shell history or logs. For a manual localhost test on the panel host, construct a one-shot JSON heartbeat with current UTC `sentAt`, the exact configured server ID/version and a token read from the protected file; send it only to `http://127.0.0.1:8081/internal/bridge/v1/heartbeat`.

### 8. Verify off-host audit-head export

Follow [`docs/SECURITY.md`](docs/SECURITY.md#provisioning-the-off-host-audit-head-receiver) to provision a separate collector host, dedicated account/key, pinned `known_hosts`, forced receiver command and append-only log where supported. Install the sender at `/usr/local/libexec/mcpanel-export-audit-head`, configure `/etc/mcpanel/audit-export.env`, install the sample service/timer, and run:

```sh
sudo systemctl daemon-reload
sudo systemctl start mcpanel-audit-export.service
sudo systemctl enable --now mcpanel-audit-export.timer
sudo journalctl -u mcpanel-audit-export.service -n 50 --no-pager
```

Inspect the collector JSONL and verify a deliberately invalid record is rejected. The remote host key must remain pinned; do not disable SSH host-key checking.

### 9. Run compatibility smoke tests

Only after reviewing and personally accepting the Minecraft EULA, run as an unprivileged user on a disposable machine with the listed Java runtimes and tools installed:

```sh
ACCEPT_MOJANG_EULA=YES KEEP_SMOKE=1 scripts/compat-smoke.sh
```

This downloads server artifacts at test time and starts disposable Vanilla (older and current), Fabric 1.20.1, current Paper and best-effort Forge targets in a temporary tree. Do not set `ACCEPT_MOJANG_EULA=YES` unless the operator has actually accepted the EULA. Inspect the retained logs and Restic restore sentinels. In GitHub Actions, set `MC_EULA_ACCEPTED=YES` only after owner EULA acceptance; otherwise the server smoke job is intentionally skipped.

### 10. Final security and architecture sign-off

Run the full `go test -race ./internal/api ./internal/auth ./internal/store` on a sufficiently provisioned host, inspect `systemd-analyze security`, test all authentication and proxy paths, review the audit-chain collector, and obtain an independent review of the original unreviewed areas listed above. Record each result and keep the system restricted to test servers until those validations pass.

---

## Addendum (2026-12-20): frontend rebuild and re-verification

npm registry access worked in this later session, which removed the main blocker listed above. Everything below was run and observed.

| Command | Result |
|---|---|
| `cd frontend && npm ci` | PASS |
| `npx eslint .` | Initially **FAIL**: 1 error (redundant `role="contentinfo"` on the footer in `App.svelte`). Fixed. Now PASS. |
| `npx vitest run` | Initially **FAIL**: 2 tests in `Servers.test.js` still looked for the old "Minecraft version (for..." label, which the UI had deliberately changed when the version became optional. Tests updated and one added (create a server with no version). Now **31/31 PASS**. |
| `npm audit --omit=dev` | PASS, 0 vulnerabilities |
| `npm run build` | PASS. Embedded bundle in `backend/internal/web/dist/` now matches source. |
| `go vet ./...` | PASS |
| `go test ./...` | PASS, all packages |
| `go test -race -count=1 ./internal/auth ./internal/store ./internal/api` | **PASS**, including the full API suite (231s), which previously timed out |
| Native amd64 rebuild with the new bundle, `version` | `0.x-pre`; served bundle contains the experimental footer |
| Dev-mode run, HTTP probes | Strict CSP header present; `/internal/...` on the main listener returns 404 even with a token; bridge listener returns 404 for everything except its own route; unauthenticated `/api/instances` returns 401 |

Not re-verified: the bridge's bad-token response in a live run (dev mode has no bridge token, so it answered 503; the Go tests cover bad token, replay and protocol version). Real login and CSRF flow were not exercised over HTTP, only by Go tests.

Still blocked in this sandbox: the Fabric mod build (Gradle distribution and Fabric Maven are not reachable here), Java 17 build, real systemd/polkit/FIFO/restic/SSH/reverse proxy, compatibility smoke tests, and ARM64. Those remain **untested** exactly as listed above.
