#!/bin/sh
# shellcheck disable=SC2016,SC2086,SC2015
# Tests install.sh and rollback.sh in a throwaway folder, with stand-ins for systemctl,
# curl, id and the panel. Forces a failure at each step. Touches nothing on the machine.
# Usage: sh scripts/test-release.sh
set -u
SRC=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d)
trap 'rm -rf "$T"' EXIT
fails=0
REAL_PATH=$PATH

# A command fails once when "name arguments" matches $FAIL. FAILSIG sends Ctrl+C instead.
mkdir "$T/shim"
for c in cp install mv mkdir; do
  cat > "$T/shim/$c" <<X
#!/bin/sh
case "$c \$*" in
  \${FAIL:-//none//}) if [ ! -e "$T/tripped" ]; then : > "$T/tripped"; [ -z "\${FAILSIG:-}" ] || kill -INT \$PPID; exit 1; fi ;;
esac
PATH="$REAL_PATH" exec $c "\$@"
X
done
cat > "$T/shim/systemctl" <<X
#!/bin/sh
case "systemctl \$*" in
  \${FAIL:-//none//}) if [ ! -e "$T/tripped" ]; then : > "$T/tripped"; [ -z "\${FAILSIG:-}" ] || kill -INT \$PPID; exit 1; fi ;;
esac
case "\$1" in
  stop) echo inactive > "$T/state" ;;
  start) kind=\$(sed -n 's/^# kind=//p' "$T/bin/mcpanel")
    echo \$((\$(cat "$T/pid") + 1)) > "$T/pid"
    echo new-data-marker >> "$T/data/written-by-\$(sh "$T/bin/mcpanel" version)"
    case \$kind in dead) echo failed ;; loop) echo loop ;; mute) echo mute ;; *) echo active ;; esac > "$T/state" ;;
  is-active) [ "\$(cat "$T/state")" != inactive ] && [ "\$(cat "$T/state")" != failed ] ;;
  show) if [ "\$(cat "$T/state")" = loop ]; then echo \$((\$(cat "$T/pid") + 1)) > "$T/pid"; fi; cat "$T/pid" ;;
esac
X
printf '#!/bin/sh\n[ "$(cat %s/state)" = active ] || [ "$(cat %s/state)" = loop ]\n' "$T" "$T" > "$T/shim/curl"
printf '#!/bin/sh\necho 0\n' > "$T/shim/id"
chmod +x "$T/shim/"*

panel() { printf '#!/bin/sh\n# kind=%s\necho %s\n' "$2" "$1" > "$3"; chmod 755 "$3"; }

reset() { # reset NEWKIND
  rm -rf "${T:?}/bin" "${T:?}/data" "${T:?}/store" "${T:?}/src" "${T:?}/tripped" "${T:?}/etc"
  mkdir -p "$T/bin" "$T/data" "$T/src/scripts" "$T/etc"
  echo old-database > "$T/data/panel.db"
  echo '{"listen": "127.0.0.1:8080", "bridgeListen": "127.0.0.1:8081", "dataDir": "'"$T/data"'"}' > "$T/etc/config.json"
  panel u126 ok "$T/bin/mcpanel"
  panel u127 "$1" "$T/src/mcpanel"
  cp "$SRC/scripts/release-lib.sh" "$T/src/scripts/"
  for s in install rollback; do
    sed -e "s|^BIN=.*|BIN=$T/bin/mcpanel|" -e "s|^CONFIG=.*|CONFIG=$T/etc/config.json|" \
      -e "s|^STORE=.*|STORE=$T/store|" -e 's|^WAIT=.*|WAIT=3|' -e 's|^STABLE=.*|STABLE=2|' \
      "$SRC/scripts/$s.sh" > "$T/src/scripts/$s.sh"
  done
  echo active > "$T/state"
  echo 100 > "$T/pid"
}

run() { PATH="$T/shim:$REAL_PATH" sh "$T/src/scripts/$1.sh" ${2:-} > "$T/out" 2>&1; }
version() { sh "$T/bin/mcpanel" version; }
check() { # check NAME CONDITION...
  name=$1; shift
  if "$@"; then echo "ok    $name"; else echo "FAIL  $name"; sed 's/^/      /' "$T/out"; fails=$((fails + 1)); fi
}
old_running() { [ "$(version)" = u126 ] && [ "$(cat "$T/state")" = active ] && [ "$(cat "$T/data/panel.db")" = old-database ]; }
new_running() { [ "$(version)" = u127 ] && [ "$(cat "$T/state")" = active ]; }

echo "== install: forced failure at each step =="
forced() { # forced NAME KIND FAIL [SIG]
  reset "$2"
  if FAIL=$3 FAILSIG=${4:-} run install; then code=0; else code=$?; fi
  [ -z "$3" ] || check "$1: failure really happened" [ -e "$T/tripped" ]
  check "$1: old panel running" old_running
  check "$1: reported as failed" [ "$code" != 0 ]
  check "$1: no success record" [ ! -e "$T/store/last" ]
}
forced "make store folder" ok "mkdir -p $T/store"
forced "make safety folder" ok "mkdir $T/store/u127*"
forced "save old program" ok "cp -p $T/bin/mcpanel *"
forced "stop panel" ok "systemctl stop mcpanel"
forced "copy data" ok "cp -a $T/data *"
forced "copy new program" ok "install -m 0755 ./mcpanel *"
forced "swap program in" ok "mv -f $T/bin/mcpanel.new *"
forced "start new panel" ok "systemctl start mcpanel"
forced "new panel exits" dead ""
forced "new panel restart loop" loop ""
forced "new panel never answers" mute ""
forced "Ctrl+C while stopping" ok "systemctl stop mcpanel" 1
forced "Ctrl+C while copying data" ok "cp -a $T/data *" 1
forced "Ctrl+C while starting" ok "systemctl start mcpanel" 1

echo "== install: success and refusals =="
reset ok; run install
check "good install" new_running
reset ok; panel u126 ok "$T/src/mcpanel"; run install
check "same version refused" old_running
reset ok; echo inactive > "$T/state"; run install
check "stopped panel refused" [ "$(cat "$T/state")" = inactive ]

echo "== rollback =="
reset ok; run install; run rollback
check "keeps data" old_running
check "new version's data still there" [ -f "$T/data/written-by-u127" ]
run rollback
check "second rollback refused" old_running
reset ok; run install; echo changed-later > "$T/data/panel.db"; run rollback --restore-data
check "--restore-data brings old data back" old_running
check "--restore-data removes newer files" [ ! -f "$T/data/written-by-u127" ]
reset ok; run install; panel u127 dead "$T/bin/mcpanel"; echo failed > "$T/state"; run rollback
check "works when the new panel is broken" old_running

rolled() { # rolled NAME FAIL [OPTION] [SIG]
  reset ok; run install; echo changed-later > "$T/data/panel.db"
  FAIL=$2 FAILSIG=${4:-} run rollback "${3:-}"
  check "$1: failure really happened" [ -e "$T/tripped" ]
  check "$1: new panel still running" new_running
  check "$1: current data kept" [ "$(cat "$T/data/panel.db")" = changed-later ]
}
rolled "save program" "cp -p $T/bin/mcpanel *"
rolled "stop panel" "systemctl stop mcpanel"
rolled "copy data" "cp -a $T/data *" --restore-data
rolled "swap data" "mv $T/data.restore* *" --restore-data
rolled "copy old program" "install -m 0755 *" --restore-data
rolled "start old panel" "systemctl start mcpanel" --restore-data
rolled "Ctrl+C while starting" "systemctl start mcpanel" "" 1

echo
[ "$fails" = 0 ] && echo "ALL PASSED" || { echo "$fails FAILED"; exit 1; }
