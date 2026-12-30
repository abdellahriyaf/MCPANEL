# Compatibility and support tiers

mcpanel is a control panel for Minecraft Java server processes, not a Minecraft distribution. There is no game-version lock on the panel. Server compatibility is separated into three tiers:

- **Core:** controls a configured systemd unit, reads configured logs and server files, sends only profile-allowlisted stdin commands, uses Restic backups, shows host/process metrics, manages panel accounts, and exposes the existing read-only MCP stdio tools. Core does not need to understand the game version, loader, mods, or plugins.
- **Aware:** adds read-only recognition of a server family/version and the profile-specific mod/plugin directory, metadata, log events, recent players, Java expectation, and an inventory parser only where its data format is declared known. Modrinth filters use the detected loader and Minecraft version.
- **Bridge (optional):** an in-game integration may provide fresher live player telemetry. It is not required for Core or Aware operation. The current optional bridge is only the Fabric server mod.

An unrecognized installation falls back to **Core** with an explicit confidence note. The detector never silently invents a loader or version. Empty `loader` and `mcVersion` config fields mean auto-detect; non-empty values are owner overrides. The detector reads bounded files and metadata only. It does not execute server JARs, mod code, Java installers, or metadata parsers.

## Current profiles

| Profile / family | Aware recognition | Metadata / log parsers | Player-data reader | Bridge | Current label |
|---|---|---|---|---|---|
| Unknown / Core fallback | No; deliberate fallback | Common anchored console allowlist; unknown log profile | None | None | `unsupported` for loader-specific awareness; Core functions remain available |
| Vanilla Java server | Generic `server.jar`, version files/logs | Vanilla log patterns | None | None | `best-effort` |
| Fabric, any version | Fabric library/launcher/log markers | `fabric.mod.json`; common log patterns | None unless exact profile is present | None | `best-effort` |
| Fabric 1.20.1 | Exact owner profile / Fabric markers plus 1.20.1 evidence or config override | `fabric.mod.json`; join/leave/chat/done/stop patterns | Java player NBT parser scoped to this profile | Optional Fabric bridge | `best-effort` |
| Quilt | Quilt library/launcher/log markers | `quilt.mod.json` | None | None | `best-effort` |
| Forge | Forge library/log markers | `META-INF/mods.toml`, legacy `mcmod.info` | None | None | `best-effort` |
| NeoForge | NeoForge library/log markers | `META-INF/neoforge.mods.toml` | None | None | `best-effort` |
| Paper family (Paper, Purpur, Folia, Spigot, Bukkit) | Paper-family log/JAR/plugin metadata | `plugin.yml`, `paper-plugin.yml` | None | None | `best-effort` |

**No profile is labelled `verified` in this delivery.** The profile selection, parser, and API behaviors were exercised with synthetic fixture files and JARs. This environment did not run an actual Minecraft process under systemd, restore a real server backup, compile/load the Fabric mod, test ARM64, or execute the compatibility matrix. The owner's Fabric 1.20.1 / Java 17 / Ubuntu ARM64 machine remains the primary real-world test profile, not a claim of verification.

## Detection and limits

Detection reads `version.json`, `server.properties` presence (not as a version oracle), loader library markers, launcher JAR names, up to 80 lines / 256 KiB of `logs/latest.log`, and a bounded number/size of metadata JARs in `mods/` or `plugins/`. Known JAR metadata is read under strict archive, entry-count, and metadata-size limits. Unknown/corrupt JARs are ignored or reported safely; nothing is extracted or executed. JAR filename version hints are explicitly described as low confidence.

The Java major version is taken from a startup log marker or, for a running service, from a versioned executable path exposed through `/proc/<pid>/exe`. If neither contains a trustworthy version marker, the UI says `not detected`; mcpanel never installs or upgrades Java. The profile's Java range remains informational.

Saved inventories are read across many versions and server types; see `VERSIONS.md` for what has been tested. Plugin/mod metadata is a read-only parser, not a compatibility or malware verdict.

The Fabric bridge listener is separate from the public web listener and binds to loopback only. The heartbeat listener is not mounted on the public HTTP mux. The bridge should remain optional until its Gradle build and a disposable in-game test are completed.

## How to improve a label

A profile may be changed to `verified` only after realistic or real installations exercise detection, status, process lifecycle, console FIFO, profile log parsing, mod/plugin listing, inventory (if declared), backup/restore, and applicable bridge behavior on the stated OS/architecture. Record exact server and Java versions, loader build, and test logs in a reviewed change. Synthetic parser fixtures alone are not end-to-end verification.

## Disposable smoke runner

`scripts/compat-smoke.sh` is a test-time harness, not an installer. It downloads the Vanilla 1.20.1 and current Vanilla server JARs from Mojang's version manifest, a Fabric 1.20.1 server launcher from Fabric Meta, the current Paper server JAR from PaperMC, and a pinned Forge 1.20.1 installer as a best-effort target. The workflow downloads Java 17, 21, and 25 runtimes, then selects the runtime major declared by Mojang metadata. It creates a disposable server directory, writes the EULA file only after the operator explicitly supplies `ACCEPT_MOJANG_EULA=YES`, binds test servers to loopback, starts each server with a FIFO for stdin, sends the allow-listed `list` command, stops it, checks startup/stop log markers, and tests a local Restic backup/restore sentinel.

Run it on a disposable Linux machine after reviewing and accepting the Minecraft EULA. 

```sh
sudo apt-get install -y curl jq restic
# Install Java 17, 21 and 25 (or set JAVA_HOME_17_X64 / JAVA_HOME_21_X64 / JAVA_HOME_25_X64).
ACCEPT_MOJANG_EULA=YES KEEP_SMOKE=1 scripts/compat-smoke.sh
```

It is intentionally **not run in this sandbox**: doing so would download and launch Minecraft server software, and no EULA acceptance was supplied here. The CI workflow never accepts the Minecraft EULA on the repository owner’s behalf; Go vet/tests still run when the smoke step is skipped. The harness runs server JARs as child processes, not as systemd units and not through the mcpanel web UI. Therefore it does not replace the separate owner-side systemd, polkit, FIFO, mcpanel backup/restore, and bridge-heartbeat staging checklist in `REPORT.md`. Forge installer/start failures are reported as best-effort warnings; the Vanilla, Fabric, and Paper paths are required targets.

For what has actually run on a real server, see [COMPATIBILITY-RESULTS.md](COMPATIBILITY-RESULTS.md). Where the two differ, that file is right.
