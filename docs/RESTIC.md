# Restic backup and restore

## Configuration and repository initialization

Set `resticRepository` and `resticPasswordFile` (or their environment overrides). The panel requires an absolute password-file path that resolves to a regular non-symlink file with no group/other permission bits. Use mode `0600` or stricter. The file contents are never placed in argv, HTTP responses, frontend code, audit details, or displayed errors.

Install Restic through the operating system's trusted package manager or an independently verified release. Create the repository password file with a secret-management process; do not place the password in source control, command arguments, the panel config, or a shell history.

After verifying the target repository and password file, initialize explicitly:

```sh
mcpanel restic-init -config /etc/mcpanel/config.json
```

The command only runs `restic init`. It does not create snapshots or prune. If the repository already exists, Restic refuses re-initialization.

## Backup behavior and consistency

The API refuses a backup unless systemd reports the target server `inactive`. This is intentionally conservative: the panel does not pause the Minecraft JVM or claim that a live file walk is consistent. The control-panel operation lock prevents a panel power action from racing its backup/restore operation. An administrator or another panel process can still modify the filesystem outside that lock.

Snapshots are tagged with a unique `server:<id>` tag. Retention is applied only to that server tag. A backup listing is filtered by that exact server tag. The UI exposes snapshot metadata, not a downloadable tar archive.

After creating a snapshot, the panel applies the configured daily/weekly/monthly policy. If retention fails, the snapshot may already exist; the API reports that the snapshot was created but pruning failed. Inspect the repository before retrying.

## Restore behavior

1. The server must be inactive and an owner must confirm the restore.
2. The API verifies the snapshot belongs to the selected server by listing snapshots with that server's unique tag.
3. The panel creates a fresh `pre-restore` snapshot before changing files.
4. Restic restores into a private temporary directory on the same filesystem. The restored tree is rejected if it contains symlinks or special filesystem objects.
5. The old server directory is renamed aside, the staged tree is swapped into place, and the old copy is removed only after the swap succeeds. The swap attempts to restore the old directory if installing the staged directory fails.

The server directory must already exist and its path/parent must not contain symlinks. The panel process must have sufficient filesystem access. Restic run as an unprivileged panel account may not be able to restore original Minecraft ownership/ACLs; verify ownership, permissions, executable bits and service access before starting the server again. The source server files are not touched while the snapshot is created, but restore is a destructive replacement after the safety snapshot and explicit confirmation.

## Retention and checks

`resticKeepDaily` defaults to 7 when a repository is configured. Weekly and monthly counts are optional. `restic check` can be run with the same repository/password-file environment for integrity verification. The client wrapper is implemented and unit-tested with a fake executable runner, but no real Restic repository test was possible in this sandbox because the Restic binary was not installed.

Scheduling is not currently implemented in the panel. Use a separately reviewed systemd timer or external scheduler to trigger backups only when the server is stopped; do not invoke a backup request concurrently with another file/power operation. The API currently executes backup/restore synchronously and does not expose a progress-job UI.

## Existing tar.gz archives

The previous tar backup implementation is not used by the API and is no longer included as an active package. Existing tar.gz files are not imported into Restic automatically. Keep them in a separate archive and verify them independently before any retirement decision.


## Restore from a cloud copy

The online copy is the same encrypted Restic repository (the `mcpanel-backup` folder in the
connected service). Owner checked the Google Drive copy on 2026-12-25: `restic` restored a
snapshot from it (184 files, `/srv/minecraft/main/world/level.dat` present), and the copy was
downloaded and read again after Update 79 (93 files, 19 snapshots).

### From the panel
On Backups, under Online backup, each connected service has a **Restore from ...** button.
1. Stop the server.
2. Press **Restore from <service>** and confirm. The panel downloads the cloud copy into a private
   temporary folder, checks that it contains snapshots for this server, saves a safety snapshot in
   the local repository, then restores the newest snapshot from the copy. Progress and the last
   result appear on the page.
3. Start the server.

The Restic password file and local repository must still be readable on the server, because the
safety snapshot is saved locally first. Restoring needs enough free disk for the downloaded copy.

Stopping or restarting the panel service waits for a running cloud upload or restore to finish before it exits, so a `systemctl restart mcpanel` does not cut an rclone transfer in half. The service needs `TimeoutStopSec=13h` for that (see `docs/SYSTEMD.md`); otherwise systemd's default 90 seconds kills it first.

The panel account must also be able to read every file in the server folder. Minecraft writes
`world/level.dat` and `world/playerdata/*.dat` owner-only (mode 0600 / an ACL mask that hides group
access), so a stopped server can still fail with "the panel cannot read some server files". Keep
group access repaired: on a stopped server the example `deploy/minecraft-main.service.example` has
root-run `ExecStartPre`/`ExecStopPost` lines that `chgrp` to the server group and `chmod -R g+rwX`
(`g+rw` is enough for backup, and group write also lets the panel edit offline players). While a
server runs, Minecraft rewrites player files 0600 again; install the `deploy/minecraft-main-perms.*`
watcher examples described in `docs/SYSTEMD.md` to repair them during play.

The one-click `mcserver@.service` template from `scripts/setup-new-servers.sh` (re-run it to update
an installed template) repairs access itself on start and stop, and its `mcserver-perms@.path`
watcher repairs player folders while the server runs. Re-running the setup script also starts the
watcher for servers that are active, without restarting them. The repair lines do not run after a
host crash or a crash of a server not managed by systemd; run `chgrp -R -P mcservers DIR` and
`chmod -R g+rwX DIR` on the named files if a backup reports permission denied. A partial Restic snapshot
from such a failed backup is removed by the panel automatically (Update 86) so it is never listed
or restored.

### Manually on any Linux machine
1. Install `rclone` and `restic`, and have the Restic password file. Without that file the copy
   cannot be read. MEGA needs the official rclone build from rclone.org: Ubuntu's rclone package is
   built without the MEGA backend. The panel server has official rclone 1.76.1 in
   `/usr/local/bin/rclone` (installed 2026-12-25).
2. Download the folder, for example `rclone copy gdrive:mcpanel-backup ~/mcpanel-backup`.
   `gdrive:` is an example name: create the remote once with `rclone config` on that machine.
3. Check it: `restic -r ~/mcpanel-backup --password-file ./restic-password check`.
4. Restore into a new empty folder:
   `restic -r ~/mcpanel-backup --password-file ./restic-password restore latest --target ~/restore-test`.
5. The files land under `~/restore-test/srv/minecraft/<server>/...`. Check `world/level.dat`,
   then follow steps 3 to 5 of `docs/RESTORE-FROM-PC.md` to try it on a spare port or swap it in.

Never restore over a running server. Connecting a service checks the `mcpanel-backup` folder
(create + list) before saving it. MEGA and Backblaze B2 use `hard_delete = true` so files removed
from the Restic repository do not stay in MEGA's trash or as old B2 versions; the B2 bucket is
created when it does not exist. Backblaze keys limited to one bucket must allow `mcpanel-backup`;
MEGA accounts with two-step verification are not supported by rclone.

## Scheduled backups
`mcpanel backup -config /etc/mcpanel/config.json -server main` takes one backup plus retention and exits non-zero (doing nothing) if the service is not confirmed stopped. Use the templates `deploy/mcpanel-backup@.service.example` and `deploy/mcpanel-backup@.timer.example` (enable per server with `systemctl enable --now mcpanel-backup@main.timer`). Stopping and restarting the Minecraft unit around the job is your responsibility. The panel's operation lock is process-local, so avoid running the timer while an owner is using the UI for the same server.

## Safety copies

Snapshots taken before a restore or a mod install do not count toward the backup limits. The panel clears those older than 30 days at the first normal backup after that age, not at the moment they turn 30 days old. With no normal backup, they stay.
