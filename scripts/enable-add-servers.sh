#!/bin/sh
# Turns "Add server" on in the panel: new, empty server folders go in one dedicated folder.
# It does not touch existing servers, Crafty, or any Minecraft files.
# Usage: sudo sh scripts/enable-add-servers.sh        (safe to run again)
#        sudo sh scripts/enable-add-servers.sh --off  (folders stay on disk)
set -eu
CFG=/etc/mcpanel/config.json
ROOT=/srv/minecraft-servers
DROPDIR=/etc/systemd/system/mcpanel.service.d
DROP=$DROPDIR/60-add-servers.conf
die() { echo "ERROR: $*" >&2; exit 1; }

[ "$(id -u)" = 0 ] || die "run with sudo"
[ -f "$CFG" ] || die "$CFG not found"
command -v python3 >/dev/null || die "python3 is needed"
MODE=on
case "${1:-}" in "") ;; --off) MODE=off ;; *) die "unknown option $1" ;; esac
USER_NAME=$(systemctl show mcpanel.service -p User --value)
[ -n "$USER_NAME" ] && id "$USER_NAME" >/dev/null 2>&1 || die "could not find the panel's user"

# Keep a folder that is already configured.
CUR=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("instancesRoot",""))' "$CFG") || die "$CFG is not valid JSON; nothing changed"
[ -z "$CUR" ] || ROOT=$CUR
case "$ROOT" in /srv/*|/var/lib/mcpanel/*|/opt/*) ;; *) die "instancesRoot $ROOT is in an unexpected place; nothing changed" ;; esac
case "$ROOT" in *..*|*[[:space:]]*|*%*) die "instancesRoot $ROOT has unsafe characters; nothing changed" ;; esac
[ ! -L "$ROOT" ] || die "$ROOT is a link; nothing changed"

BACKUP=$CFG.bak-$(date +%Y%m%d-%H%M%S)
cp -p "$CFG" "$BACKUP"
HAD_DROP=0
if [ -f "$DROP" ]; then HAD_DROP=1; OLD_DROP=$(cat "$DROP"); fi

if [ "$MODE" = on ]; then
  if [ ! -d "$ROOT" ]; then
    mkdir -p "$ROOT"
    chown "$USER_NAME:" "$ROOT"
    chmod 750 "$ROOT"
  fi
  # The panel's service is read-only outside listed folders.
  mkdir -p "$DROPDIR"
  printf '[Service]\nReadWritePaths=%s\n' "$ROOT" > "$DROP"
else
  rm -f "$DROP"
fi

# Writing in place keeps the file's owner and permissions.
python3 - "$CFG" "$MODE" "$ROOT" <<'PY'
import json, sys
path, mode, root = sys.argv[1:]
with open(path) as f:
    c = json.load(f)
if mode == "on":
    c["instancesRoot"] = root
else:
    c.pop("instancesRoot", None)
text = json.dumps(c, indent=2) + "\n"
with open(path, "w") as f:
    f.write(text)
PY

restart() { systemctl daemon-reload && systemctl restart mcpanel.service && sleep 3 && systemctl is-active --quiet mcpanel.service; }
if ! restart; then
  cp -p "$BACKUP" "$CFG"
  if [ "$HAD_DROP" = 1 ]; then printf '%s\n' "$OLD_DROP" > "$DROP"; else rm -f "$DROP"; fi
  restart || die "the panel does not start, even with the old settings. Run: journalctl -u mcpanel -n 30"
  die "the panel did not start with the change; old settings restored"
fi
if [ "$MODE" = on ]; then
  echo "OK: adding servers is on. New folders go in $ROOT. Old config saved as $BACKUP"
else
  echo "OK: adding servers is off. Folders in $ROOT were kept. Old config saved as $BACKUP"
fi
