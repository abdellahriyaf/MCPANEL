# Installation and deployment

## Runtime/build requirements

- Linux with systemd for non-development server control.
- Go 1.22 or newer.
- A C compiler and SQLite development headers for building the cgo SQLite backend.
- The SQLite shared runtime library on the target host. The produced Go executable is a single application binary but dynamically links `libsqlite3`; it is not a fully static, dependency-free binary.
- Node.js 20+ and npm to rebuild the Svelte frontend.
- Restic installed on the host when backup features are enabled.
- Java 17 and Gradle 8.6 or newer to build the Fabric bridge.

## Build

From the repository root:

```sh
make build
```

This installs frontend dependencies from `frontend/package-lock.json`, builds Vite assets, and builds `backend/cmd/mcpanel`. `backend/internal/web` embeds `backend/internal/web/dist`; building only Go does not rebuild Svelte assets. For a native Linux release (amd64 on this build host; ARM64 when built on an ARM64 host):

```sh
make release
./dist/mcpanel-linux-$(go env GOARCH) version
sha256sum -c SHA256SUMS
```

The release target rebuilds the frontend, compiles with cgo against the host SQLite library, and writes a checksum. `scripts/build-from-source.sh` prints prerequisites without installing anything. `make release-arm64` is a cross-build option only when an ARM64 C toolchain and ARM64 SQLite development library are available; native ARM64 builds are preferred.

Cross-compiling a cgo application for ARM64 requires an appropriate ARM64 C compiler and SQLite development library/toolchain. Do not use a `CGO_ENABLED=0` build as a production substitute: the no-cgo SQLite stub intentionally returns an unsupported error.

## First-time setup

1. Copy `deploy/config.example.json` to `/etc/mcpanel/config.json` and make it readable only by the panel service account.
2. Replace the contact placeholder in `userAgent`; set all filesystem paths to clean absolute paths. The configured `instancesRoot` must not contain existing data that you do not intend to manage.
3. Create `/var/lib/mcpanel` and ensure the panel service account owns it. On first startup the application creates `panel.db` with mode `0600` and its directory with mode `0700`.
4. Create a Restic password file if using backups. The file must be a regular non-symlink file with permissions `0600` or stricter. Use a secure secret-management method; do not commit it.
5. Create a bridge token file if using Fabric live telemetry. It must also be regular and mode `0600` or stricter. Set the same random token in the Fabric server process environment.
6. Create the Minecraft systemd units and exact polkit rules as described in [SYSTEMD.md](SYSTEMD.md). The panel never creates or adopts production units automatically.
7. Set the initial owner:

   ```sh
   mcpanel set-owner -config /etc/mcpanel/config.json -user OWNER_NAME
   ```

   Enter a password of at least 12 characters when prompted, then add the one-time TOTP secret to an authenticator. Protect the secret; it is displayed once.
8. Initialize a new Restic repository only after confirming the configured repository is the intended empty repository:

   ```sh
   mcpanel restic-init -config /etc/mcpanel/config.json
   ```

   The command does not create a snapshot or prune anything. Restic refuses to initialize an already initialized repository.
9. Start the app using the example service after reviewing `ReadWritePaths`, environment, account, and polkit permissions. Bind the app to loopback and use a trusted TLS reverse proxy for browser access.
10. Run `mcpanel doctor -config /etc/mcpanel/config.json` only on a disposable staging host first. It is a read-only host diagnostic, but it executes systemctl/polkit checks and was deliberately not run in this completion environment.

## Upgrades

Back up the application data directory while the panel is stopped or use SQLite's online backup tooling. Preserve `panel.db`, `panel.db-wal`/`panel.db-shm` if present, the audit JSONL file, config file, and Restic password/token files. SQLite migrations run automatically and transactionally on startup. Keep a separate copy before upgrading; see [SQLITE-MIGRATIONS.md](SQLITE-MIGRATIONS.md).
