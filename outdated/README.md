# Minecraft Control Panel — 0.x-pre

> **Experimental. For test servers only.** This is a pre-release build, not approved for production deployment.

A self-hosted, version-agnostic control panel for Minecraft Java servers, built as a Go HTTP server with an embedded Svelte frontend, SQLite application state, systemd-managed Minecraft processes, Restic snapshots, an optional read-only Fabric telemetry bridge, private SSH-stdio MCP tools, and a staged Crafty copy workflow. It has no terminal, root file editor, or in-panel AI chat.

**This completion archive is a source-and-test deliverable, not a production-ready installation.** Read the verification report and limitations before configuring a real host. No live Minecraft or Crafty installation was accessed during this work.

## What is available

- **Go backend:** single executable; embedded frontend assets under `backend/internal/web/dist`. SQLite uses the host's `libsqlite3` through cgo, so the binary requires the SQLite runtime library. There are no third-party Go modules.
- **Authentication:** PBKDF2-HMAC-SHA256 passwords, TOTP support, opaque session cookie with token-hash persistence, 30-minute idle and 12-hour absolute expiry, CSRF and same-origin checks, owner/viewer roles, current-role checks, session revocation on account update, and bounded login throttling.
- **Server controls:** systemd owns the actual processes. The panel can request start, stop, restart and status for only configured unit names. There is no free-form shell, arbitrary executable, or unrestricted process API. RCON: the panel turns it on for managed servers to read TPS, players and inventories, and connects only to 127.0.0.1. Minecraft itself may listen on every network interface, so the RCON port (game port + 10000 when the panel sets it) must stay blocked by the firewall. The owner may send any single-line console command after confirming it; other roles are limited to the allowlist.
- **Version-agnostic core:** systemd process control, stdin console through an explicitly configured FIFO, logs, properties, files, backups, metrics, accounts and MCP. Aware profiles add loader/plugin metadata and log parsing when recognized; unknown servers remain on the Core tier. Optional bridge telemetry is never required.
- **Backups:** Restic CLI integration. The server must be stopped for backup/restore. The panel creates a safety snapshot before restore. The Restic repository and password file must be configured; the password file is private and never returned to the UI.
- **Optional bridge:** the Fabric 1.20.1 / Java 17 mod sends authenticated, versioned, read-only telemetry to a dedicated loopback listener. The Java mod has not been compiled in this environment.
- **MCP:** SSH forced-command + stdio transport; no HTTP MCP endpoint. Read-only tools are available and `propose_action` creates an expiring proposal only. An authenticated owner must explicitly approve it in the panel before a fixed start/stop/restart action is sent to systemd.
- **Crafty:** dry-run discovery and non-destructive copy from a separately prepared staging copy. It is not a complete Crafty metadata/systemd migration.

## Release and version

The binary reports `0.x-pre` with `mcpanel version`. `make release` rebuilds the frontend and creates a Linux binary for the build host architecture plus `SHA256SUMS`. Rebuild natively on the target host; for the owner’s ARM64 machine, run `make release` there rather than relying on cross-compilation. `scripts/build-from-source.sh` prints prerequisites and installs nothing.

## Quick start: development only

Requirements: Go 1.22+, a C toolchain, SQLite development headers/library, Node 20+, and npm.

```sh
cd frontend
npm ci
npm run build
cd ../backend
go test ./...
go build -o ../mcpanel ./cmd/mcpanel
cd ..
./mcpanel serve -dev
```

Development mode uses simulated services and prints a one-time development password. It must never be used against a production server.

## Production preparation

1. Read [installation](docs/INSTALLATION.md), [configuration](docs/CONFIGURATION.md), [security](docs/SECURITY.md), and [systemd](docs/SYSTEMD.md).
2. Review `deploy/config.example.json`; replace all placeholders and create a protected data directory, Restic password file, and bridge token file if those features are desired.
3. Create an unprivileged panel account and grant it only the filesystem access it needs. Use the exact-unit polkit example; never use a wildcard for all Minecraft units.
4. Build from source with `make release`; it rebuilds the frontend before the Go binary. The binary dynamically links system `libsqlite3`.
5. Run `mcpanel set-owner -config /etc/mcpanel/config.json -user OWNER_NAME` and store the displayed TOTP secret securely. It reads the password from stdin.
6. Initialize a new Restic repository explicitly with `mcpanel restic-init -config /etc/mcpanel/config.json` after validating the repository path and password file.
7. Optional scheduled backups: install `deploy/mcpanel-backup@.service.example` and `.timer.example` (see docs/RESTIC.md). `mcpanel backup -config FILE -server ID` refuses unless the service is confirmed stopped.
8. Test the full process on a disposable staging host before using any production server. Do not run migration or restore against production as an experiment.

## Verification

See top-level [REPORT.md](REPORT.md) for the exact checks run in this sandbox, what remains untested, and the staging-host acceptance checklist. Do not deploy this pre-release on a production server.

## Documentation

- [Compatibility profiles and support tiers](docs/COMPATIBILITY.md)
- [Installation and deployment](docs/INSTALLATION.md)
- [Configuration reference](docs/CONFIGURATION.md)
- [SQLite schema and migrations](docs/SQLITE-MIGRATIONS.md)
- [systemd and permissions](docs/SYSTEMD.md)
- [Restic backup and restore](docs/RESTIC.md)
- [Fabric bridge protocol](docs/FABRIC-BRIDGE.md)
- [MCP security and approvals](docs/MCP-SECURITY.md)
- [Crafty staging workflow and rollback](docs/CRAFTY-MIGRATION.md)
- [Security model](docs/SECURITY.md)
- [Provenance and review boundaries](PROVENANCE.md)
- [Contribution and required checks](CONTRIBUTING.md)
- [Current session verification report](REPORT.md)
- [Legacy test-report pointer](docs/TEST-REPORT.md)
- [Known limitations](docs/LIMITATIONS.md)
- [Implementation status](docs/IMPLEMENTATION-STATUS.md)
