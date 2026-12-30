# Code review: `mcpanel` prototype (archive `mcpanel-final (2).zip`)

**Reviewer:** Claude (design lead) · **Date:** 2026-12-20 · **Type:** design and security review against `docs/01`–`08`
**Scope of the archive:** Go backend (~7,900 lines, 1,700 of them tests), Svelte frontend (~1,000 lines), a 136-line Fabric mod, deployment examples and 12 docs. 114 files. No Git history.

## 1. Verdict

**Approved as a prototype baseline** for (a) importing into the repository through a pull request and (b) trials on a **separate test instance**.
**Not approved** for the production VM, for exposure to the internet, or as a release. Four items must be fixed first (§3). Nothing in this review authorizes touching the production server.

The coder's own status documents are honest and consistent with what I found. The one thing they missed is the Fabric version mismatch (F1).

## 2. What I verified myself

| Claim | My check | Result |
|---|---|---|
| Backend vet, tests, race | Installed Go 1.22 and the system SQLite headers; ran `go vet ./...`, `go test ./...`, and `-race` on `api`, `auth`, `store` | **Confirmed.** All pass |
| Frontend lint, 30 tests, production audit | `npm ci`, `vitest`, `eslint`, `npm audit --omit=dev` | **Confirmed.** 30/30, lint clean, 0 production findings |
| Only the standard library on the Go side | `go.mod` | **Confirmed.** No third-party Go modules (SQLite is the system library through cgo) |
| No secrets or personal data | Pattern scan of the whole project | **Clean** (one test-only documentation IP) |
| No telemetry | Hosts baked into the shipped binary | Only `api.modrinth.com` and `cdn.modrinth.com` |
| Shipped binary equals source | Rebuilt from source | **Not reproducible** (8.5 MB vs 9.6 MB). Treat the shipped binary as untrusted and rebuild on the target |

## 3. Must fix before any deployment

| # | Finding | Why it matters | Fix |
|---|---|---|---|
| **F1** | **The Fabric mod targets Minecraft 1.21.1, Java 21, Loader ≥ 0.16, Fabric API 0.116.x.** The server is **Fabric 1.20.1 on Java 17.** (`gradle.properties`, `fabric.mod.json`.) The mod was also never compiled | It would refuse to load on the real server, and no bridge feature can work | Retarget to 1.20.1 (matching Yarn mappings and Fabric API for 1.20.1, Java 17), add the Gradle wrapper, compile, and test on a test instance |
| **F2** | **The bridge endpoint's "loopback only" check can be bypassed behind the reverse proxy.** The code checks `RemoteAddr`; behind Nginx every outside request arrives from 127.0.0.1. Only the bearer token then protects `/internal/bridge/v1/heartbeat`, and the docs imply the loopback rule protects it | An attacker who reaches the site can reach an internal route | Serve `/internal/` on a **separate loopback-only listener**, or block it at the proxy; add a test that simulates a proxy; correct the docs |
| **F3** | **Login lockout is keyed by `RemoteAddr`.** Behind a proxy every client shares one address. Five failed attempts from anyone lock the shared key for five minutes, for everyone, including the owner | Trivial denial of login | Add a **trusted-proxy mode** that reads `X-Forwarded-For` only from configured proxies (never from arbitrary clients), and cap the lockout per account instead of a global address |
| **F4** | **Provenance.** The archive had no history and the binary does not rebuild identically | Unknown origin for security-critical code | Import through a PR with full history from now on; review the unreviewed files (§6); rebuild on the target machine |

## 4. Security improvements (fix before M2, in this order)

| # | Finding | Recommendation |
|---|---|---|
| F5 | **TOTP has no replay protection** (a code works for about 90 seconds and can be reused); the TOTP secret is **stored in plaintext** in the database (file mode 0600) | Store the last used time step and refuse reuse; encrypt the secret with a key from a systemd credential |
| F6 | **Approving a stop or restart proposal has no re-verification and no players-online warning;** proposals have no cap | Require a fresh TOTP on approval; show who is online before the click; cap pending proposals and add a cooldown |
| F7 | **MCP read tools return raw data.** `tail_logs` can include player IPs and chat, and nothing marks the output as untrusted. The requester is a fixed label (`mcp-ssh`) | Redact IPs and secrets; wrap log output as untrusted data; label requesters by key comment |
| F8 | **The audit log is plain append-only JSONL.** The design called for a hash chain and off-box export | Add a hash chain and a periodic chain-head export |
| F9 | **Mod install has no quarantine, snapshot or dependency handling.** It is gated by the `operate` permission, which is fine while the owner is the only user, but a mod is code | Before any second role exists, move install behind the owner-only tier; add a pre-install snapshot and a staged apply |
| F10 | **The sample systemd unit is lightly hardened,** and the MCP forced command runs as the same Unix user as the web panel | Add the full set (empty capability set, address-family and syscall filters, memory cap, kernel protections, strict umask); consider a separate account for the MCP command; check that shell start-up files print nothing (it would corrupt the stdio stream) |
| F11 | `whitelist off` is not marked high-risk | Mark it high; it opens the server to everyone |

## 5. Deviations from the approved design (record each as an ADR)

| # | Deviation | Assessment |
|---|---|---|
| D1 | **cgo with the system `libsqlite3`**, not a pure-Go static binary (ADR-001/003). The binary needs `libsqlite3.so.0`; ARM64 needs a native build or a cross compiler | Acceptable. Build natively on the ARM VM (Go and a C compiler are installable there). The system library receives distribution security updates. The SQLite wrapper frees its C strings, uses bound parameters, and has no string-built SQL |
| D2 | **PBKDF2-HMAC-SHA256, 600,000 iterations,** not Argon2id | Acceptable (meets common guidance) because it needs no external module. Add known-answer test vectors for the hand-written PBKDF2; Go 1.24 offers one in the standard library |
| D3 | **Backups run only when the server is stopped** (no `save-off` flush path, because the bridge does not exist yet) | Acceptable interim. A timer-driven backup means downtime; say so plainly in the docs |
| D4 | **Console input through a systemd FIFO** | Matches the spike I proposed. Needs a real test on a test instance |
| D5 | **Only two roles: owner and viewer** | Fine for the first phase. Moderators and the role builder remain |
| D6 | The CSP allows images from the Modrinth CDN | Minor privacy point: the browser contacts Modrinth. Acceptable, document it |

## 6. What is well built (keep)

- **Console allowlist:** anchored patterns, control characters rejected, deny-by-default. This is better than I expected.
- **Process execution:** only three call sites (`restic`, `systemctl` twice), fixed arguments with `--` before the unit name, and ambient `RESTIC_*` environment stripped.
- **Polkit example:** scoped to a named unit and the verbs start, stop and restart.
- **Proposals:** atomic state machine (pending → executing → approved or failed), 15-minute expiry, an operation allowlist, state re-check before acting, and replay protection.
- **MCP stdio:** no network port, read-only tools plus a propose-only tool, SSH forced command with `restrict`. This is the private route I recommended.
- **Mod downloads:** HTTPS host allowlist, redirect checks, SHA-512 verification, size limit, atomic install, strict filename pattern, and server-stopped requirement.
- **Web security:** strict CSP with no inline script, CSRF token plus origin check, sessions stored as hashes (30-minute idle and 12-hour absolute), secure cookies required outside dev mode, constant-time comparisons, dummy password verification for unknown users, and `DisallowUnknownFields` JSON parsing.
- **Files and parsing:** database 0600 in a 0700 directory, audit log 0600 with `O_NOFOLLOW`, NBT depth and size limits, restore requires a stopped server and a confirmation and checks snapshot ownership.

## 7. What I did not review

Instance create/update/delete (`fleet.go`) beyond path checks, world switching, properties writing, the Crafty migration code, the NBT-to-inventory code beyond limits, the health handler, the Svelte components, the documentation beyond the status, limits and security files, and the runtime behavior of the Java mod (it does not compile for our version). A full review of those is still needed before production.

## 8. Recommended next steps

1. Import the code into a branch through a PR (with history from now on), as a draft. Do not merge to `main` as a release.
2. Fix F1–F4. Rebuild on a test machine, not from the shipped binary.
3. Run a **test instance** end to end: systemd unit, polkit rule, FIFO console, backup and restore, SSH forced-command MCP, bridge heartbeat.
4. Then F5–F11 and the ADRs for D1–D6.
5. Keep issue #2 (the read-only audit) as the gate for anything on the production VM.
