#!/bin/sh
# Installs the freshly built ./mcpanel over the running panel. Use for every update.
# Usage (from the source folder): make VERSION=uNNN backend && sudo sh scripts/install.sh
# Replaces the panel program only. No service files, servers or backups are changed.
# If any step fails, the old program (and its data) is put back and restarted.
set -eu
umask 077
cd "$(dirname "$0")/.."

BIN=/usr/local/bin/mcpanel
CONFIG=/etc/mcpanel/config.json
STORE=/root/mcpanel-backups
WAIT=60   # seconds the panel gets to start answering
STABLE=10 # seconds it must then keep running

. scripts/release-lib.sh

preflight_common
[ -x ./mcpanel ] || die "build first: make VERSION=uNNN backend"
NEW=$(./mcpanel version) || die "./mcpanel does not run on this machine"
OLD=$("$BIN" version) || die "the installed panel does not run"
n=$(num "$NEW") || die "build with a version like u127 (got '$NEW')"
o=$(num "$OLD") || die "unknown installed version '$OLD'"
[ "$o" -ge 95 ] || die "Update 95 or newer must be installed first (installed: $OLD)"
[ "$n" -gt "$o" ] || die "$NEW is not newer than the installed $OLD; to go back use scripts/rollback.sh"
systemctl is-active --quiet mcpanel || die "the panel is not running; fix that first (journalctl -u mcpanel -n 50)"
NEED_HTTP=0
if answers; then NEED_HTTP=1; fi

mkdir -p "$STORE"
need=$(( $(du -sk "$DATA" | cut -f1) + 2 * $(du -k mcpanel | cut -f1) + 10240 ))
for d in "$STORE" "$(dirname "$DATA")"; do
  free=$(df -Pk "$d" | awk 'NR==2 {print $4}')
  [ "$free" -gt "$need" ] || die "not enough free disk space at $d (need ${need} KB)"
done

B="$STORE/$NEW-from-$OLD-$(date +%Y%m%d-%H%M%S)"
mkdir "$B"
echo "Installing $NEW over $OLD. Safety copy: $B"

CHANGED=0 # the panel was stopped
STARTED=0 # the new program was started, so it may have written data
finish() {
  code=$?
  trap - EXIT
  [ "$CHANGED" = 1 ] || exit "$code"
  # Putting the old panel back must not be interrupted or stop at the first error.
  trap '' INT TERM HUP PIPE
  set +e
  echo "INSTALL FAILED. Putting the old panel back..." >&2
  ok=1
  if [ "$STARTED" = 1 ]; then
    systemctl stop mcpanel
    put_data "$B/data" "$B/data-from-failed-install" ||
      echo "WARNING: data was not put back; the old program will use the current data" >&2
  fi
  cmp -s "$B/mcpanel" "$BIN" || put_program "$B/mcpanel" || ok=0
  systemctl reset-failed mcpanel 2>/dev/null
  systemctl start mcpanel || ok=0
  healthy || ok=0
  if [ "$ok" = 1 ]; then
    echo "The old panel ($OLD) is running again. Nothing was installed." >&2
    exit 1
  fi
  echo "COULD NOT RESTART THE OLD PANEL. Run these two commands:" >&2
  echo "  sudo install -m 0755 $B/mcpanel $BIN" >&2
  echo "  sudo systemctl restart mcpanel" >&2
  exit 2
}
trap finish EXIT
trap 'exit 1' INT TERM HUP

cp -p "$BIN" "$B/mcpanel"
cmp -s "$BIN" "$B/mcpanel" || die "could not save the old program"

echo "Stopping the panel (this waits if a cloud upload or restore is running)..."
CHANGED=1
systemctl stop mcpanel
cp -a "$DATA" "$B/data"
put_program ./mcpanel
[ "$("$BIN" version)" = "$NEW" ] || die "the installed program is not $NEW"
STARTED=1
systemctl start mcpanel
healthy || die "$NEW did not stay running (see: journalctl -u mcpanel -n 50)"

CHANGED=0
printf '%s\n%s\n%s\n' "$B" "$OLD" "$NEW" > "$STORE/last"
echo "OK: $NEW is installed and running."
echo "Go back with: sudo sh scripts/rollback.sh"
