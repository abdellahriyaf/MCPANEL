#!/bin/sh
# Undoes the last scripts/install.sh.
# Usage: sudo sh scripts/rollback.sh                 old program, KEEP current panel data
#        sudo sh scripts/rollback.sh --restore-data  old program AND the data from before the install
# Server folders, worlds, backups and cloud copies are never touched.
# If the old program does not start, the newer one is put back and restarted.
set -eu
umask 077
cd "$(dirname "$0")/.."

BIN=/usr/local/bin/mcpanel
CONFIG=/etc/mcpanel/config.json
STORE=/root/mcpanel-backups
WAIT=60
STABLE=10

. scripts/release-lib.sh

RESTORE=0
case "${1:-}" in
  '') ;;
  --restore-data) RESTORE=1 ;;
  *) die "unknown option '$1' (only --restore-data)" ;;
esac
preflight_common
[ -f "$STORE/last" ] || die "no install made by scripts/install.sh to undo"
{ read -r B; read -r OLD; read -r NEW; } < "$STORE/last"
if [ ! -f "$B/mcpanel" ] || [ ! -d "$B/data" ]; then die "the safety copy $B is missing or incomplete"; fi
CUR=$("$BIN" version 2>/dev/null) || CUR=$NEW # a broken new program can still be undone
[ "$CUR" = "$NEW" ] || die "installed version is $CUR, but the last install was $NEW; nothing changed"
NEED_HTTP=0
[ -z "$(address)" ] || NEED_HTTP=1

A="$B/before-rollback-$(date +%Y%m%d-%H%M%S)"
mkdir "$A"

CHANGED=0
finish() {
  code=$?
  trap - EXIT
  [ "$CHANGED" = 1 ] || exit "$code"
  trap '' INT TERM HUP PIPE
  set +e
  echo "ROLLBACK FAILED. Putting $NEW back..." >&2
  systemctl stop mcpanel
  ok=1
  # Only if the data was actually swapped; otherwise the current data is already right.
  if [ -d "$A/data-replaced" ]; then put_data "$A/data" "$A/data-from-failed-rollback" || ok=0; fi
  [ ! -f "$A/mcpanel" ] || cmp -s "$A/mcpanel" "$BIN" || put_program "$A/mcpanel" || ok=0
  systemctl reset-failed mcpanel 2>/dev/null
  systemctl start mcpanel || ok=0
  healthy || ok=0
  if [ "$ok" = 1 ]; then
    echo "$NEW is running again. Nothing was rolled back." >&2
    exit 1
  fi
  echo "THE PANEL IS NOT RUNNING. The newer program and data are in $A" >&2
  echo "Check: journalctl -u mcpanel -n 50" >&2
  exit 2
}
trap finish EXIT
trap 'exit 1' INT TERM HUP

cp -p "$BIN" "$A/mcpanel"
cmp -s "$BIN" "$A/mcpanel" || die "could not save the current program"

echo "Stopping the panel (this waits if a cloud upload or restore is running)..."
CHANGED=1
systemctl stop mcpanel
cp -a "$DATA" "$A/data"
if [ "$RESTORE" = 1 ]; then put_data "$B/data" "$A/data-replaced"; fi
put_program "$B/mcpanel"
systemctl reset-failed mcpanel 2>/dev/null || true
systemctl start mcpanel
healthy || die "$OLD did not stay running"

CHANGED=0
mv "$STORE/last" "$A/install-record"
echo "OK: $OLD is installed and running."
if [ "$RESTORE" = 1 ]; then
  cat <<MSG
Panel data is as it was just before $NEW was installed. Changes made in the panel
since then are undone: accounts, passwords, two-step login, schedules, server list,
trash list and log entries. Removed accounts and old passwords work again, so check
Users. Files trashed since then stay in .mcpanel-trash but are no longer listed.
MSG
else
  cat <<MSG
Panel data was kept, including everything written by $NEW. The old program ignores
files it does not know (for Phase 1: cloud-status.json) and does not update them.
MSG
fi
echo "A copy of the data from just before this rollback is in $A"
