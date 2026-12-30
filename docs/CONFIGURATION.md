# Configuration reference

The application loads a strict JSON config file with unknown fields rejected. Environment variables listed below override matching JSON values. Environment variables are intended for deployment automation; secrets remain file-backed.

## JSON fields

| Field | Meaning |
|---|---|
| `listen` | Public browser/API HTTP bind address. Prefer `127.0.0.1:8080`; expose browser traffic only through a trusted TLS reverse proxy. |
| `bridgeListen` | Separate internal heartbeat listener; defaults to `127.0.0.1:8081` and validation refuses non-loopback addresses. It is never registered on the public mux. |
| `trustedProxies` | Optional CIDR list of trusted immediate HTTP proxy peers. Leave empty unless the proxy is controlled and sanitizes `X-Forwarded-For`. |
| `dataDir` | Required clean absolute application data directory. Created/restricted to mode `0700`. |
| `auditLog` | Optional clean absolute path. Defaults to `<dataDir>/audit.log`; the file is mode `0600`. |
| `secureCookies` | Must be `true` in production. Set `false` only in `-dev` mode. |
| `userAgent` | Modrinth-compliant application identity; replace the example contact placeholder. |
| `backupKeep` | Default per-server daily retention count (1–200; default 7). |
| `instancesRoot` | Optional clean absolute directory used for empty panel-created server folders. Empty disables that UI feature. This does not provision a JAR or a systemd unit. |
| `instances` | Config-file server records; each names an exact systemd unit and an absolute server directory. Config-defined servers cannot be edited/deleted through the UI. |
| `resticRepository` | Restic repository path or supported Restic repository URL. Set together with `resticPasswordFile`. |
| `resticPasswordFile` | Clean absolute path to Restic password file; regular, not symlink, mode `0600` or stricter. |
| `resticBinary` | Optional Restic executable or absolute binary path; defaults to `restic` resolved through `PATH`. |
| `resticCacheDir` | Optional clean absolute private cache directory. |
| `resticKeepDaily`, `resticKeepWeekly`, `resticKeepMonthly` | Retention counts. With a repository configured, daily defaults to 7; total retention must keep at least one snapshot. |
| `bridgeTokenFile` | Optional clean absolute path to shared bridge bearer token; file is required to be private. |
| `craftyRoot` | Optional clean absolute root of a separately prepared Crafty staging copy. It must be separate from and non-nested with `instancesRoot`. |

Each instance has: `id` (lowercase letters/digits/dashes, max 32), `name`, `unit` (systemd `.service` name), `dir` (clean absolute path), `logFile` (clean relative path without `..`), optional `mcVersion` and `loader` overrides (auto-detected when omitted; supported loaders include Vanilla, Fabric, Quilt, Forge, NeoForge and Paper-family servers), optional `commandFifo` (clean absolute FIFO path), optional `backupKeep`, and an internal `managed` flag.

## Environment overrides

| Variable | Overrides |
|---|---|
| `MCPANEL_LISTEN` | `listen` |
| `MCPANEL_DATA_DIR` | `dataDir` |
| `MCPANEL_AUDIT_LOG` | `auditLog` |
| `MCPANEL_SECURE_COOKIES` | `secureCookies` (`true`/`false`) |
| `MCPANEL_BACKUP_KEEP` | `backupKeep` |
| `MCPANEL_RESTIC_REPOSITORY` | `resticRepository` |
| `MCPANEL_RESTIC_PASSWORD_FILE` | `resticPasswordFile` |
| `MCPANEL_RESTIC_BINARY` | `resticBinary` |
| `MCPANEL_RESTIC_CACHE_DIR` | `resticCacheDir` |
| `MCPANEL_RESTIC_KEEP_DAILY` | `resticKeepDaily` |
| `MCPANEL_RESTIC_KEEP_WEEKLY` | `resticKeepWeekly` |
| `MCPANEL_RESTIC_KEEP_MONTHLY` | `resticKeepMonthly` |
| `MCPANEL_BRIDGE_TOKEN_FILE` | `bridgeTokenFile` |
| `MCPANEL_CRAFTY_ROOT` | `craftyRoot` |

No `MCPANEL_RESTIC_PASSWORD` variable exists: provide a protected password file. Per-instance arrays and unit definitions remain in JSON.

## Example systemd EnvironmentFile

```ini
MCPANEL_RESTIC_KEEP_DAILY=7
MCPANEL_RESTIC_KEEP_WEEKLY=4
MCPANEL_RESTIC_KEEP_MONTHLY=6
```

Avoid placing secrets directly in unit files or process arguments. Set file permissions and account ownership before starting the panel.


## Trusted reverse proxies

`trustedProxies` is an optional list of CIDRs for the immediate HTTP proxy hops, for example `"10.20.0.0/16"`. Leave it empty unless the browser-facing proxy is under your control and configured to replace or append `X-Forwarded-For` correctly. The application trusts forwarding metadata only when `RemoteAddr` belongs to one of these networks, then walks `X-Forwarded-For` right-to-left and chooses the first address outside all trusted CIDRs. Malformed chains are rejected. Requests from untrusted peers have all forwarding headers ignored. Never include broad networks that contain arbitrary clients.
