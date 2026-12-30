# Security model and trust boundaries

## Authentication and authorization

- Passwords are PBKDF2-HMAC-SHA256 hashes with 600,000 iterations and random 16-byte salts; password verification rejects malformed encodings and checks fixed salt/key lengths.
- TOTP support uses RFC 6238. The `set-owner` command creates an enabled TOTP secret and prints its provisioning URI once. The last accepted 30-second counter is stored in SQLite and atomically consumed, preventing code reuse across requests and restarts. TOTP secrets are AES-GCM encrypted at rest with a per-install 32-byte key in `dataDir/totp.key` (mode `0600`); back up this key separately with the database. Losing it makes encrypted TOTP secrets unrecoverable and startup fails closed. A user imported from a legacy store may have TOTP disabled; review accounts and enable MFA before use.
- Session cookies are `HttpOnly`, `SameSite=Strict`, and `Secure` when configured for production. Opaque token hashes are stored in SQLite; session idle expiry is 30 minutes and absolute expiry is 12 hours. CSRF token data is stored in the private `0600` SQLite DB.
- Authenticated requests re-read the current user role. Updating a user revokes that user's sessions. Sensitive POST/PATCH/DELETE requests require a CSRF token and same-origin validation.
- Login throttling is per account (5 failures / 5 minutes) and per derived client IP (40 failures / 5 minutes), with a bounded in-memory limiter. Forwarding headers are ignored unless the immediate peer matches a configured `trustedProxies` CIDR; then the right-most non-trusted address is selected. Malformed forwarded chains are rejected. Audit entries include only the derived address, never the raw header. The limiter resets on process restart and does not replace edge rate limiting.
- Every privileged route enforces the role on the backend. Hiding controls in Svelte is not the security boundary.

## Secrets and local data

The application data directory is `0700`; the SQLite DB, audit JSONL file and TOTP encryption key are `0600`. Restic and bridge secrets are stored in protected regular files and are rejected if symlinks or overly broad permissions are detected. Keep `totp.key` in the same protected backup set as `panel.db`, but store an independent encrypted/off-host recovery copy. Never include runtime files in source archives or Git.

SQLite stores users, session state, managed-server settings, proposal state, server metadata and a local Restic snapshot index. The audit log is append-only JSONL with a SHA-256 hash chain (`prevHash` / `hash`) and is also best-effort mirrored into SQLite. Startup verifies the chain and fails closed on corruption. Pre-upgrade legacy lines are anchored as a hashed prefix when the first new chained event is appended; that does not retroactively prove the integrity of old lines. The JSONL + DB dual write is not a distributed atomic transaction.

## Process management

The panel calls fixed `systemctl` arguments for validated `.service` names and only start/stop/restart actions. Polkit must allow only exact approved units. systemd owns the JVM. No shell input is exposed. RCON: the panel turns it on for managed servers to read TPS, players and inventories, and connects only to 127.0.0.1. Minecraft itself may listen on every network interface, so the RCON port (game port + 10000 when the panel sets it) must stay blocked by the firewall. Console commands are written to a nonblocking FIFO. The owner may send any single-line command after confirming it; other roles are limited to fixed patterns; symlink FIFOs are rejected.

## Filesystem controls

- Relative server paths are confined under each configured root by `SafeJoin`.
- Server properties use a same-directory unique temporary file, fsync and atomic rename; symlink/special destinations are rejected.
- Mod downloads are limited to the Modrinth CDN (or a test-only explicit host), bounded by size, SHA-512 verified, and installed with a no-overwrite atomic link.
- Mod removal only targets validated JAR names discovered in the server's `mods` directory.
- Crafty staging rejects symlink/special entries and refuses an existing destination.
- Restic restores into a temporary same-filesystem directory, rejects symlinks/special entries, and swaps only after verification.
- The panel serializes its power/file operations in one process. It cannot prevent out-of-band host edits or coordinate multiple panel instances.

## Network and browser controls

The example bind address is loopback. Put browser-facing access behind a trusted HTTPS reverse proxy. Production configs require secure cookies. The app sets CSP, frame, MIME-sniffing, referrer and no-store headers. It does not trust arbitrary forwarded headers for origin or client-IP identity.

The bridge receiver has a separate listener (`bridgeListen`, default `127.0.0.1:8081`) and config validation refuses non-loopback binds. The bridge route is absent from the public mux; browser reverse proxies cannot reach it by forwarding a path. Remote telemetry requires a separately managed SSH tunnel terminating at the panel host loopback. `trustedProxies` applies only to login client-IP derivation; it does not enable proxy access to the bridge. MCP uses SSH forced-command stdio and exposes no network listener.

## Known security boundaries

- A single-process mutex is not a host-wide lock; external operators or a second panel process can race a file operation.
- Audit DB/JSONL writes are best effort, not atomic together; monitor disk-full/permission errors. New JSONL entries are hash-chained; export the verified chain head off-host with the `audit-head` command and the optional timer example.
- The MCP requester identity is currently the static label `mcp-ssh`, not a verified SSH-key identity.
- Restic restore run as `mcpanel` may not preserve the Minecraft service account's ownership/ACLs. Verify before restart.
- The Java Fabric mod has not been built or audited by a real server launch here.
- The sample polkit and service files must be reviewed and tested on a disposable Linux staging host before use.

## Proxy identity and bridge isolation

Configure `trustedProxies` only with CIDRs for immediate reverse-proxy peers that you control. The proxy must sanitize its forwarding chain; untrusted peers' `X-Forwarded-For` headers are ignored. For trusted peers, the application parses every forwarded address and chooses the right-most address not in a trusted CIDR. Invalid chains are rejected. The audit log stores only the derived IP, not the raw header. The account lockout is five failures per five minutes; the derived-IP limiter is forty failures per five minutes to reduce collateral lockout behind shared proxies.

The bridge listener is a separate server bound to a literal loopback IP (default `127.0.0.1:8081`). The browser-facing mux returns 404 for `/internal/`; the bridge path is not mounted on that listener. Do not configure a public reverse-proxy location for the bridge and do not bind it to a LAN/public address. Cross-host use requires a separately reviewed SSH tunnel terminating at panel-host loopback.

## Console and profile trust

Profiles are hints for read-only recognition and a constrained command policy, not a trust verdict on server JARs or mods. The allowlist uses anchored expressions and rejects control characters. `whitelist off` is high-risk and requires explicit confirmation. Metadata JARs are never extracted or executed and are read under size, entry-count, and path limits. Unknown installations use Core behavior with an explicit detection-confidence note; inventory formats not explicitly supported return an unsupported response.

## Review and release provenance

The imported prototype had no Git history and its original binary did not reproduce from source. See `outdated/u116-cleanup/PROVENANCE.md` for the boundaries of the independent review and the source-origin limitations. All future changes must enter through a PR with one integrator and the checks in [`CONTRIBUTING.md`](../CONTRIBUTING.md). This pre-release is not a production security approval.


## Audit-chain export

Each new JSONL record contains `prevHash` and `hash`. On startup, the panel verifies every chain link and fails closed if a record is malformed, missing a link, or has a mismatched digest. `mcpanel audit-head -config /etc/mcpanel/config.json` verifies the local log and prints its current SHA-256 head. See `deploy/mcpanel-audit-export.service.example`, `deploy/mcpanel-audit-export.timer.example`, and `scripts/export-audit-head.sh` for daily SSH export. The collector key should be restricted server-side to the included `scripts/append-audit-head` command, exposed as `append-mcpanel-audit-head`; it accepts exactly one record on stdin and appends it to off-host storage. Pin the collector host key in the panel account's `known_hosts`; do not disable host-key checking.

## Mod installation safety

The mod/plugin install route is owner-only even if an authorization policy is changed accidentally. It only operates while the target service is confirmed stopped and uses the detected loader/game version. The download first lands in a private `0700` staging directory under the panel data directory. Existing HTTPS host/redirect allowlisting, download-size limits and SHA-512 verification remain mandatory. Before applying a JAR, the panel requires a successful Restic snapshot tagged `pre-mod-install`; if Restic is not configured or the backup fails, nothing is installed. The staged JAR is copied into a synced temporary file in the target directory and published without overwriting an existing filename. Dependencies are disclosed for owner review; they are not silently installed. A safety snapshot is intentionally outside normal retention and must be removed manually only after the owner has verified the update.

## systemd service hardening

The example unit now sets an empty capability bounding set, limits address families to the families required by the panel, applies the `@system-service` syscall filter, caps memory, locks the personality, protects kernel tunables/modules/control groups, and uses `UMask=0077`. These options are examples, not proof of compatibility with every distribution/systemd version. Validate `systemd-analyze security` and exercise login, bridge, Restic, Modrinth and systemd unit control on a disposable host before adoption.

### Provisioning the off-host audit-head receiver

On the panel host, install the sender and provision an environment file readable by the `mcpanel` service account (for example root:`mcpanel`, mode `0640`) containing `MCPANEL_AUDIT_COLLECTOR=user@collector.example` and `MCPANEL_AUDIT_SSH_KEY=/var/lib/mcpanel/audit-export/id_ed25519`. Install the sender at the path used by the sample unit:

```sh
sudo install -o root -g root -m 0755 scripts/export-audit-head.sh /usr/local/libexec/mcpanel-export-audit-head
```

On a separate collector host, provision a dedicated SSH account and install the receiver as a root-owned executable. Example (review paths and account policy first):

```sh
sudo useradd --create-home --shell /bin/sh mcpanel-audit
sudo install -d -o mcpanel-audit -g mcpanel-audit -m 0700 /var/lib/mcpanel-audit
sudo install -o root -g root -m 0755 scripts/append-audit-head /usr/local/libexec/append-mcpanel-audit-head
sudo install -d -o mcpanel-audit -g mcpanel-audit -m 0700 /home/mcpanel-audit/.ssh
sudo install -o mcpanel-audit -g mcpanel-audit -m 0600 /dev/null /home/mcpanel-audit/.ssh/authorized_keys
```

Add only the dedicated panel public key to `authorized_keys`, using a line like `restrict,command="/usr/local/libexec/append-mcpanel-audit-head" ssh-ed25519 AAAA... mcpanel-audit-export`. The sender invokes the fixed command `append-mcpanel-audit-head`; the receiver checks `SSH_ORIGINAL_COMMAND`, accepts exactly one UTC timestamp/SHA-256 line, and appends a JSONL record. After the first record exists, the collector administrator can apply filesystem append-only protection where supported (`sudo chattr +a /var/lib/mcpanel-audit/heads.jsonl`). Verify that the chosen filesystem honors this attribute and include the collector log in an independent backup. Protect the key and collector account as carefully as the panel's own credentials. This setup was not run against a real second host in this sandbox.

Install and enable the panel-side timer only after pinning the collector host key and testing one manual export:

```sh
sudo install -o root -g root -m 0644 deploy/mcpanel-audit-export.service.example /etc/systemd/system/mcpanel-audit-export.service
sudo install -o root -g root -m 0644 deploy/mcpanel-audit-export.timer.example /etc/systemd/system/mcpanel-audit-export.timer
sudo systemctl daemon-reload
sudo systemctl start mcpanel-audit-export.service
sudo systemctl enable --now mcpanel-audit-export.timer
sudo journalctl -u mcpanel-audit-export.service --no-pager -n 50
```
