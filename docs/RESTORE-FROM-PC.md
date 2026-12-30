# Restore from the PC backup

Tested 2026-12-24: unpack of all three servers, and start/stop of the `main` world with plain `server.jar`
on port 25599. Not tested: player join, Fabric/Quilt loaders, the other two worlds, restoring over a live folder.
Never touch Crafty (port 25565).

## Contents
`sets\<time>\core.tar.gz` and `regions.tar.gz` (same set), plus the `extras-*.tar.gz` named in that set's
`manifest.txt`. Each unpacks to one folder per server (`main`, `55`, `quilt-test`).
Not included: `libraries`, `versions`, `eula.txt`, systemd units, panel config and users.

## Steps
1. PC: upload the three files to `~/restore-test/` on the server (scp).
2. Server: `cd ~/restore-test && for f in *.tar.gz; do tar xzf $f || echo FAILED $f; done`
3. Try it first on a spare port: set `server-port=25599`, `server-ip=127.0.0.1`, `enable-rcon=false`,
   write `eula=true` to `eula.txt`, run the server jar.
4. To replace a real server: stop it in the panel, rename its folder to `<name>.old` (do not delete it),
   copy the restored folder in with the same owner, group and permissions, then add `eula.txt`.
5. Fabric/Quilt/Forge: reinstall the same loader version (its installer downloads `libraries`), then start.
