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

## Folders the panel may write

The example service makes the whole system read-only for the panel except the folders in `ReadWritePaths`.

Deleted worlds and files are moved to `.mcpanel-trash` **beside** the server folder. So list the folder directly above the server folder, not the server folder itself. For a server in `/srv/minecraft/main`:

```ini
ReadWritePaths=/var/lib/mcpanel /srv/minecraft /var/backups/mcpanel
```

(`/var/backups/mcpanel` is the Restic repository; leave it out if you do not use backups.) Listing `/srv/minecraft/main` and `/srv/minecraft/.mcpanel-trash` separately does not work: systemd treats them as separate mounts, the move fails and nothing is deleted.

The panel's account also needs permission to write in that folder, for example `sudo setfacl -m u:mcpanel:rwx /srv/minecraft`.

**What this opens up.** The panel, or anyone who takes it over, can create, rename and delete things directly in that folder and in anything under it that file permissions allow. That includes renaming or removing the server folder itself and reaching other servers kept there. So:

- give the servers a folder that holds nothing else;
- never list `/`, `/srv`, `/home` or a folder that holds Crafty;
- if your server folder sits directly in one of those, move it into its own subfolder first.

If you set `instancesRoot` (servers created from the panel), list that folder too, if it is a different one.

Check an installed panel with `systemctl show mcpanel -p ReadWritePaths`. After changing the service file run `sudo systemctl daemon-reload && sudo systemctl restart mcpanel`.

## Installing an update

From the new source folder, on the server (replace the number with the one in `RELEASE-NOTES.md`):

```sh
make VERSION=u127 backend
sudo sh scripts/install.sh
```

The script saves the old program and panel data under `/root/mcpanel-backups/`, installs, and checks that the new panel answers and stays up. If any step fails it puts the old panel back. It cannot do that after a power cut or `kill -9`; run the script's safety copy by hand in that case. It needs Update 95 or newer and a running panel. It does not change service files.

To undo the last install:

```sh
sudo sh scripts/rollback.sh                 # old program, keeps current panel data
sudo sh scripts/rollback.sh --restore-data  # old program and the data from before the install
```

Keeping the data (the normal choice) keeps everything the new version wrote; an older program ignores files it does not know. `--restore-data` undoes panel changes made since the install, including account, password and two-step changes (removed accounts work again). Neither touches server folders, worlds, backups or cloud copies.

The safety copies hold account data and cloud keys. They are readable only by root and are never deleted automatically.

Test the scripts without touching the machine: `sh scripts/test-release.sh`.

## Upgrades

Back up the application data directory while the panel is stopped or use SQLite's online backup tooling. Preserve `panel.db`, `panel.db-wal`/`panel.db-shm` if present, the audit JSONL file, config file, and Restic password/token files. SQLite migrations run automatically and transactionally on startup. Keep a separate copy before upgrading; see [SQLITE-MIGRATIONS.md](SQLITE-MIGRATIONS.md).
