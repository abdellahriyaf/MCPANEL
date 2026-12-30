# Crafty migration: staging-only inventory and copy

## Safety model

This workflow does not connect to a Crafty API, inspect a live Crafty database, stop a live server, create/adopt a systemd unit, change source ownership, or delete source files. `craftyRoot` must point to a separately prepared copy of the Crafty server-storage tree. `instancesRoot` must be a separate, non-nested destination directory. The dry-run endpoint is owner-only and read-only.

Never configure `craftyRoot` to a production Crafty data path as a shortcut. Create a snapshot/copy using a separately reviewed process, preserve its ownership and permissions, then configure the panel to scan that staging copy.

## What the dry-run verifies

The scanner looks for `server.properties` files up to four directory levels below the staging root (bounded at 10,000 scanned directories), reads the `level-name`, looks for `level.dat` world directories, checks `eula.txt`, looks for recognizable server/Fabric JAR/library markers, identifies a `backups` directory, counts regular files/bytes, and reports symlinks, unreadable paths, special files, target collisions, unsupported loader and unverified version/JAR markers.

The scanner does not parse Crafty's internal database or infer undocumented metadata formats. Version detection from a JAR filename is a hint only. Unknown version/loader information must be reviewed manually.

## Staged copy

The import endpoint accepts only a source path that appeared as an importable candidate in a fresh dry-run report. It copies the selected tree into a new temporary destination and renames it into the requested new ID only if the destination does not already exist. It rejects symlinks and special filesystem objects, uses new private directory/file modes, and writes a migration manifest indicating that the source was preserved and ownership was not preserved.

It does not:

- register the copied server in the panel's managed instance list;
- create or adopt a Minecraft systemd unit or socket unit;
- chown files to the Minecraft service account;
- import Crafty's users, roles, schedules, metadata database, server UUIDs or settings;
- convert existing tar/zip backup files into Restic snapshots; or
- start, stop, restart, or modify the source server.

The result is a staged file copy, not a runnable migrated server. An operator must review EULA, JAR/version/loader, server properties, permissions, backup content, systemd unit and panel configuration in a disposable staging environment before any production cutover.

## Rollback

Before import, verify the source staging copy and target root are backed up. If a staged copy is wrong, keep the source unchanged and remove only the newly created target directory after confirming that no service or panel instance references it. The import writes a manifest in the target. There is no automated rollback that deletes data. A failed copy leaves its temporary directory scheduled for cleanup; inspect the destination root before retrying.

## Remaining migration work

Full Crafty migration needs verified Crafty format/version samples and a staging instance. Metadata DB import, server UUID and path mapping, ownership transfer, systemd unit adoption, backup conversion and post-import launch validation are not implemented. No Crafty production installation was accessed by this project completion pass.
