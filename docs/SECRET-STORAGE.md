# Safer secret storage: design only (Update 93)

Status: proposal, nothing implemented and no secret moved in Update 93. This page is the
design to review before changing how the panel stores secrets.

## Today

The panel account owns the data folder (`0700`) and these files (all `0600`):

| File | Contents | At rest now |
| --- | --- | --- |
| `panel.db` (plus WAL/SHM) | Users, sessions, schedules; TOTP secrets with prefix `enc:v1:` | TOTP secrets encrypted with `totp.key` |
| `totp.key` | 32-byte AES-256-GCM key for `enc:v1:` | Plain key beside the database |
| `oauth.json` | Google and Dropbox app client IDs and client secrets | Plain text JSON |
| `rclone.conf` | rclone client secrets and OAuth tokens for Google, Dropbox, MEGA, B2 | Plain text |
| `curseforge.key` | CurseForge API key | Plain text |
| `alerts.json` | Discord webhook URL | Plain text |

The restic password file and bridge token file are separate paths named in the config
and stay owner-managed `0600` files. Server files are not panel secrets.

The weakness: a copy of the data folder (a backup, a snapshot, a copied disk) contains
both the locked box and its key. File modes stop other local users, not someone holding
that copy. Files the panel writes through the game or rclone are not covered here.

## Proposed design

One master key outside the data folder, one wrapped data key inside it, and every panel
secret sealed with the data key:

- Master key: 32 random bytes in `/etc/mcpanel/secret.key` (regular file, not a symlink,
  mode `0600`, owned by the panel account; path may be overridden with
  `MCPANEL_SECRET_KEY_FILE`). It is never stored in the data folder or in `config.json`,
  so an older binary can still start after a rollback. An admin creates it on the host;
  the panel only reads it. A copy belongs in the owner's password manager or offline safe,
  not in the cloud backup of the data folder.
- Data key: 32 random bytes, wrapped (AES-256-GCM) with the master key, stored in
  `dataDir/secrets.json`. Losing `secrets.json` is recoverable by rolling back; losing the
  master key is not.
- `dataDir/secrets.json` (mode `0600`, written to a temporary file, fsynced and renamed)
  holds the wrapped data key and one sealed string per secret: `oauth`, `rclone`,
  `curseforge`, `alerts`. Each value uses AES-256-GCM with a fresh 12-byte nonce and
  associated data naming the value and format version (`mcpanel/secret/v1/<name>`), so a
  value cannot be moved to another field or file. Format: `v1:` followed by unpadded
  base64 of nonce and ciphertext. On open, any missing, malformed or undecryptable value
  fails closed with a clear message; there is no fallback to reading plaintext files once
  `secrets.json` exists.
- TOTP secrets in `users.totp_secret` move to `enc:v2:` using the same data key (same
  AES-GCM with versioned associated data). `enc:v1:` stays readable through the existing
  `totp.key` only for migration and rollback. After migration succeeds, new code never
  creates `totp.key`.

### How the panel uses it

- OAuth, CurseForge and Discord code reads and writes their value through a small
  `internal/secrets` API (`Open`, `Seal`, `OpenValue`) instead of the data files.
- rclone needs a plaintext config file while it runs. The panel decrypts into
  `/run/mcpanel/rclone-<random>.conf` (tmpfs, directory `0700`, file `0600`), passes it
  with `--config`, and removes it in a `defer` (also cleaning stale `rclone-*.conf` at
  startup). rclone refreshes OAuth tokens by rewriting that file, so after each call the
  panel reads it back, seals the new value into `secrets.json` and only then removes the
  temporary file. One temporary file per rclone call; cloud jobs keep their existing
  single-job limits so two calls do not race on the token.
- Startup creates the wrapped data key only when the data folder has no `secrets.json`
  and no legacy secret files; otherwise it only opens the existing one.
- Master key rotation: unwrap the data key with the old master key and rewrap it with the
  new one; sealed values stay as they are. Data key rotation: open and reseal every value
  and TOTP secret in one pass; keep the old file until the new one is written.

### What this protects and what it does not

Protects against: a copied data folder, data-folder backup, stolen disk or snapshot that
does not include `/etc/mcpanel/secret.key`. Also limits damage from a leaked
`panel.db` backup (TOTP secrets no longer decrypt without the master key).

Does not protect against: root on the host, code execution as the panel account (it can
read the master key and rclone's temporary file), memory dumps, or anyone who obtains
both the data folder and the master key. It does not encrypt server files, Restic
backups (already encrypted with the Restic password) or the Restic password file.

Because rclone needs plaintext in memory and a short-lived tmpfs file while it runs, a
crash or `SIGKILL` mid-call could leave one `rclone-*.conf` in `/run/mcpanel` (cleared by
the next startup and at reboot). No plaintext is written to the data folder.

## Migration (owner runs it, panel stopped)

1. Back up first: copy the data folder (`panel.db` and WAL/SHM, `totp.key`, `oauth.json`,
   `rclone.conf`, `curseforge.key`, `alerts.json`) and `/usr/local/bin/mcpanel` to a
   protected place outside the data folder; keep the copy until the rollback window ends.
   Stop `mcpanel.service`.
2. Create the master key on the server, owned by the panel account and `0600`, and keep
   an offline copy:
   `sudo sh -c 'umask 077; head -c 32 /dev/urandom > /etc/mcpanel/secret.key'` then
   `sudo chown <panel-user>:<panel-group> /etc/mcpanel/secret.key` (so a root-run editor
   must keep the owner and mode).
3. With the new binary, run the explicit migration command (not an implicit start-up
   rewrite): `sudo -u <panel-user> mcpanel secrets migrate -config /etc/mcpanel/config.json`.
   It validates each legacy file, creates and wraps the data key, seals each value and
   writes `secrets.json` atomically. It then re-encrypts `enc:v1:` TOTP secrets to
   `enc:v2:` in one SQLite transaction, checkpoints and truncates the WAL and vacuums so
   old database pages do not keep the old ciphertext. The command is idempotent: a
   re-run after a crash skips values already sealed and rewrites only missing ones. It
   leaves the legacy files and `totp.key` in place and reports what it did without
   printing secrets.
4. Start the panel with the new binary. Verify: owner and a staff TOTP sign-in, cloud
   list/connection check for each connected service (and one backup upload), CurseForge
   status, a test Discord alert. If any check fails, roll back (below).
5. Only after all checks pass: rotate the cloud client secrets/tokens, CurseForge key,
   Discord webhook and TOTP secrets where practical, because older backups still contain
   them in plain text; make a new protected backup containing `panel.db` and
   `secrets.json` **without** `secret.key`; then delete the legacy files and `totp.key`
   from the data folder and remove any plaintext legacy copies you no longer need.

## Rollback

The old binary cannot read `secrets.json` or `enc:v2:` TOTP secrets, and it does not know
`MCPANEL_SECRET_KEY_FILE` (so no config change is needed to start it).

- Before legacy files are deleted: stop the panel, put back the old binary, restore the
  pre-migration data-folder backup (or keep the untouched legacy files and use the
  pre-migration `panel.db`, since the new panel may have written `enc:v2:` rows and new
  sessions). Anything done in the panel after migration is lost; this is the accepted
  cost of rollback.
- After legacy files are deleted: restore the pre-migration backup of the whole data
  folder (including `totp.key`) and the old binary, then delete or ignore
  `secrets.json`. TOTP works again from the restored `enc:v1:` values and `totp.key`.
- Lost master key: the panel refuses to start (`secrets.json` cannot be unwrapped).
  Restore `/etc/mcpanel/secret.key` from the offline copy, or roll back to the
  pre-migration backup as above. Without either, TOTP secrets cannot be recovered; reset
  affected accounts with `set-owner` / the Accounts page after a fresh start.
- After rollback, any new backup or snapshot containing the plaintext files is again as
  sensitive as the data folder.
