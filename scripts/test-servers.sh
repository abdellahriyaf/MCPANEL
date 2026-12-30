#!/usr/bin/env bash
# Starts throwaway vanilla servers one at a time and checks each can start,
# answer "list" and stop. Run as your normal user, NOT with sudo.
# It only uses ~/mcpanel-testservers and port 25590 on this machine (127.0.0.1).
#   ACCEPT_MOJANG_EULA=YES bash test-servers.sh            (all versions)
#   ACCEPT_MOJANG_EULA=YES bash test-servers.sh 1.21.1     (one version)
set -u

die() { echo "STOP: $*" >&2; exit 1; }
[ "${ACCEPT_MOJANG_EULA:-}" = YES ] || die "read https://www.minecraft.net/eula, then add ACCEPT_MOJANG_EULA=YES"
[ "$(id -u)" != 0 ] || die "do not use sudo"
for c in curl jq sha1sum ss mkfifo; do command -v "$c" >/dev/null || die "missing program: $c"; done

ROOT="$HOME/mcpanel-testservers"
PORT=25590
MANIFEST=https://piston-meta.mojang.com/mc/game/version_manifest_v2.json
get() { curl -fsSL --retry 3 --max-time 600 "$@"; }
free_mb() { awk '/MemAvailable/ {print int($2/1024)}' /proc/meminfo; }

mkdir -p "$ROOT" || die "cannot create $ROOT"
manifest="$(get "$MANIFEST")" || die "cannot download the version list"
if [ $# -gt 0 ]; then versions=("$@"); else
  latest="$(jq -r .latest.release <<<"$manifest")"
  versions=(1.12.2 1.16.5 1.20.1 1.21.1 1.21.11 "$latest")
fi

pid=""
finish() { [ -n "$pid" ] && kill "$pid" 2>/dev/null && wait "$pid" 2>/dev/null; pid=""; }
trap finish EXIT
trap 'exit 130' INT TERM

run_one() {
  local v="$1" dir="$ROOT/$1" url meta major java sum ok=0 i
  url="$(jq -r --arg v "$v" '.versions[]|select(.id==$v)|.url' <<<"$manifest")"
  [ -n "$url" ] || { reason="unknown version"; return 1; }
  meta="$(get "$url")" || { reason="cannot download version details"; return 1; }
  major="$(jq -r '.javaVersion.majorVersion // 8' <<<"$meta")"
  java="$(ls -d /usr/lib/jvm/java-"$major"-openjdk-*/ 2>/dev/null | head -n1)"
  java="${java:+$(find "$java" -path '*/bin/java' | head -n1)}"
  [ -n "$java" ] || { reason="Java $major is not installed"; return 1; }
  [ "$(free_mb)" -ge 4000 ] || { reason="less than 4 GB of memory free"; return 1; }
  [ "$(df -Pm "$ROOT" | awk 'NR==2 {print $4}')" -ge 5000 ] || { reason="less than 5 GB of disk free"; return 1; }
  [ -z "$(ss -Htln "sport = :$PORT")" ] || { reason="port $PORT is in use"; return 1; }
  mkdir -p "$dir"
  sum="$(jq -r .downloads.server.sha1 <<<"$meta")"
  if ! echo "$sum  $dir/server.jar" | sha1sum -c --status 2>/dev/null; then
    get "$(jq -r .downloads.server.url <<<"$meta")" -o "$dir/server.jar" || { reason="download failed"; return 1; }
    echo "$sum  $dir/server.jar" | sha1sum -c --status || { reason="download is damaged"; return 1; }
  fi
  echo eula=true >"$dir/eula.txt"
  printf '%s\n' server-ip=127.0.0.1 server-port=$PORT online-mode=false enable-rcon=false \
    enable-query=false max-players=2 max-tick-time=-1 view-distance=4 >"$dir/server.properties"
  rm -f "$dir/in" "$dir/test.log"
  mkfifo "$dir/in"
  exec 9<>"$dir/in"
  (cd "$dir" && exec nice -n 10 "$java" -Xms512M -Xmx2G -jar server.jar nogui <in >test.log 2>&1 9>&-) &
  pid=$!
  for ((i = 0; i < 600; i += 2)); do
    grep -q 'Done (' "$dir/test.log" 2>/dev/null && { ok=1; break; }
    kill -0 "$pid" 2>/dev/null || break
    sleep 2
  done
  [ $ok = 1 ] || { reason="did not finish starting"; return 1; }
  echo list >&9
  ok=0
  for ((i = 0; i < 30; i++)); do
    grep -q 'players online' "$dir/test.log" && { ok=1; break; }
    sleep 1
  done
  [ $ok = 1 ] || { reason="did not answer the list command"; return 1; }
  echo stop >&9
  for ((i = 0; i < 120; i++)); do kill -0 "$pid" 2>/dev/null || break; sleep 1; done
  kill -0 "$pid" 2>/dev/null && { reason="did not stop"; return 1; }
  wait "$pid" || { reason="stopped with an error"; return 1; }
  pid=""
}

failed=0
results=()
for v in "${versions[@]}"; do
  echo "Testing $v ..."
  reason=""
  start=$SECONDS
  if run_one "$v"; then results+=("PASS  $v  ($((SECONDS - start))s)"); else
    results+=("FAIL  $v  $reason (log: $ROOT/$v/test.log)"); failed=1
  fi
  finish
  exec 9>&-
done
printf '\n'; printf '%s\n' "${results[@]}" | tee "$ROOT/results.txt"
exit $failed
