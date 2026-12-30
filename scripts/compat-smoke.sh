#!/usr/bin/env bash
# Disposable compatibility smoke test. Downloads are performed only when this
# script is explicitly run; no server jars are stored in the repository.
set -Eeuo pipefail

if [[ "${ACCEPT_MOJANG_EULA:-}" != "YES" ]]; then
  echo "Refusing to start Minecraft servers. Review https://www.minecraft.net/eula and set ACCEPT_MOJANG_EULA=YES only after accepting it." >&2
  exit 2
fi
if [[ "$(id -u)" == "0" ]]; then
  echo "Run this smoke test as an unprivileged user, not root." >&2
  exit 2
fi
for cmd in curl jq java restic sha256sum mkfifo; do
  command -v "$cmd" >/dev/null || { echo "Missing command: $cmd" >&2; exit 2; }
done

SCRIPT_DIR="$(cd -- "$(dirname -- "$0")" && pwd)"
REPO_ROOT="$(cd -- "$SCRIPT_DIR/.." && pwd)"
TEMP_ROOT=0
if [[ -n "${SMOKE_ROOT:-}" ]]; then
  mkdir -p "$SMOKE_ROOT"
  ROOT="$(cd "$SMOKE_ROOT" && pwd)/mcpanel-compat"
  mkdir -p "$ROOT"
  [[ -z "$(find "$ROOT" -mindepth 1 -maxdepth 1 -print -quit)" ]] || { echo "SMOKE_ROOT target exists and is not empty: $ROOT" >&2; exit 2; }
else
  ROOT="$(mktemp -d "${TMPDIR:-/tmp}/mcpanel-compat.XXXXXX")"
  TEMP_ROOT=1
fi
KEEP_SMOKE="${KEEP_SMOKE:-0}"
STARTUP_TIMEOUT="${STARTUP_TIMEOUT:-240}"
STOP_TIMEOUT="${STOP_TIMEOUT:-60}"
FABRIC_LOADER_VERSION="${FABRIC_LOADER_VERSION:-0.15.11}"
FORGE_VERSION="${FORGE_VERSION:-1.20.1-47.3.0}"
CURRENT_RELEASE=""
SERVER_PID=""
FIFO_FD_OPEN=0

log() { printf '[compat] %s\n' "$*"; }
die() { echo "[compat] ERROR: $*" >&2; exit 1; }

cleanup() {
  local rc=$?
  trap - EXIT INT TERM
  if [[ -n "$SERVER_PID" ]] && kill -0 "$SERVER_PID" 2>/dev/null; then
    if (( FIFO_FD_OPEN )); then printf 'stop\n' >&9 2>/dev/null || true; exec 9>&- || true; FIFO_FD_OPEN=0; fi
    kill -TERM "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  if (( TEMP_ROOT )) && [[ "$KEEP_SMOKE" != "1" ]]; then rm -rf -- "$ROOT"; else log "test files retained at $ROOT"; fi
  exit "$rc"
}
trap cleanup EXIT INT TERM

use_java() {
  local major="$1" candidate=""
  case "$major" in
    17) candidate="${JAVA_HOME_17_X64:-${JAVA_HOME_17:-}}" ;;
    21) candidate="${JAVA_HOME_21_X64:-${JAVA_HOME_21:-}}" ;;
    25) candidate="${JAVA_HOME_25_X64:-${JAVA_HOME_25:-}}" ;;
  esac
  if [[ -n "$candidate" && -x "$candidate/bin/java" ]]; then
    export JAVA_HOME="$candidate"
    export PATH="$JAVA_HOME/bin:$PATH"
  fi
  local actual
  actual="$(java -version 2>&1 | sed -n '1s/.*version "\([0-9]*\).*/\1/p')"
  if [[ "$actual" != "$major" ]]; then
    echo "[compat] target needs Java $major, active runtime is ${actual:-unknown}; install Java $major or set JAVA_HOME_${major}_X64" >&2
    return 1
  fi
}

fetch() { curl --fail --location --silent --show-error --retry 3 --retry-delay 2 "$1" -o "$2"; }

mojang_version_url() {
  local version="$1" manifest_url
  manifest_url="$(curl --fail --location --silent --show-error --connect-timeout 15 --max-time 300 https://piston-meta.mojang.com/mc/game/version_manifest_v2.json)"
  jq -r --arg v "$version" '.versions[] | select(.id == $v and .type == "release") | .url' <<<"$manifest_url" | head -n1
}

mojang_server_url() {
  local version_url
  version_url="$(mojang_version_url "$1")"
  [[ -n "$version_url" && "$version_url" != "null" ]] || return 1
  curl --fail --location --silent --show-error --connect-timeout 15 --max-time 300 "$version_url" | jq -r '.downloads.server.url'
}

mojang_java_major() {
  local version_url major
  version_url="$(mojang_version_url "$1")"
  [[ -n "$version_url" && "$version_url" != "null" ]] || return 1
  major="$(curl --fail --location --silent --show-error --connect-timeout 15 --max-time 300 "$version_url" | jq -r '.javaVersion.majorVersion // empty')"
  [[ -n "$major" ]] || major=17
  printf '%s' "$major"
}

abort_target() {
  local label="$1" reason="$2"
  echo "[compat] ERROR: $label: $reason" >&2
  if (( FIFO_FD_OPEN )); then exec 9>&- || true; FIFO_FD_OPEN=0; fi
  if [[ -n "$SERVER_PID" ]] && kill -0 "$SERVER_PID" 2>/dev/null; then
    kill -TERM "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  SERVER_PID=""
  return 1
}

start_and_test() {
  local label="$1" java_major="$2" dir="$3" launcher_kind="$4" launcher_path="$5"
  local fifo="$ROOT/$label.stdin" log_file="$dir/compat-server.log" started=0 stopped=0 i
  mkdir -p "$dir" || { abort_target "$label" "could not create server directory"; return 1; }
  printf 'eula=true\n' > "$dir/eula.txt" || { abort_target "$label" "could not write EULA file"; return 1; }
  cat > "$dir/server.properties" <<'PROPS' || { abort_target "$label" "could not write server.properties"; return 1; }
server-ip=127.0.0.1
server-port=0
online-mode=false
enable-rcon=false
enable-query=false
max-players=2
max-tick-time=-1
motd=mcpanel disposable compatibility smoke
PROPS
  use_java "$java_major" || { abort_target "$label" "required Java runtime is unavailable"; return 1; }
  mkfifo "$fifo" || { abort_target "$label" "could not create console FIFO"; return 1; }
  case "$launcher_kind" in
    jar)
      ( cd "$dir" && exec java -Xms512M -Xmx1G -jar "$launcher_path" nogui < "$fifo" >> "$log_file" 2>&1 ) &
      ;;
    script)
      ( cd "$dir" && chmod +x "$launcher_path" && printf '%s\n' '-Xms512M' '-Xmx1G' > user_jvm_args.txt && exec "$launcher_path" nogui < "$fifo" >> "$log_file" 2>&1 ) &
      ;;
    *) abort_target "$label" "unknown launcher kind"; return 1 ;;
  esac
  SERVER_PID=$!
  sleep 2
  if ! kill -0 "$SERVER_PID" 2>/dev/null; then
    wait "$SERVER_PID" 2>/dev/null || true
    SERVER_PID=""
    tail -n 80 "$log_file" >&2 || true
    abort_target "$label" "process exited before opening its console FIFO"
    return 1
  fi
  # Opening the writer unblocks the server's FIFO reader.
  exec 9>"$fifo" || { abort_target "$label" "could not open console FIFO"; return 1; }
  FIFO_FD_OPEN=1
  for ((i=0; i<STARTUP_TIMEOUT; i+=2)); do
    if grep -Eq 'Done \([0-9.]+s\)!' "$log_file" 2>/dev/null; then started=1; break; fi
    if ! kill -0 "$SERVER_PID" 2>/dev/null; then tail -n 80 "$log_file" >&2 || true; abort_target "$label" "process exited before startup completed"; return 1; fi
    sleep 2
  done
  if [[ "$started" != "1" ]]; then
    tail -n 80 "$log_file" >&2 || true
    abort_target "$label" "did not reach the startup Done marker within ${STARTUP_TIMEOUT}s"
    return 1
  fi
  log "$label started; profile-style Done log marker found"
  printf 'list\n' >&9 || { abort_target "$label" "could not send allow-listed list command"; return 1; }
  for ((i=0; i<30; i++)); do
    if grep -Eq 'There are [0-9]+ of a max of [0-9]+ players online' "$log_file"; then break; fi
    sleep 1
  done
  if ! grep -Eq 'There are [0-9]+ of a max of [0-9]+ players online' "$log_file"; then
    tail -n 80 "$log_file" >&2 || true
    abort_target "$label" "did not respond to allow-listed list command"
    return 1
  fi
  log "$label responded to allow-listed list command"
  printf 'stop\n' >&9 || { abort_target "$label" "could not send stop command"; return 1; }
  for ((i=0; i<STOP_TIMEOUT; i++)); do
    if ! kill -0 "$SERVER_PID" 2>/dev/null; then stopped=1; break; fi
    sleep 1
  done
  exec 9>&-
  FIFO_FD_OPEN=0
  if (( ! stopped )); then abort_target "$label" "did not stop after the stop command"; return 1; fi
  wait "$SERVER_PID" || true
  SERVER_PID=""
  if ! grep -Eqi 'Stopping server|Stopping the server' "$log_file"; then abort_target "$label" "did not produce a stop log marker"; return 1; fi
  log "$label stopped; start/command/stop log checks passed"

  # A local, throwaway Restic repository verifies snapshot and restore mechanics.
  local repo="$ROOT/$label-restic" restore="$ROOT/$label-restore" password="compat-smoke-password-only"
  mkdir -p "$repo" "$restore" "$ROOT/$label-cache" || { abort_target "$label" "could not create temporary Restic folders"; return 1; }
  export RESTIC_REPOSITORY="$repo" RESTIC_PASSWORD="$password" RESTIC_CACHE_DIR="$ROOT/$label-cache"
  restic init >/dev/null || { abort_target "$label" "Restic repository init failed"; return 1; }
  printf 'smoke-before\n' > "$dir/mcpanel-smoke-sentinel.txt" || { abort_target "$label" "could not create restore sentinel"; return 1; }
  ( cd "$dir" && restic backup . >/dev/null ) || { abort_target "$label" "Restic backup failed"; return 1; }
  printf 'smoke-after\n' > "$dir/mcpanel-smoke-sentinel.txt" || { abort_target "$label" "could not change restore sentinel"; return 1; }
  restic restore latest --target "$restore" >/dev/null || { abort_target "$label" "Restic restore failed"; return 1; }
  [[ -f "$restore/mcpanel-smoke-sentinel.txt" ]] || { abort_target "$label" "restore did not recreate sentinel"; return 1; }
  [[ "$(cat "$restore/mcpanel-smoke-sentinel.txt")" == "smoke-before" ]] || { abort_target "$label" "restored sentinel content mismatch"; return 1; }
  log "$label Restic backup and restore passed"
  unset RESTIC_REPOSITORY RESTIC_PASSWORD RESTIC_CACHE_DIR
}

run_vanilla() {
  local version="$1" label="$2" dir="$ROOT/$label" url jar java_major
  url="$(mojang_server_url "$version")" || die "Mojang manifest did not provide a server JAR URL for $version"
  java_major="$(mojang_java_major "$version")" || die "could not determine Java requirement for $version"
  jar="$dir/server.jar"
  mkdir -p "$dir"
  fetch "$url" "$jar"
  start_and_test "$label" "$java_major" "$dir" jar "$jar"
}

run_fabric() {
  local label=fabric-1.20.1 dir="$ROOT/fabric-1.20.1" installer_version installer_url jar
  mkdir -p "$dir"
  installer_version="$(curl --fail --location --silent --show-error --connect-timeout 15 --max-time 300 https://meta.fabricmc.net/v2/versions/installer | jq -r '.[0].version')"
  [[ -n "$installer_version" && "$installer_version" != "null" ]] || die "could not resolve Fabric installer version"
  installer_url="https://meta.fabricmc.net/v2/versions/loader/1.20.1/$FABRIC_LOADER_VERSION/$installer_version/server/jar"
  jar="$dir/fabric-server-launch.jar"
  fetch "$installer_url" "$jar"
  start_and_test "$label" 17 "$dir" jar "$jar"
}

run_paper() {
  local label=paper-current dir="$ROOT/paper-current" version build jar_name url jar java_major
  mkdir -p "$dir"
  version="$(curl --fail --location --silent --show-error --connect-timeout 15 --max-time 300 https://api.papermc.io/v2/projects/paper | jq -r '.versions[0]')"
  [[ -n "$version" && "$version" != "null" ]] || die "could not resolve current Paper version"
  build="$(curl --fail --location --silent --show-error --connect-timeout 15 --max-time 300 "https://api.papermc.io/v2/projects/paper/versions/$version" | jq -r '.builds[-1]')"
  [[ -n "$build" && "$build" != "null" ]] || die "could not resolve current Paper build"
  jar_name="paper-$version-$build.jar"
  url="https://api.papermc.io/v2/projects/paper/versions/$version/builds/$build/downloads/$jar_name"
  jar="$dir/paper.jar"
  java_major="$(mojang_java_major "$version")" || die "could not determine Java requirement for Paper $version"
  fetch "$url" "$jar"
  start_and_test "$label" "$java_major" "$dir" jar "$jar"
}

run_forge_best_effort() {
  local label=forge-1.20.1 dir="$ROOT/forge-1.20.1" installer
  mkdir -p "$dir"
  installer="$dir/forge-installer.jar"
  if ! fetch "https://maven.minecraftforge.net/net/minecraftforge/forge/$FORGE_VERSION/forge-$FORGE_VERSION-installer.jar" "$installer"; then
    log "WARN: Forge installer download failed; best-effort target skipped"
    return 0
  fi
  if ! ( cd "$dir" && use_java 17 && java -jar forge-installer.jar --installServer ); then
    log "WARN: Forge installer did not complete; best-effort target skipped"
    return 0
  fi
  if [[ ! -f "$dir/run.sh" ]]; then
    log "WARN: Forge installer did not create run.sh; best-effort target skipped"
    return 0
  fi
  if ! start_and_test "$label" 17 "$dir" script "$dir/run.sh"; then
    log "WARN: Forge best-effort start/stop failed; see retained logs"
    return 0
  fi
}

# Build version references once. The old target remains intentionally fixed for reproducibility.
CURRENT_RELEASE="$(curl --fail --location --silent --show-error --connect-timeout 15 --max-time 300 https://piston-meta.mojang.com/mc/game/version_manifest_v2.json | jq -r '.latest.release')"
[[ -n "$CURRENT_RELEASE" && "$CURRENT_RELEASE" != "null" ]] || die "could not resolve current Mojang release"
log "Running vanilla 1.20.1, vanilla $CURRENT_RELEASE, Fabric 1.20.1, Paper current, and Forge best-effort. Java majors are read from Mojang version metadata."
run_vanilla 1.20.1 vanilla-1.20.1
run_vanilla "$CURRENT_RELEASE" vanilla-current
run_fabric
run_paper
run_forge_best_effort
log "All required targets passed. Forge was best-effort; check any WARN line above. Test root: $ROOT"
