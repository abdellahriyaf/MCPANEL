#!/usr/bin/env bash
# Terrain pre-generation trial on a throwaway Fabric server with Chunky.
# Only uses ~/mcpanel-testservers/pregen and port 25590 on 127.0.0.1. No sudo.
#   ACCEPT_MOJANG_EULA=YES bash pregen-spike.sh
set -u
die() { echo "STOP: $*" >&2; exit 1; }
[ "${ACCEPT_MOJANG_EULA:-}" = YES ] || die "read https://www.minecraft.net/eula, then add ACCEPT_MOJANG_EULA=YES"
[ "$(id -u)" != 0 ] || die "do not use sudo"
for c in curl jq sha1sum ss mkfifo; do command -v "$c" >/dev/null || die "missing program: $c"; done

V=1.20.1 RADIUS=500 PORT=25590
DIR="$HOME/mcpanel-testservers/pregen"
get() { curl -fsSL --retry 3 --max-time 600 -A mcpanel-test "$@"; }
java="$(find /usr/lib/jvm/java-17-openjdk-*/bin/java 2>/dev/null | head -n1)"
[ -n "$java" ] || die "Java 17 is not installed"
[ "$(awk '/MemAvailable/ {print int($2/1024)}' /proc/meminfo)" -ge 6000 ] || die "less than 6 GB of memory free"
mkdir -p "$DIR/mods" || die "cannot create $DIR"
[ "$(df -Pm "$DIR" | awk 'NR==2 {print $4}')" -ge 10000 ] || die "less than 10 GB of disk free"
[ -z "$(ss -Htln "sport = :$PORT")" ] || die "port $PORT is in use"
cd "$DIR" || die "cannot open $DIR"

# Start from an empty world every time, so the numbers mean the same thing.
rm -rf -- "$DIR/world" "$DIR/config/chunky" "$DIR/config/chunky.json" "$DIR"/mods/*.jar "$DIR/in" "$DIR/test.log"

loader="$(get https://meta.fabricmc.net/v2/versions/loader/$V | jq -r '[.[]|select(.loader.stable)][0].loader.version // .[0].loader.version')"
installer="$(get https://meta.fabricmc.net/v2/versions/installer | jq -r '[.[]|select(.stable)][0].version')"
get "https://meta.fabricmc.net/v2/versions/loader/$V/$loader/$installer/server/jar" -o server.jar || die "cannot download the Fabric server"
for m in chunky fabric-api; do
  f="$(get "https://api.modrinth.com/v2/project/$m/version?loaders=%5B%22fabric%22%5D&game_versions=%5B%22$V%22%5D" | jq -c '[.[]|select(.version_type=="release")][0].files | (map(select(.primary))[0] // .[0])')"
  get "$(jq -r .url <<<"$f")" -o "mods/$m.jar" || die "cannot download $m"
  echo "$(jq -r .hashes.sha1 <<<"$f")  mods/$m.jar" | sha1sum -c --status || die "$m download is damaged"
done

echo eula=true >eula.txt
printf '%s\n' server-ip=127.0.0.1 server-port=$PORT online-mode=false enable-rcon=false enable-query=false \
  max-players=2 max-tick-time=-1 level-seed=12345 >server.properties
mkfifo in
exec 9<>in
# Two processor cores at most, so the live server keeps the others.
nice -n 19 "$java" -Xms1G -Xmx4G -XX:ActiveProcessorCount=2 -jar server.jar nogui <in >test.log 2>&1 9>&- &
pid=$!
trap 'kill $pid 2>/dev/null; wait $pid 2>/dev/null' EXIT
trap 'exit 130' INT TERM
wait_for() { # text, seconds
  local end=$((SECONDS + $2))
  until grep -q "$1" test.log 2>/dev/null; do
    kill -0 $pid 2>/dev/null && [ $SECONDS -lt $end ] || die "no \"$1\" seen; send me $DIR/test.log"
    sleep 2
  done
}
world_kb() { du -sk "$DIR/world" | cut -f1; }

echo "Starting Fabric $V ..."
wait_for 'Done (' 900
echo "save-all flush" >&9
wait_for 'Saved the game' 300
before=$(world_kb)
printf '%s\n' "chunky center 0 0" "chunky radius $RADIUS" "chunky start" >&9
start=$SECONDS
echo "Generating terrain (this stops by itself; limit 1 hour) ..."
shown=$SECONDS
until grep -q 'Task finished' test.log; do
  kill -0 $pid 2>/dev/null || die "the server stopped; send me $DIR/test.log"
  [ $((SECONDS - start)) -lt 3600 ] || die "not finished after 1 hour; send me $DIR/test.log"
  if [ $((SECONDS - shown)) -ge 30 ]; then grep 'Task running' test.log | tail -n1; shown=$SECONDS; fi
  sleep 2
done
took=$((SECONDS - start))
printf '%s\n' "save-all flush" >&9
sleep 20
after=$(world_kb)
echo stop >&9
wait $pid
{
  echo "Fabric $V, radius $RADIUS blocks, 2 cores"
  grep 'Task finished' test.log | tail -n1 | sed 's/.*Task finished/Task finished/'
  echo "Time: ${took}s"
  echo "World size before: $((before / 1024)) MB, after: $((after / 1024)) MB, added: $(((after - before) / 1024)) MB"
  echo "Server fell behind: $(grep -c "Can't keep up" test.log) times"
} | tee "$DIR/results.txt"
