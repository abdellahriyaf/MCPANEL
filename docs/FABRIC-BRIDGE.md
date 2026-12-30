# Fabric bridge installation and protocol

## Status and compatibility target

The repository contains a Java Fabric server-side mod and a Go receiver/protocol implementation. The intended owner profile is Minecraft `1.20.1` on Java `17`; the bridge build target is retargeted accordingly. The mod build remains unverified until Gradle compiles it and a disposable Fabric 1.20.1 server loads it.

## Build

Install Java 17 and Gradle 8.6 or newer, then generate the wrapper and build:

```sh
cd fabric-bridge
gradle wrapper --gradle-version 8.6
./gradlew --no-daemon clean build
```

The wrapper is not present in this archive because Gradle was not installed in the build sandbox; run these commands on a trusted Gradle-enabled build machine and commit the generated wrapper files after review. Once generated, prefer `./gradlew` for repeatable builds.

The output should appear under `fabric-bridge/build/libs/`. Verify the JAR and its metadata locally before adding it to a disposable server. The wrapper bootstrap is not included unless it was generated and verified on a Gradle-enabled host.

## Configuration

Set the following environment variables in the Minecraft service's protected environment file:

- `MCPANEL_BRIDGE_TOKEN`: random shared secret, 32–256 characters.
- `MCPANEL_SERVER_ID`: must match the panel instance ID.
- `MCPANEL_BRIDGE_URL`: optional; defaults to `http://127.0.0.1:8081/internal/bridge/v1/heartbeat`.
- Remote HTTP endpoints are not supported by the panel receiver. For a remote server, create an explicitly managed SSH tunnel that terminates at the panel host loopback listener; do not publish the bridge port or route it through the browser reverse proxy.

Configure `bridgeListen` as `127.0.0.1:8081` (the default) and `bridgeTokenFile` to the same token, mode `0600` or stricter. The heartbeat route is served by a dedicated loopback-only listener and is not registered on the browser-facing listener. A browser reverse proxy therefore cannot expose the route by forwarding `/internal/`; its upstream connection to the main listener receives 404. For a remote Minecraft host, use a separately reviewed SSH local/remote forwarding arrangement that makes the receiver reachable only through the panel host loopback. Never bind `bridgeListen` to a non-loopback interface.

## Protocol v1

The mod sends an HTTP `POST` to `/internal/bridge/v1/heartbeat` every 100 server ticks with `Authorization: Bearer <token>` and JSON containing:

- `protocol` (integer `1`), `serverId`, `minecraftVersion`, `sentAt` (RFC3339), and monotonic `ticks`;
- `online`, `maxPlayers`; and
- `players[]` with UUID, name, dimension, x/y/z, health, food and XP level.

The Go receiver checks bearer token in constant time, server identity/version, timestamp freshness (±30 seconds), counts, player IDs/names, bounds on numeric fields, duplicate UUIDs, JSON size, unknown fields and replay/out-of-order heartbeat timestamps. Only fresh data (20 seconds) is shown as live. On disconnect/restart, data ages out and the regular server-list ping is used as a fallback.

The mod has no command, RCON, filesystem, inventory-edit, or process-control channel. Player positions and stats are sensitive operational telemetry; keep network routing private and only expose the player panel to authorized users. The bridge protocol itself is tested on the Go side; the Java side has not yet been compiled or exercised against an actual Fabric server.
