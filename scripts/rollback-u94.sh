#!/bin/sh
# Puts back the program and units from before Update 94. Panel data is left as it is.
set -eu
B=/root/mcpanel-before-u94
S=/etc/systemd/system
[ "$(id -u)" = 0 ] && [ -f "$B/mcpanel" ] || { echo "ERROR: run with sudo after an install" >&2; exit 1; }
systemctl disable --now minecraft-main-perms.path || true
systemctl stop 'mcserver-perms@*.path' || true
for f in mcserver-perms@.service mcserver-perms@.path mcserver@.service.d/80-perms.conf minecraft-main-perms.service minecraft-main-perms.path mcpanel.service.d/70-shutdown.conf minecraft-main.service.d/90-stop-perms.conf mcserver@.service.d/90-stop-perms.conf; do
  if [ -e "$B/units/$f" ]; then cp -a "$B/units/$f" "$S/$f"; else rm -f "$S/$f"; fi
done
rm -f /usr/local/lib/mcpanel/fix-player-perms.sh
systemctl daemon-reload
systemctl stop mcpanel
install -m 0755 "$B/mcpanel" /usr/local/bin/mcpanel
systemctl start mcpanel
systemctl is-active mcpanel
/usr/local/bin/mcpanel version
