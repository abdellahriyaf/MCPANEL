# Live test notes (Oracle ARM64, Ubuntu 24.04, Fabric 1.21.1)

- The command socket unit needs `PartOf=` the server service, otherwise a FIFO write starts a stopped server.
- Minecraft rewrites `world/level.dat` and `world/playerdata/*.dat` with mode 0600 (and an ACL mask `---`), which
  breaks backups. ACLs do not survive it. Workaround, as a drop-in on the server unit (updated 2026-12-25 for
  player data too):
  `ExecStopPost=-/usr/bin/find /srv/minecraft/main -type f ! -perm -g=r -exec /usr/bin/chmod g+r {} +`
  It does not run after a host crash.
- Update 86 root cause (found 2026-12-25 23:27 UTC from the cloud restore Dropbox error): playerdata `.dat` files
  were `-rw------- minecraft:minecraft` with ACL mask `---`, so restic could not read them. Result: scheduled
  backups of main failed since 2026-12-23 17:40, and cloud restore stopped with "could not save a safety backup".
  Restic exit 3 had still written partial snapshots for main (lacking the playerdata files); they were
  removed with `restic forget --prune`, the files and drop-in fixed, a real backup succeeded (83e9540d) and all
  four cloud copies were re-synced. The `mcserver@.service` template now has an `ExecStopPost` repair line, and
  the installed `/etc/systemd/system/mcserver@.service` on the server was patched and reloaded
  (backup `/etc/systemd/system/mcserver@.service.bak-before-u86`). Not tried: clicking Restore from a cloud copy
  again after the fix.
- `doctor` run as a non-root user cannot verify polkit rules with unit details.
- After restore, files are `mcpanel:minecraft` with group write; the server ran and saved.
- `MemoryMax=1G` on the panel unit was enough to back up about 130 MB (not stress-tested).
- Google Drive copy restored 2026-12-25 with restic into `/tmp/restore-test.6wlLjq`: 184 files, `srv/minecraft/main/world/level.dat` present.
- Update 79: official rclone 1.76.1 installed at `/usr/local/bin/rclone` because Ubuntu's 1.60 package lacks MEGA.
  Google Drive copy downloaded and read with restic: 93 files, 19 snapshots. `TestCloudUploadAndRestoreFromCopy`
  (real restic + rclone alias remote) passed on the server. MEGA, Dropbox and B2 have no connected account yet.
- Update 85 installed 2026-12-25 23:19 UTC (owner confirmed 2026-12-26, service active/running, 0 restarts).
  Backup `~/mcpanel-before-u85`, source `~/u85`. Owner confirmed restic password copy kept off the server,
  GitHub repo made private, cloud backups tested and Dropbox fixed; remotes saved in
  `/var/lib/mcpanel/rclone.conf`: google (drive), mega, dropbox, b2. Not tried on the real server: setting an
  online slot on a pre-1.17 server, a real 1.12 / 1.8 / 1.21.5 / 26.x save or world. Owner has no 1.12.2 or 26.x
  test server right now.
- Update 80: map cache moved to `map/v3`; pre-1.13 block maps and biome view were tested with synthetic region
  files (`TestRegionImageBefore113`, `TestDrawBiomes`), not with a real old world or a browser click.
  Inventory version gating was tested with synthetic 1.13 and 1.21.5 player files.
