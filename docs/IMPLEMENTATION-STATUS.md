# Implementation status

This describes the current `0.x-pre` source tree, not production certification. The original import had no Git history. See `outdated/u116-cleanup/PROVENANCE.md`, [`REPORT.md`](../REPORT.md), and [`LIMITATIONS.md`](LIMITATIONS.md) for review boundaries and exact test results.

| Area | Current status | Evidence / remaining work |
|---|---|---|
| Go backend | **PASS: vet and tests** | `go vet ./...` and `go test ./...` pass under Go 1.23.2. Linux amd64 binary rebuilt; `version`, `ldd`, and SHA-256 verified. |
| F2 bridge isolation | **Unit-tested** | Separate listener, literal loopback validation, route absent from public mux, token/freshness/replay/protocol tests. Real network/reverse-proxy deployment remains untested. |
| F3 trusted proxies | **Unit-tested** | Trusted CIDR derivation, malformed forwarding rejection, untrusted-header ignore, account/IP rate limits and audit address redaction. |
| F5 TOTP | **Implemented and tested** | AES-GCM encryption at rest; legacy plaintext migration; fail-closed key-loss behavior; atomic replay counter; concurrent replay test. Backup/restore of the key needs host validation. |
| F6 MCP proposals | **Implemented and tested** | 10 pending cap, 30-second requester cooldown, fresh owner TOTP for approvals, atomic decision transitions, online/unknown-player acknowledgement. Live user workflow untested. |
| F7 MCP log safety | **Implemented and tested** | Counts by log level and event type only; no log text, player names or positions. |
| F8 audit integrity | **Implemented and tested** | SHA-256 JSONL hash chain, startup verification, tamper tests, CLI head export, SSH sender and restricted remote receiver scripts with systemd timer examples. Real off-host collector is not provisioned. |
| F9 mod install | **Implemented and fixture-tested** | Owner-only, private staging, SHA-512-verified Modrinth file, mandatory pre-install Restic backup, no-overwrite atomic apply, backup failure abort test. Live Modrinth/Restic still untested. |
| F10 systemd hardening | **Unit-file syntax checked** | Capability, address family, syscall, memory, personality, kernel and umask directives added. Actual systemd service and `systemd-analyze security` require staging host. |
| F11 console risk | **Implemented and tested** | `whitelist off` requires explicit high-risk confirmation. |
| Profiles and parsers | **Fixture-tested** | Versioned embedded profile data; bounded parsing for Fabric, Quilt, Forge, NeoForge, legacy Forge, Bukkit and Paper plugin metadata; Core fallback. No profile is marked `verified` without real server evidence. |
| Fabric mod | **Configured, uncompiled** | Minecraft 1.20.1 / Java 17 metadata and loopback endpoint are configured. Gradle is unavailable here; no wrapper or JAR was built. |
| Frontend source | **Changed; build/lint/tests unverified** | `npm ci` timed out with registry `EAI_AGAIN`; Vite is absent from partial `node_modules`. The embedded JavaScript remains the imported bundle; only the embedded HTML title/static footer/CSS are updated. Rebuild before using the changed UI. |
| Production npm audit | **Not rerun in continuation** | Earlier archive's check reported zero production findings; this continuation could not complete `npm ci` and did not verify a fresh audit result. |
| Race detector | **Partial** | `-race` passed for `internal/auth` and `internal/store`. Targeted race tests for the new staged mod install passed. Full `internal/api` race run exceeded the sandbox timeout. |
| Compatibility smoke | **Authored; not run** | Bash syntax and EULA refusal guard pass. No Mojang/Fabric/Paper/Forge JAR was downloaded or started. |
| Host integration | **Untested** | No real systemd, polkit, reverse proxy, FIFO socket, SSH forced command, Restic repository, Fabric heartbeat or MCP client session was exercised. |
| ARM64 | **Untested** | No ARM64 build or run was possible. Native build on the Ubuntu ARM64 host is required. |

The only item not completed as a sandbox code/build task is the frontend bundle refresh, blocked by npm registry DNS. Live host, ARM64 and Minecraft validations remain required before any deployment claim. See the continuation `REPORT.md` for the explicit command-by-command checklist.
