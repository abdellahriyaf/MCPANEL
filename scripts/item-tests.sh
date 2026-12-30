#!/usr/bin/env bash
# Item test on throwaway servers (Vanilla, Fabric, Paper, Forge, NeoForge, Quilt) with a robot player. Run from the
# project folder, without sudo, after test-servers.sh has passed.
#   ACCEPT_MOJANG_EULA=YES bash scripts/item-tests.sh [version ...]
# Choose server types with LOADERS, for example LOADERS="paper forge".
# Only uses ~/mcpanel-testservers and ports 25590/25591 on 127.0.0.1.
set -u
die() { echo "STOP: $*" >&2; exit 1; }
[ "${ACCEPT_MOJANG_EULA:-}" = YES ] || die "read https://www.minecraft.net/eula, then add ACCEPT_MOJANG_EULA=YES"
[ "$(id -u)" != 0 ] || die "do not use sudo"
for c in curl jq sha1sum sha256sum ss go tar xz openssl; do command -v "$c" >/dev/null || die "missing program: $c"; done

SRC="$(cd "$(dirname "$0")/.." && pwd)"
ROOT="$HOME/mcpanel-testservers"
PORT=25590 RPORT=25591
get() { curl -fsSL --retry 5 --retry-all-errors --connect-timeout 30 --max-time 600 -A "mcpanel-item-tests/1.0" "$@"; }
mkdir -p "$ROOT/bot" || die "cannot create $ROOT"

case "$(uname -m)" in aarch64) arch=arm64 ;; x86_64) arch=x64 ;; *) die "unsupported processor" ;; esac
if [ ! -x "$ROOT/node/bin/node" ]; then
  echo "Getting Node.js for the robot (kept inside the test folder) ..."
  base=https://nodejs.org/dist/latest-v22.x
  line="$(get $base/SHASUMS256.txt | grep "linux-$arch.tar.xz\$")" || die "cannot find Node.js"
  file="${line##* }"
  get "$base/$file" -o "$ROOT/$file" || die "cannot download Node.js"
  (cd "$ROOT" && echo "$line" | sha256sum -c --status) || die "Node.js download is damaged"
  mkdir -p "$ROOT/node" && tar xJf "$ROOT/$file" -C "$ROOT/node" --strip-components=1 || die "cannot unpack Node.js"
  rm -f "$ROOT/$file"
fi
export PATH="$ROOT/node/bin:$PATH"
if [ ! -d "$ROOT/bot/node_modules/mineflayer" ]; then
  echo "Installing the robot player ..."
  (cd "$ROOT/bot" && npm install --ignore-scripts --no-audit --no-fund mineflayer@4.39.1 >npm.log 2>&1) || die "robot install failed, see $ROOT/bot/npm.log"
fi
cp "$SRC/scripts/item-bot.js" "$ROOT/bot/"
echo "Preparing the panel's item code ..."
(cd "$SRC/backend" && go test -c -o "$ROOT/compat.test" ./internal/compat) || die "cannot build the test"

manifest="$(get https://piston-meta.mojang.com/mc/game/version_manifest_v2.json)" || die "cannot download the version list"
[ $# -gt 0 ] || set -- 1.12.2 1.16.5 1.20.1 1.21.1 1.21.11 26.1.2

spid="" bpid=""
stop_bot() { [ -n "$bpid" ] && kill "$bpid" 2>/dev/null && wait "$bpid" 2>/dev/null; bpid=""; }
stop_server() {
  [ -n "$spid" ] || return 0
  kill "$spid" 2>/dev/null; wait "$spid" 2>/dev/null; spid=""
}
trap 'stop_bot; stop_server' EXIT
trap 'exit 130' INT TERM

start_server() {
  : >"$dir/test.log"
  (cd "$dir" && exec nice -n 10 "$java" -Xms512M -Xmx2G "${jargs[@]}" nogui </dev/null >test.log 2>&1) &
  spid=$!
  for ((i = 0; i < 450; i++)); do
    grep -q 'RCON running' "$dir/test.log" && grep -q 'Done (' "$dir/test.log" && return 0
    kill -0 "$spid" 2>/dev/null || return 1
    sleep 2
  done
  return 1
}
join() { # expected text, or empty for any
  : >"$dir/bot.log"
  (cd "$ROOT/bot" && exec node item-bot.js "$botv" $PORT >"$dir/bot.log" 2>&1) &
  bpid=$!
  for ((i = 0; i < 60; i++)); do
    grep -q "^HOLDS ${1:-}" "$dir/bot.log" && return 0
    kill -0 "$bpid" 2>/dev/null || return 1
    sleep 1
  done
  return 1
}
panel() { # step
  COMPAT_DIR="$dir" COMPAT_UUID="$uuid" COMPAT_STEP="$1" COMPAT_HOW="$how" \
    "$ROOT/compat.test" -test.run TestLive -test.v >"$dir/panel-$1.log" 2>&1
}
why() { grep -m1 'live_test.go' "$dir/panel-$1.log" | sed 's/^ *live_test.go:[0-9]*: //' | cut -c1-200; }

# Puts the chosen server in $dir and sets jargs. Returns 2 if that type has no
# build for the version, 1 if something went wrong.
jarfile() { get "$1" -o "$2" || { reason="download failed"; return 1; }; }
installer() { # args for java -jar; tried three times, as library downloads can time out
  local try
  for try in 1 2 3; do
    (cd "$dir" && timeout 900 "${ijava:-$java}" -jar "$@" >install.log 2>&1) && return 0
    echo "  install try $try failed"
    sleep 10
  done
  reason="server install failed (see install.log)"; return 1
}
find_launch() { # path of unix_args.txt, else the Forge jar
  local a j
  a="$(cd "$dir" && find libraries -name unix_args.txt 2>/dev/null | head -n1)"
  if [ -n "$a" ]; then jargs=("@$a"); return 0; fi
  j="$(cd "$dir" && ls forge-*.jar 2>/dev/null | grep -v installer | head -n1)"
  [ -n "$j" ] || { reason="cannot find how to start the server"; return 1; }
  jargs=(-jar "$j")
}
install_server() {
  local v="$1" sum x f all n
  jargs=(-jar server.jar)
  ijava=""
  case "$loader" in
  vanilla)
    sum="$(jq -r .downloads.server.sha1 <<<"$meta")"
    jarfile "$(jq -r .downloads.server.url <<<"$meta")" "$dir/server.jar" || return 1
    echo "$sum  $dir/server.jar" | sha1sum -c --status || { reason="download is damaged"; return 1; } ;;
  fabric)
    x="$(get "https://meta.fabricmc.net/v2/versions/loader/$v" | jq -r '([.[]|select(.loader.stable)][0] // .[0]).loader.version // empty')"
    [ -n "$x" ] || return 2
    f="$(get https://meta.fabricmc.net/v2/versions/installer | jq -r '[.[]|select(.stable)][0].version')"
    jarfile "https://meta.fabricmc.net/v2/versions/loader/$v/$x/$f/server/jar" "$dir/server.jar" || return 1 ;;
  quilt)
    x="$(get "https://meta.quiltmc.org/v3/versions/loader/$v" | jq 'length')"
    [ "${x:-0}" -gt 0 ] || return 2
    x="$(get https://meta.quiltmc.org/v3/versions/installer | jq -r '.[0].url // empty')"
    jarfile "$x" "$dir/quilt-installer.jar" || return 1
    ijava="$(find /usr/lib/jvm/java-17-openjdk-*/bin/java 2>/dev/null | head -n1)" # the installer needs 17+
    [ -n "$ijava" ] || { reason="Java 17 is not installed"; return 1; }
    installer quilt-installer.jar install server "$v" --download-server --install-dir="$dir" || return 1
    jargs=(-jar quilt-server-launch.jar) ;;
  paper)
    x="$(get "https://fill.papermc.io/v3/projects/paper/versions/$v/builds" | jq -c '([.[]|select(.channel=="STABLE")][0] // .[0]).downloads."server:default" // empty')"
    [ -n "$x" ] || return 2
    jarfile "$(jq -r .url <<<"$x")" "$dir/server.jar" || return 1
    echo "$(jq -r .checksums.sha256 <<<"$x")  $dir/server.jar" | sha256sum -c --status || { reason="download is damaged"; return 1; } ;;
  forge)
    x="$(get https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json | jq -r --arg v "$v" '.promos[$v+"-recommended"] // .promos[$v+"-latest"] // empty')"
    # 1.12.2: the recommended build failed to install, so take the newest one
    [ "$v" != 1.12.2 ] || x="$(get https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json | jq -r '.promos["1.12.2-latest"] // empty')"
    [ -n "$x" ] || return 2
    f="https://maven.minecraftforge.net/net/minecraftforge/forge/$v-$x/forge-$v-$x-installer.jar"
    jarfile "$f" "$dir/installer.jar" || return 1
    echo "$(get "$f.sha1")  $dir/installer.jar" | sha1sum -c --status || { reason="download is damaged"; return 1; }
    installer installer.jar --installServer || return 1
    find_launch || return 1 ;;
  neoforge)
    case "$v" in
      1.21.1) n='21.1.' ;; 1.21.11) n='21.11.' ;; 26.*) n="$v." ;;
      *) return 2 ;; # no NeoForge for 1.12-1.16; 1.20.1 is an older, separate build
    esac
    all="$(get https://maven.neoforged.net/api/maven/versions/releases/net/neoforged/neoforge)" || { reason="cannot list NeoForge builds"; return 1; }
    x="$(jq -r --arg p "$n" '[.versions[]|select(startswith($p))] as $a | ([$a[]|select(test("beta|alpha")|not)]|last) // ($a|last) // empty' <<<"$all")"
    [ -n "$x" ] || return 2
    f="https://maven.neoforged.net/releases/net/neoforged/neoforge/$x/neoforge-$x-installer.jar"
    jarfile "$f" "$dir/installer.jar" || return 1
    echo "$(get "$f.sha1")  $dir/installer.jar" | sha1sum -c --status || { reason="download is damaged"; return 1; }
    installer installer.jar --installServer || return 1
    find_launch || return 1 ;;
  *) reason="unknown server type"; return 1 ;;
  esac
}

run_one() {
  local v="$1" url major mode=creative peace=peaceful
  dir="$ROOT/items-$loader-$v" botv="$v" how=itemreplace
  case "$v" in
    1.12*) how=replaceitemslot mode=1 peace=0 ;;
    1.1[3-6]*) how=replaceitem ;;
    26.1*) botv=26.1 ;;
  esac
  url="$(jq -r --arg v "$v" '.versions[]|select(.id==$v)|.url' <<<"$manifest")"
  [ -n "$url" ] || { reason="unknown version"; return 1; }
  meta="$(get "$url")" || { reason="cannot download version details"; return 1; }
  major="$(jq -r '.javaVersion.majorVersion // 8' <<<"$meta")"
  java="$(find /usr/lib/jvm/java-"$major"-openjdk-*/ -path '*/bin/java' 2>/dev/null | head -n1)"
  [ -n "$java" ] || { reason="Java $major is not installed"; return 1; }
  [ "$(awk '/MemAvailable/ {print int($2/1024)}' /proc/meminfo)" -ge 4000 ] || { reason="less than 4 GB of memory free"; return 1; }
  [ -z "$(ss -Htln "( sport = :$PORT or sport = :$RPORT )")" ] || { reason="test port is in use"; return 1; }
  rm -rf -- "$ROOT/items-$loader-$v" && mkdir -p "$dir" || { reason="cannot prepare folder"; return 1; }
  install_server "$v" || return $?
  echo eula=true >"$dir/eula.txt"
  (umask 077; printf '%s\n' server-ip=127.0.0.1 server-port=$PORT online-mode=false enforce-secure-profile=false \
    enable-rcon=true rcon.port=$RPORT "rcon.password=$(openssl rand -hex 16)" broadcast-rcon-to-ops=false \
    gamemode=$mode difficulty=$peace level-type=flat max-players=2 max-tick-time=-1 view-distance=4 \
    pause-when-empty-seconds=-1 >"$dir/server.properties")

  start_server || { reason="server did not start"; return 1; }
  join "" || { reason="robot could not join (see bot.log)"; return 1; }
  sleep 3
  uuid="$(jq -r '.[]|select(.name=="PanelBot")|.uuid' "$dir/usercache.json" 2>/dev/null | head -n1)"
  [ -n "$uuid" ] || { reason="cannot find the robot's id"; return 1; }
  panel give || { reason="give: $(why give)"; return 1; }
  sleep 2
  grep -q '^HOLDS diamond:5 ' "$dir/bot.log" || { reason="give: the player did not receive the item"; return 1; }
  stop_bot
  sleep 5
  panel edit || { reason="edit: $(why edit)"; return 1; }
  stop_server
  start_server || { reason="server did not restart"; return 1; }
  join "diamond:5 golden_apple:3" || { reason="after restart the player does not hold both items: $(tail -n1 "$dir/bot.log" | cut -c1-120)"; return 1; }
  stop_bot
  sleep 5
  panel reread || { reason="read after restart: $(why reread)"; return 1; }
}

failed=0
out="$ROOT/item-results.txt"
: >"$out"
report() { echo "$*" | tee -a "$out"; }
for loader in ${LOADERS:-vanilla fabric paper forge neoforge quilt}; do
  for v in "$@"; do
    case "$loader:$v" in
      fabric:1.12*|quilt:1.12*|neoforge:1.1[2-9]*|neoforge:1.20.1) report "SKIP  $loader $v  (no such server for this version)"; continue ;;
    esac
    echo "Testing $loader $v ..."
    reason=""
    run_one "$v"; rc=$?
    stop_bot; stop_server
    case $rc in
      0) report "PASS  $loader $v"; rm -rf -- "$ROOT/items-$loader-$v" ;;
      2) report "SKIP  $loader $v  (no build for this version)" ;;
      *) report "FAIL  $loader $v  $reason"; failed=1; rm -f "$ROOT/items-$loader-$v/server.properties" ;;
    esac
  done
done
printf '\n'; cat "$out"
exit $failed
