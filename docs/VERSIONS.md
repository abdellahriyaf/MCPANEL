# Minecraft versions: feature audit

Rule (owner, 2026-12-25): every feature should work from 1.12 through 26.x and later
releases. Prefer checking what is on disk or what the server answers over version
numbers. An unknown version is never treated as the newest: version-specific actions
stay off until the owner sets the version (Update 122, from the approved Phase 2 plan).

Audited 2026-12-26 for Update 86 by reading the code paths and tests for every page.
"Tested" below means an automated test (often with made-up save files) or a real run.
"Not tried" means no real server or save of that version was available. A real 1.12.2
Forge server and a real 26.x Vanilla server were still missing when this was written.

## Update 122 (2026-12-30)

- One version check: `backend/internal/mcversion` now also decides vanilla gear,
  enchantments, effects and potions, so the old local version tables in
  `mc/vanilla.go` are gone, and the Log4Shell start flags at server creation ask the
  central package instead of splitting the version text themselves. Releases
  (including 26.x) are compared through the central package; an unknown version gets
  no built-in version-specific data.
- Version detection trust order: the active world's `level.dat` `DataVersion` first,
  then version folders on disk (`versions/<v>/`, Forge's
  `libraries/net/minecraftforge/forge/<v>-*`), then the running server's reply to a
  server-list ping on loopback (never port 25565), then the older fallbacks
  (`version.json`, startup log, server jar name). An owner "Set version" override
  still wins. A save whose DataVersion is unknown, a snapshot or newer than the known
  release table stops there: the version stays unknown and version-specific actions
  are refused with an explanation instead of guessing.
- Enchanted books on 1.12: giving to an online player uses the old
  `give <player> <item> <count> <data> <tag>` form with numeric enchantment ids under
  `StoredEnchantments`; offline editing writes `StoredEnchantments` (not `ench`), and
  reading accepts either key. Unknown or modded enchantment names are refused before
  any command is sent.
- The `fabric-1.20.1` profile is removed. Every Fabric version uses the wildcard
  `fabric` profile, and inventory endpoints no longer check a Fabric player-data
  parser. The optional bridge mod is still 1.20.1-only, but no profile or inventory
  feature depends on it.
- Tested with automatic tests only (including new tests for the save reader, ping
  reply parser, trust order, folder clues and 1.12 books). Not tried on a live server:
  detection from a real world save, folder or ping reply, and giving an enchanted book
  on a real 1.12 server. No frontend or `web/dist` change in this update.

## Update 93

- Map: 1.13 to 1.15 sections that use the global block-state palette (no `Palette`
  list) are decoded for the 1.13, 1.13.2, 1.14.4 and 1.15.2 layouts, using block-state
  ids generated from PrismarineJS/minecraft-data. Other DataVersions with that layout
  are still skipped. Tested with synthetic region files only.
- Offline player files: a 0600 save is backed up and rewritten in place, keeping its
  mode and owner. One-click servers now repair group access to player folders while
  the server runs with a systemd path unit and a oneshot service that runs as the game user (see
  `docs/SYSTEMD.md`). This needs the updated systemd units on the host and was not
  tried on a live server in this pass.
- Large server, installer and game-client jar downloads are streamed to a temporary
  file and copied into place only after verification; the Fabric launcher jar check
  reads at most 16 MiB.
- Fabric server jar: Fabric Meta publishes no checksum for its generated launcher jar
  (checked December 2026), so the panel checks the zip manifest and `install.properties`
  inside it for the requested game, loader and installer versions instead. It still
  relies on HTTPS and the allow-listed host.
- UI: fewer sidebar entries (related pages are tabs on one page), URL routing
  (`/s/<server>/<page>` pages can be reloaded, bookmarked and navigated with
  Back/Forward), an expired session returns to the sign-in page with a notice,
  and owner-only pages (accounts, audit, alerts, approvals, Crafty migration)
  are hidden from staff and viewers. Settings stays read-only for them.
  Source only: `backend/internal/web/dist` was not rebuilt.
- Operations use a lock per server instead of one lock for all servers.
- Kept refusals after review: 1.12 online move/split/collect (no safe way to read the
  live inventory) and online move/split/collect of items with extra data before 1.17
  (`replaceitem` would drop the extra data). Details below.
- Documented only: safer secret storage design in `docs/SECRET-STORAGE.md`; no secrets
  moved.
- Not run in this update: no Go or Node toolchain was available on the coding machine,
  so `gofmt`, `go vet`, `go test`, frontend tests, lint and build were not run. No live
  server was touched.

## Update 92

- Online move, split and collect now work on 1.13 to 1.16 too, using `replaceitem`. Before 1.17 only plain items (no custom name, enchantments or damage) can be moved, split or collected while online; a stack with extra data is refused untouched and the player disconnects to change it. 1.12 still needs the player disconnected (its live inventory cannot be read). Not tried on a real 1.13 to 1.16 server.
- `systemctl stop/restart mcpanel` now ends live streams and waits for a running cloud upload or restore before exiting. Needs `TimeoutStopSec=13h` on the service unit (see `docs/SYSTEMD.md`).

## Update 88 (overrides older rows below)

- Map view lists modded dimensions (`dimensions/<ns>/<name>` and `DIM<n>`); chunk export and marks remain Overworld/Nether/End.
- RCON live positions work on 1.13 and newer (numeric Dimension handled).
- Before 1.20.3, TPS is read with `tps`, `forge tps` or `neoforge tps`.
- `simulation-distance` is hidden before 1.18; Support card text corrected.
- Not tried on real servers.

## Status at a glance

| Feature | Works on | Known limit |
|---|---|---|
| Loader and version detection | loaders on any version; Minecraft version from the world save, folder clues, running-server reply, then file fallbacks | save numbers outside the known release table (snapshots, pre-releases, newer releases) leave the version unknown until the owner sets it |
| Server creation | Vanilla, Fabric, Paper, Quilt, Forge, NeoForge for Mojang release versions | only versions each loader still publishes; Java 8, 17, 21, 25 are installed by setup |
| Mods and plugins (Modrinth, CurseForge) | exact Minecraft version + loader tags | needs a matching file in the catalogue and a detected version/loader |
| Datapacks | 1.13 and newer | refused on 1.12 and older (the game has no datapacks before 1.13) |
| Modpacks and maps | pack manifest version must equal the detected version | no conversion between versions |
| Console and scheduled commands | 1.12 and newer | same allowlist on every version; staff cannot run other commands |
| Settings (`server.properties`) | 1.12 and newer | `simulation-distance` only affects 1.18+; no version gate |
| Saved inventory: view and edit | 1.8 and newer (including 26.x) | 1.7 and older refused; 1.8 to 1.12 tried with made-up files only |
| Online player: set one slot | 1.12 and newer | old `replaceitem` forms not tried on a real server |
| Online player: move, split, collect | 1.13 and newer (`replaceitem` 1.13 to 1.16, `item replace` 1.17+) | before 1.17 only plain items (no name, enchantment or damage) while online; 1.12: the player must disconnect first (kept in Update 93: no safe way to read the live inventory, and pre-1.17 `replaceitem` would drop extra data) |
| Online player: live inventory (RCON) | 1.13 and newer (`data get entity`) | 1.12 shows the last saved inventory (`data get` does not exist there) |
| Players: live positions (RCON) | 1.16 and newer (Dimension is a string) | optional Fabric bridge mod is built for 1.20.1 only; 1.13 to 1.15 skip live positions |
| Enchanting, effects and potions | 1.12 to 26.x from game files or the built-in vanilla list | unknown version: built-in list is off; modded entries are never guessed |
| TPS (Maintenance) | 1.20.3 and newer (`tick query`) | older servers show no TPS; the Support card warns |
| Map and biomes | 1.12 to 26.x layouts | modded dimensions missing; 1.13 to 1.15 global-palette sections decoded for the 1.13/1.13.2/1.14.4/1.15.2 layouts (other DataVersions skipped) |
| Chunk export | any version | copies raw region chunks; no conversion |
| Item and block pictures | 1.12 to 26.x layouts | some old items whose files were renamed or recoloured may have no or the wrong picture |
| Backups, restore, cloud copies | any version | restic copies files; no game-version check on restore |
| Files, logs, crash detection, accounts, alerts, audit, schedules, cleanup, MCP | any version | no game-version logic; listed exceptions are above |

## Loader and version detection

The panel runs everything as **Core** when it cannot recognize the server, and adds
loader-aware features when it can. Detection uses what is on disk, in this order:

1. Loader library folders: `libraries/net/neoforged/neoforge` (NeoForge),
   `libraries/net/minecraftforge/forge` (Forge), `libraries/org/quiltmc/quilt-loader`
   (Quilt), `libraries/net/fabricmc/fabric-loader` (Fabric).
2. Launcher jars: `neoforge-server.jar`, `forge-server.jar`, `quilt-server-launch.jar`,
   `fabric-server-launch.jar`.
3. Early lines of `logs/latest.log`: NeoForge, Forge, Quilt Loader, Fabric Loader or
   Paper startup markers.
4. Paper-family jar names: `paper.jar`, `purpur.jar`, `server-paper.jar`.
5. Metadata inside jars in `mods/` or `plugins/`: Fabric, Quilt, Forge and NeoForge
   metadata are strong markers; Paper-family `plugin.yml` is a weaker fallback.
6. A plain `server.jar` with no other marker is treated as Vanilla with low confidence.
7. Nothing recognized: Core profile (`unknown`), no version-specific actions.

Loader names are normalized: `paper`, `purpur`, `folia`, `spigot` and `bukkit` use the
Paper profile; `vanilla`, `fabric`, `quilt`, `forge` and `neoforge` each have one
wildcard profile with version range `*`. There is no version-specific profile: the old
`fabric-1.20.1` profile was removed in Update 122. All profiles use the same 10-entry
console allowlist.

The Minecraft version is chosen in this order (Update 122); the loader never changes it:

1. **Active world save:** `DataVersion` inside `level.dat` of the world named by
   `level-name` in `server.properties` (default `world`). The file is read with fixed
   size, depth and node limits. Releases 1.12 to 26.4.1 are in one table in
   `backend/internal/mcversion/data_version.go`.
2. **Folder clues on disk:** `versions/<version>/` (Paper) or
   `libraries/net/minecraftforge/forge/<version>-.../` (Forge). Two different versions
   there count as unclear, and detection moves to the next clue.
3. **Running server's reply:** a server-list ping to the configured `server-port` on
   loopback only, with short deadlines. Port 25565 is always skipped and a non-loopback
   `server-ip` is never contacted.
4. **Older file fallbacks:** `version.json` (`id`, then `name`), a startup log line
   containing `minecraft server version`, then a version in a server jar filename
   (lowest confidence).

A save whose `DataVersion` is not in the release table (a snapshot, a pre-release or a
release newer than the panel knows) stops at step 1: the version stays unknown and
nothing is guessed from the other clues. The confidence text names the save number and
asks the owner to set the version. When clues disagree, the confidence text says which
one won (for example "the file markers say X, but the world save wins").

Snapshots such as `24w14a` can still be read as a name from files, but they count as
unknown. If the version is unknown, the loader's wildcard profile is used and
version-specific actions stay off; the panel never treats an unknown or newer version
as the newest.

Owner overrides: **Edit server** on the Servers page sets the Minecraft version
(`mcVersion` in `config.json`); the loader override is the `loader` field in
`config.json`. Both accept digit-and-dots version numbers, and an owner-set version
always wins over detection. Java expectation shown on the server card (display only,
from the central version check): 1.12 to 1.16 = Java 8, 1.17 = 16 or newer,
1.18 to 20.4 = 17 or newer, 20.5 to 1.21.11 = 21 or newer, 26.x = 25 or newer; an
unrecognized string shows "varies by Minecraft version".

## Server creation

**Servers → Add server** or **Change version / rebuild** supports Vanilla, Fabric,
Paper, Quilt, Forge and NeoForge. Versions come from Mojang's release list
(`version_manifest_v2.json`), so snapshots cannot be installed. Each type is offered
only when the loader publishes a build for that Minecraft version; otherwise the panel
refuses with a clear message. In practice Fabric starts at 1.14 and NeoForge at 1.20,
but every version depends on what the loader's own list still contains today.

How each type is fetched and checked:

- **Vanilla:** Mojang server jar, SHA-1 checked.
- **Paper:** PaperMC v3 builds, only `STABLE` channel, default server download, SHA-256 checked.
- **Fabric:** stable loader and stable installer from Fabric Meta; server jar built on
  request; no checksum file exists, so HTTPS plus the trusted-host list is used.
- **Quilt:** loader list plus newest installer; `installer.jar` SHA-1 checked; first
  start runs `installer.jar install server <version> --download-server --install-dir=.`.
- **Forge:** `promotions_slim.json` recommended build, else latest; maven installer,
  SHA-1 checked; older `-<version>` artifact names retried; first start `--installServer`.
- **NeoForge:** maven version list; maps `1.21.1` to 21.1.x, `1.21` to 21.0.x,
  `26.1` to 26.1.0.x, `26.1.2` to 26.1.2.x; stable preferred then beta; installer
  SHA-1 checked; first start `--installServer`.

Java is chosen from the Mojang version JSON (`javaVersion.majorVersion`): Java 8 must
be installed exactly (1.12 to 1.16 need it); newer versions use the closest installed
Java that is at least the required one. Installed JVMs are found under
`/usr/lib/jvm/java-*-openjdk-*/bin/java`; `scripts/setup-new-servers.sh` installs
Java 8, 17, 21 and 25.

Before writing anything the panel checks: port 1024 to 65535, not 25565 (live Crafty)
or 25575 (default RCON), port not used by another panel server and free on the host;
memory 1 to 4 GB; EULA accepted. It then creates `mods/` (or `plugins/` for Paper),
`logs/`, `eula.txt`, `server.properties` (port, motd, white-list), `start.sh` with the
chosen Java and `-Xms1G -Xmx<memory>G`, and enables RCON with a random password on the
game port + 10000 (or - 20000 when that passes 65535) with `broadcast-rcon-to-ops=false`.
Folders are 0770 setgid and files 0660, owned by `mcservers`.

Log4Shell (Update 87): Vanilla 1.7 to 1.18 servers created or rebuilt by the panel get
Mojang's fix (config file checked by SHA-1, or the `formatMsgNoLookups` flag). Servers made
earlier need **Change version / rebuild** or a manual edit. Not tried: creating a real 1.12.2 or 26.x server, or finishing a first start of
Quilt, Forge or NeoForge on the live host.

## Mods, plugins, datapacks, modpacks, maps

**Modrinth**

- Uses the detected Minecraft version and loader as exact `game_versions` and loader
  tags. Paper asks for `paper`, `spigot` or `bukkit`; Quilt asks for `quilt` or
  `fabric`; Fabric, Forge and NeoForge ask for their own tag. Datapacks use the
  `datapack` loader tag.
- Search filters on the detected version and loader; a project file without a matching
  version is rejected.
- Install is owner-only, needs the server stopped and a confirmation, verifies SHA-512,
  installs required dependencies (up to 12, depth 4, release preferred then beta/alpha),
  takes a restic safety backup first, and rolls back newly written files on failure.
  Updates rename the old jar to `.jar.disabled`. Update checks use the file SHA-512 and
  the latest compatible version.

**CurseForge** (owner saves an API key first)

- Mods need Forge, Fabric, Quilt or NeoForge and a known Minecraft version. Plugins,
  datapacks and maps need only a known version (no loader filter). Modpacks need one
  of those four loaders and a known version.
- Files are filtered by the detected game version and loader, newest release first,
  else newest file. SHA-1 checked, download hosts restricted; jars up to 128 MB, zips
  up to 2 GB. Same stopped/confirmation/safety-backup flow.

**Datapacks:** available only on 1.13 and newer. Modrinth and CurseForge browse and
install are refused on 1.12 and older (Update 86); the installed list/remove endpoints
are plain file operations.

**Modpacks:** no version conversion. A Modrinth `.mrpack` must state the same
Minecraft version as the server; up to 1000 files; skips files marked
`env.server = "unsupported"`; applies `server-overrides` then `overrides`; only touches
`mods`, `config`, `defaultconfigs`, `kubejs`, `scripts`, `datapacks`; never overwrites
existing files; safety backup first. A CurseForge zip manifest must state the same
Minecraft version; up to 600 files; only `.jar` files are installed; resource packs and
files whose author disabled third-party downloads are skipped; overrides extracted;
safety backup first. A pack for another Minecraft version is refused, not converted.

**Maps (CurseForge):** unpacked as a new world `map-<id>` after a safety backup. No
check that the map matches the server version.

Not tried in this audit: real Modrinth/CurseForge downloads for 1.12 and 26.x. Changes
on a pack's files after install need a fresh install; Update checks cover single mods
and plugins.

## Console and scheduled commands

All profiles share one console allowlist, and every allowlisted command exists in
1.12: `list`, `say ...`, `save-all [flush]`, `whitelist add|remove <name>`,
`whitelist on|reload|list`, `whitelist off` (high risk), `kick <name> [reason]`
(high risk), `time set day|night|noon|midnight`, `weather clear|rain|thunder`,
`difficulty peaceful|easy|normal|hard`.

The owner may run any single-line command after a confirmation; staff and viewers are
limited to the allowlist; multi-line input is refused. Console commands are written to
the server's stdin FIFO (servers created by the panel have the socket unit). Scheduled
jobs run `restart` or `backup` on any version; a scheduled `command` is checked against
the same allowlist and high-risk commands are refused. Not tried: console commands on
a real 1.12 server (they are standard 1.12 commands).

## Settings (`server.properties`)

Editable keys: `motd`, `max-players`, `difficulty`, `gamemode`, `pvp`, `white-list`,
`online-mode`, `view-distance`, `simulation-distance`. Unknown keys are preserved.
The server must be stopped; the response asks for a restart.

Update 86 fix: **Get settings** now returns only keys the file actually contains
(previously absent keys came back as empty strings and saving failed validation). That
matters on 1.12 to 1.17, where `simulation-distance` does not exist. The field is not
version-gated: typing a value on an older server writes it, and the game simply ignores
it. `level-name` is changed on the Worlds page, not here.

## Players, live data and inventory

Live data uses RCON (`enable-rcon=true`, password, port, localhost only). Panel-created
servers have it enabled; for an existing server it must be turned on in
`server.properties` (stop the server to edit it on the Files page, restart).

- **Online list and UUIDs:** `list uuids`, available since 1.8.1, so 1.12 works.
- **Live positions (RCON):** reads `data get entity <name> Pos` and `Dimension`.
  `data get` exists from 1.13; `Dimension` is only a string from 1.16, and the parser
  needs that string. So RCON live positions work on 1.16 and newer; 1.13 to 1.15 return
  no positions. 1.12 and older show the log/ping/player save instead.
- **Fabric bridge:** optional in-game mod, built for Minecraft 1.20.1 only. It is not
  a profile: every Fabric version uses the wildcard `fabric` profile (Update 122), and
  no inventory or player feature depends on the mod. Fresh heartbeat (<20 s) gives
  online players, positions and health. Without it the Players page falls back to
  RCON, ping, log names and saved files. The Support card still says live positions
  need the Fabric bridge; that text is out of date for 1.16+ RCON and also contains a
  garbled separator character (`A` + `?` instead of a dot). Cosmetic, frontend not
  changed in Update 86.
- **TPS:** RCON `tick query`, added in 1.20.3. Older servers show no TPS; the Support
  card warns when the detected version is older than 1.20.3.
- **Online live inventory (RCON):** 1.13 and newer via `data get entity` (Inventory,
  EnderItems, Health, foodLevel, XpLevel, playerGameType). On 1.12 that command does
  not exist, so the panel shows the last saved inventory.
- **Online slot set:** one slot at a time over RCON. Version pick: 1.12 and older
  `replaceitem entity <player> slot.<slot> <id> <count>`; 1.13 to 1.16
  `replaceitem entity <player> <slot> <id> <count>`; 1.17 and newer
  `item replace entity <player> <slot> with <id> <count>`; an unknown version is
  refused. Commands are accepted when the server replies with the expected "Replaced"
  text. Not tried on a real pre-1.17 server.
- **Online move, split, collect:** 1.13 and newer online. 1.17 and newer use
  `item replace ... from entity` / `with`, which copies or creates full stacks; 1.13 to
  1.16 read the source slot with `data get` and write with `replaceitem` (clearing with
  `minecraft:air 1`). 1.12 refuses and asks to disconnect the player first: `data get`
  does not exist there and no other live command reports arbitrary inventory slots, so
  there is no safe way to read the source stack (Update 93 review; kept as a refusal
  rather than risk losing or duplicating items). Before 1.17 `replaceitem` can only
  create plain items with no custom name, enchantments or damage, so online move,
  split and collect of a stack with extra data is refused untouched and the player
  disconnects to change it (Update 93 review; kept because the extra data would be
  lost). Collect only gathers plain stacks of the same item. Saved-file editing while
  the player is offline handles all of these versions and preserves extra data. Not
  tried on a real 1.12, 1.13 to 1.16 server.
- **Saved inventory view and edit:** 1.8 and newer, including 26.x. 1.7 and older
  (numeric item ids) are refused. Reads `world/playerdata/<uuid>.dat`, or
  `world/players/data/<uuid>.dat` on 26.1+ layouts. Handles Inventory, EnderItems and
  the 1.21.5+ `equipment` compound (armour and off hand), item format from DataVersion
  3837 (1.20.5+) versus the older `tag` format, and pre-1.13 text ids. Offline editing
  requires the player to be disconnected, copies the original into
  `<dataDir>/playerdata-backups/<server>/`, rewrites the gzip NBT in place keeping the
  file owner, and verifies the result before replacing. The old "1.21.5+ view-only"
  limit was removed in Update 83. On 1.12, enchanted books are read and written with
  numeric enchantment ids under `StoredEnchantments` (Update 122); online giving uses
  the old `give ... <count> <data> <tag>` form, and offline editing no longer writes
  the wrong `ench` key for books.
- **Item search:** scans `usercache.json`, checks up to 30 online players through RCON
  when the server is running, otherwise reads saved files; same 1.8+ gate as inventory.

Not tried: real 1.12.2, 1.13 to 1.16 or 1.21.5/26.x player files or an online server
for the RCON paths. Existing tests use made-up save files.

## Map, biomes and chunk export

- World comes from `level-name` in `server.properties`. Dimensions: Overworld, Nether
  and End. Folder layouts: modern `world/dimensions/minecraft/overworld|the_nether|the_end/region`;
  Paper `world_nether/DIM-1` and `world_the_end/DIM1`; vanilla `world/DIM-1` and
  `world/DIM1`. Modded dimensions are not found.
- Chunk formats: 1.18+ paletted `block_states`; 1.16 to 1.17 `Level` sections; 1.13 to
  1.15 `Palette`/`BlockStates` including long-spanning packing; pre-1.13 numeric
  `Blocks`/`Data`/`Add` and the older `Level.Blocks` layout (common blocks mapped to
  their usual colours, unknown ids get a neutral colour). Incomplete chunks are left
  blank. Since Update 93, 1.13 to 1.15 sections with only a global block-state palette
  (no `Palette` list) are decoded for DataVersions up to 2528 with four tables: up to
  1627 (1.13), 1628 to 1951 (1.13.2 layout, also used for 1.13.1), 1952 to 2224 (1.14.4
  layout, also used for 1.14 to 1.14.3) and 2225 to 2528 (1.15.2 layout, also used for
  1.15 and 1.15.1), using block-state names generated from PrismarineJS/minecraft-data.
  Sections from other DataVersions with that layout, or with block-state ids outside the
  generated table, are skipped; no modded block-state ids are known.
- Biomes view: 1.18+ section biome palettes; 1.15 to 1.17 `Level.Biomes` integer
  arrays; 1.13 to 1.14 256-entry integer arrays; pre-1.13 byte arrays; numeric ids
  mapped to modern biome names. Unknown modded biomes get a different colour per name
  from a hash, not the mod's real map colour. Height is ignored in this view.
- Tile cache is `map/v3`.
- Chunk export: selected chunks are copied byte for byte into a zip of `.mca` region
  files for the Overworld, Nether and End; limit 4096 chunks, coordinates within
  +/-2,000,000. No conversion, so the exported chunks keep the world's original format.

Tested with synthetic region files (including pre-1.13, 1.13 to 1.17, 1.18+ and
global-palette 1.13/1.13.2/1.14.4/1.15.2 sections) and unit tests for the chunk and
biome readers; not tried on a real pre-1.13 world, a real modded dimension or a real
global-palette chunk.

## Item and block pictures

Pictures are drawn from the game jar, mod jars and resource packs. Both old and new
texture folders are accepted (`textures/items`/`textures/blocks` before 1.13 and
`textures/item`/`textures/block` after). Block models give 3D cube pictures; GUI
hearts, food and slot backgrounds use 1.20.2+ sprites or the 1.20.1 `icons.png` layout.
Items whose old texture file has a different name, or has colour variants, may still
have no picture or the wrong tint. Not tried with a real 1.12 modpack/resource set.

## Backups, restore and cloud copies

Restic copies the whole server folder; it is independent of the Minecraft version.
Snapshots carry `server:<id>`; safety snapshots also carry `pre-restore`. Retention keeps
the newest N snapshots per server (`backupKeep` per server, else `resticKeepDaily`, default
7). A restore requires the server stopped, takes a safety backup first, then swaps the
files; cloud restore downloads the copy to a temporary folder, checks it has snapshots
for this server, takes a local safety snapshot, then restores the newest matching
snapshot. Snapshot tags separate servers.

Update 86 fix: when restic exits with status 3 (some files unreadable) it still writes a
partial snapshot. The panel now removes that snapshot immediately with `forget` and says
whether removal worked, so a partial backup is never listed, restored or chosen as the
newest. A safety-backup failure caused by unreadable files now says "permission denied"
and that nothing was changed. Restic runs as `mcpanel`, while the game writes some
world files owner-only; the existing `main` unit drop-in and the `mcserver@.service`
template now repair group read access after stop (the repair line runs as root). It does
not run after a host crash, so the next backup may fail with the permission message
until the server is stopped once or the files are fixed. See `docs/RESTIC.md`.

Stopping or restarting the panel waits for a running cloud upload or restore to finish
before exiting (Update 92); the service unit needs `TimeoutStopSec=13h` or systemd's
default 90 seconds kills it first. See `docs/SYSTEMD.md`.

Restore does not check the snapshot's Minecraft version against the current server.
Restoring a world from an older version into a newer server is left to Minecraft, which
may upgrade or refuse it. Not tried: clicking Restore from a cloud copy again after the
Update 86 fix.

## Files and version-independent features

- **Files:** read, edit (20 MB text limit), upload (4 GB limit), delete, rename and
  Replace (old file kept as `.bak`); path-confined; writes need owner and a stopped
  server. Works the same on every Minecraft version.
- **Logs, live log, chat, crash detection:** read the configured log file and match
  text patterns; crash rules cover wrong Java, out of memory, missing mod dependency,
  incompatible or duplicate mod, mod crash, port in use, EULA, missing/damaged jar,
  world data problems and permissions. No version numbers required; coverage is not
  exhaustive.
- **Accounts, roles, two-step login, audit, alerts, schedules, server cleanup/rebuild,
  MCP access, HTTPS:** no Minecraft-version logic. Rebuild uses the server creation
  rules above.

## Not done / known gaps

1. Modded dimensions on the map.
2. Online move, split and collect on 1.12 (player must disconnect), and items with
   extra data before 1.17 (also needs disconnect); live inventory reading on 1.12
   (needs the 1.13+ `data get` command).
3. 1.13 to 1.15 global-palette map sections (rare).
4. 1.12 item pictures whose texture files were renamed or recoloured.
5. Log4Shell fix is not applied to Vanilla servers made before Update 87.
6. RCON live positions on 1.13 to 1.15 (numeric Dimension), and the outdated Support
   card text / garbled separator.
7. Snapshot versions such as `24w14a` are not accepted by server creation or override.
8. Server creation depends on each loader's current list (for example old Paper,
   Quilt/Forge or new 26.x builds may be absent); the panel does not bundle loaders.
9. Modpacks and chunk export never convert between Minecraft versions.
10. `simulation-distance` is shown on every version even though the game ignores it
    before 1.18.
11. TPS needs 1.20.3 or newer; older servers show none.
12. Datapacks installed before an upgrade (or copied by hand) are listed but the game
    ignores them on 1.12.
13. Owner-reported (2026-12-30, not diagnosed yet): on Paper servers the Map shows no
    terrain for Overworld and End in several versions, only player markers; the paper
    world-layout/region lookup needs checking.
14. Owner-reported (2026-12-30, not diagnosed yet): player inventory feels slow on
    several versions.
15. Owner-reported (2026-12-30, not diagnosed yet): enchanted books of different types
    cannot really be given/placed, and moving an item on some versions leaves it in the
    old slot/on the cursor and can duplicate it (high priority). See the bug list in
    `HANDOFF.md` for details to collect and likely areas.

## Not tried on a real server yet

- 1.12.2 Forge or 1.12.2 Vanilla (owner has none right now).
- 26.x Vanilla with Java 25 (owner has none right now).
- Real 1.12, 1.13 to 1.16, 1.21.5 or 26.x player saves (made-up files only).
- Real pre-1.13 world map/biomes, modded dimension, or global-palette chunk.
- Creating a real 1.12.2 or 26.x server, including Java 25 selection.
- Online slot set / live inventory / move / split / collect on a real pre-1.17 server.
- Retrying **Restore from a cloud copy** after the Update 86 fix (the backup, permission
  repair and all four cloud copies were checked directly).
- Real Modrinth/CurseForge installs for 1.12 or 26.x.
- Version detection from a real world save (`level.dat`), a version folder or a running
  server's reply, and the "Set version" override on such a server (Update 122).
- Giving an enchanted book to an online player, or editing one in a saved inventory,
  on a real 1.12.2 server (automatic tests only, Update 122).

When a feature fails on a real version, note the Minecraft version, loader, the page
and action, and the panel or server error line; that is enough to trace it.
