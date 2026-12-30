# systemd process management and permissions

## Ownership boundary

systemd owns every long-running Minecraft server process. The panel never starts a Minecraft JVM itself. It invokes `systemctl` with a fixed action (`start`, `stop`, or `restart`) and one exact unit name already present in validated configuration. Status uses `systemctl show`. It does not expose shell strings, arbitrary executables, unrestricted PID management, or unit names supplied freely by a browser request.

`deploy/mcpanel.service.example` is the panel service. `deploy/minecraft-main.service.example` is an illustrative Minecraft server service. Adapt paths, JVM memory, service user and Java flags after review. `deploy/minecraft-main.socket.example` is an optional FIFO/socket unit for the restricted allow-listed console input.

## Least privilege

Use separate OS accounts:

- `mcpanel` runs the control panel and owns `/var/lib/mcpanel`.
- `minecraft` (or a dedicated account per server) runs the Minecraft JVM.
- Grant `mcpanel` only the read/write access needed for server files, logs, Restic password file, bridge token file, and FIFO. Prefer a dedicated group and narrowly scoped ACLs rather than making the whole server tree world-writable.

The service manager authorization example `deploy/50-mcpanel.rules.example` grants only start/stop/restart for the literal `minecraft-main.service`. Add a separate exact unit name for each approved server. Do not use `minecraft-*`, `*.service`, or other wildcards. Validate the exact polkit API and distro policy on a disposable staging host before enabling the rule.

## Example unit setup

1. Copy `deploy/minecraft-main.service.example` to `/etc/systemd/system/minecraft-main.service` and fill in the correct JAR, memory limits and directory.
2. Ensure the server files are group-owned by the server's group (`minecraft` in the example) and that the panel account is in that group. The panel needs group read access for stopped backups and group read and write access for offline player edits. Minecraft writes `world/level.dat` and `world/playerdata/*.dat` owner-only (0600), and 26.1+ writes `world/players/data/*.dat`, so run the example's `ExecStartPre` and `ExecStopPost` repair lines (or an equivalent drop-in). One-click servers from `scripts/setup-new-servers.sh` do this automatically.
   Because Minecraft rewrites player files 0600 **while the server runs**, stop-time repair alone is not enough for editing an offline player while the server is up. Install the two example units `deploy/minecraft-main-perms.path.example` and `deploy/minecraft-main-perms.service.example` (adjusting names and paths) and add `Wants=minecraft-main-perms.path` to the server unit. The path unit watches `world/playerdata` and `world/players/data` and starts a oneshot, run as the game user (needs `scripts/fix-player-perms.sh`), that repairs group access only when something under those folders needs it; it never changes file ownership, so the game and the panel can both read and write. One-click servers include both units and start the watcher from `mcserver@.service`; re-run `scripts/setup-new-servers.sh` to update an installed template, then restart the server or start `mcserver-perms@<id>.path` for a server that is already running. Watched paths assume the default `world` level folder; a custom `level-name` needs its own `PathChanged=` line. Re-running `scripts/setup-new-servers.sh` also starts the watcher for active one-click servers without restarting them.
3. If console FIFO is enabled, review and install the socket unit; add the documented `Requires`, `Sockets`, and `StandardInput=socket` configuration to the service.
4. Enable the server service only through the normal operator-approved mechanism.
5. Configure the panel instance with the exact `unit`, `dir`, `logFile`, and optional `commandFifo` paths.
6. Install the exact-unit polkit rule and inspect policy before starting the panel.

## Operation locking and status

Power operations share an in-process mutex with backups/restores, world changes, property edits, mod changes and managed-server deletion. Mutating file operations require the service status to be `inactive` where consistency matters. If systemd is missing or the unit cannot be queried, the API reports an unknown status and does not claim the process is stopped.

The lock protects calls made through one panel process. It does not coordinate a second panel process or an administrator manually editing files/units outside the panel. Run one panel instance per data directory and use operational change control for external edits.

## Stopping and restarting the panel

On `SIGTERM` (for example `systemctl restart mcpanel`) the panel stops scheduling jobs and samplers, ends open live streams (status events and live log), gives requests in progress up to 60 seconds to finish, closes the internal bridge listener, and then waits for any running cloud upload or restore to finish before exiting. New cloud jobs are refused once shutdown has started. A second signal exits at once without waiting.

Because a cloud upload may run for up to 12 hours and a cloud restore for up to 6 hours, the service needs a matching stop timeout. Ubuntu's default is 90 seconds, after which systemd would kill the panel and its rclone child mid-transfer. Add a drop-in:

```ini
# /etc/systemd/system/mcpanel.service.d/70-shutdown.conf
[Service]
TimeoutStopSec=13h
```

and run `sudo systemctl daemon-reload`. `deploy/mcpanel.service.example` includes this setting. `systemctl restart mcpanel` then waits until the cloud job ends; check progress in the panel or with `journalctl -u mcpanel -f` (it logs "waiting for the running cloud upload or restore to finish before exit").

## Host validation

`mcpanel doctor -config FILE` checks the actual host's systemd, units, polkit authorization and configured directories. It is read-only by design, but it was not run during this completion pass because no isolated staging host was available. Do not use a production host as a development test bed.
