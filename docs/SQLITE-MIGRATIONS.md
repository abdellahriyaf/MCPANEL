# SQLite schema and migrations

## Driver and operational model

The Go backend calls the system SQLite C library through cgo in `backend/internal/store/sqlite_cgo.go`. This keeps the Go module dependency-free, but the build needs C/SQLite development tooling and the target host needs the SQLite shared library. The `!cgo` implementation is an explicit unsupported stub; it is not a usable production mode.

`Store.Open(dataDir)` creates the data directory with mode `0700`, opens `<dataDir>/panel.db` only if it is a regular file (not a symlink), restricts the database to `0600`, enables foreign keys, WAL, `synchronous=FULL`, and a 5-second busy timeout. The Go store serializes use of its single SQLite connection with a mutex; SQLite is also opened in full-mutex mode. Operations requiring multiple changes use `BEGIN IMMEDIATE` transactions.

## Migration version 1

`schema_migrations` stores the applied migration number and timestamp. Migration 1 creates:

- `users` and role index.
- `sessions` with hashed opaque cookie tokens, account/role, CSRF token, issue/last-seen/expiry timestamps and indexes.
- `servers` with unit, directory, metadata JSON and source (`config`, `managed`, `crafty`). Configured and managed records are mirrored here at startup and when the managed registry is saved.
- `settings`, including the managed-instance registry JSON value.
- `backups` with a local index of Restic snapshot metadata. Restic itself is the authoritative repository.
- `jobs` schema for future background-task tracking. Current backup/restore and migration calls are synchronous; the jobs table is not yet used for live progress.
- `audit_events`, dual-written alongside the append-only JSONL audit file.
- `mcp_proposals` with allowlisted operation, target, requester, status, creation/expiry/decision timestamps, and result.

Future changes must append a new versioned migration. Do not edit a migration that may already have run on an installation. Migrations are wrapped in SQLite transactions and are idempotently skipped once their version is recorded.

## Legacy import

- `users.json`: imported once into `users` at first open. The original file is never deleted or overwritten. Invalid JSON or unsupported roles stop startup with an error; the application does not silently discard the file.
- `instances.json`: imported once into the `settings` value `managed_instances` when that setting is absent. The original file remains in place as a recovery copy. Managed servers are then mirrored into `servers`.
- Existing tar.gz backup files are not automatically migrated into Restic. Keep them separately until an operator has verified an alternative archival or import procedure.

## Recovery

1. Stop the panel service before making a cold copy of its data directory.
2. Copy the entire data directory, including `panel.db`, possible `panel.db-wal`/`panel.db-shm` files, `audit.log`, and any `items` directory.
3. Preserve `users.json`/`instances.json` until migrated users and managed servers have been verified.
4. Restore the data directory from the copy with original ownership and restrictive permissions, then restart the panel.
5. If migration fails, do not delete the original JSON files. Preserve the SQLite file for diagnosis and restore the pre-upgrade data-directory copy.

For a live backup of the database, use SQLite's supported online backup command/tool rather than copying only `panel.db` while WAL writes are active. The current panel does not provide an automated database backup job.

## Current limits

The audit JSONL and audit_events table are best-effort dual writes, not a single atomic cross-storage transaction. JSONL remains the human-readable audit trail. `jobs` exists but is not wired to a progress UI. Config-defined servers live in the JSON config; their relational table rows are a mirror, not a replacement for that file. See `LIMITATIONS.md`.
