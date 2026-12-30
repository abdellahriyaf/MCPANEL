# What really ran (Agent C, 2026-12-30)

Server: the owner's Ubuntu ARM64 machine, throwaway servers, robot player (`scripts/item-tests.sh`).

"Pass" means: the panel gave one plain item to the online player, edited one slot while the player was offline, and after a server restart the player held both and the panel read both.

| Version run (group) | Vanilla | Fabric | Paper | Forge | NeoForge | Quilt |
|---|---|---|---|---|---|---|
| 1.12.2 (1.12) | Pass | no such server | Pass | Pass | no such server | no such server |
| 1.16.5 (1.13-1.16) | Pass | Pass | Pass | Pass | no such server | Pass |
| 1.20.1 (1.17-1.20.4) | Pass | Pass | Pass | Pass | not run | Pass |
| 1.21.1 (1.20.5-1.21.4) | Pass | Pass | Pass | Pass | Pass | Pass |
| 1.21.11 (1.21.5-1.21.11) | Pass | Pass | Pass | Pass | Pass | Pass |
| 26.1.2 (26.x) | Pass | Pass | Pass | Pass | Pass | Pass |

- NeoForge 1.20.1 exists as an older, separate build; the script does not install it.
- Forge 1.12.2: the newest build was used (the recommended one failed to install) and needed a second try.
- 26.4.1: vanilla starts; items not tested (the robot cannot join it).
- No mods or plugins were installed.
- Not tested anywhere: potions, enchanted books, effects, moving or splitting stacks, armour, ender chest, boxes and bundles, items with extra data.
- Other versions inside a group were not run.
