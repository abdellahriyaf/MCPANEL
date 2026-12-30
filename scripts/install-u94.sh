#!/bin/sh
# Usage (from the source folder, after building ./mcpanel): sudo sh scripts/install-u94.sh
set -eu
cd "$(dirname "$0")/.."
B=/root/mcpanel-before-u94
S=/etc/systemd/system
die() { echo "ERROR: $*" >&2; exit 1; }
[ "$(id -u)" = 0 ] || die "run with sudo"
[ "$(./mcpanel version)" = u94 ] || die "build ./mcpanel first"
[ ! -e "$B" ] || die "$B already exists (run before?)"
[ "$(systemctl show minecraft-main.service -p User --value)" = minecraft ] || die "minecraft-main.service does not run as minecraft"
[ "$(systemctl show mcserver@x.service -p User --value)" = mcservers ] || die "mcserver@ does not run as mcservers"
UNITS="mcserver-perms@.service mcserver-perms@.path mcserver@.service.d/80-perms.conf minecraft-main-perms.service minecraft-main-perms.path mcpanel.service.d/70-shutdown.conf minecraft-main.service.d/90-stop-perms.conf mcserver@.service.d/90-stop-perms.conf"
mkdir -p "$B/units/mcserver@.service.d" "$B/units/mcpanel.service.d" "$B/units/minecraft-main.service.d"
for f in $UNITS; do [ ! -e "$S/$f" ] || cp -a "$S/$f" "$B/units/$f"; done
cp -a /usr/local/bin/mcpanel "$B/mcpanel"
mkdir -p "$S/mcserver@.service.d" "$S/mcpanel.service.d"
printf '[Service]\nTimeoutStopSec=13h\n' > "$S/mcpanel.service.d/70-shutdown.conf"
install -D -m 0755 scripts/fix-player-perms.sh /usr/local/lib/mcpanel/fix-player-perms.sh
for f in 'mcserver-perms@.service' 'mcserver-perms@.path' minecraft-main-perms.service minecraft-main-perms.path; do install -m 0644 "deploy/u93/$f" "$S/$f"; done
install -m 0644 deploy/u93/80-perms.conf "$S/mcserver@.service.d/80-perms.conf"
mkdir -p "$S/minecraft-main.service.d"
install -m 0644 deploy/u93/main-stop-perms.conf "$S/minecraft-main.service.d/90-stop-perms.conf"
install -m 0644 deploy/u93/mcserver-stop-perms.conf "$S/mcserver@.service.d/90-stop-perms.conf"
systemctl daemon-reload
# Repair player files that are already locked, also for stopped servers.
runuser -u minecraft -- sh /usr/local/lib/mcpanel/fix-player-perms.sh /srv/minecraft/main || echo "WARNING: could not repair main"
for d in /srv/minecraft-servers/*/; do
  [ ! -d "$d" ] || runuser -u mcservers -- sh /usr/local/lib/mcpanel/fix-player-perms.sh "${d%/}" || echo "WARNING: could not repair $d"
done
systemctl stop mcpanel
cp -a /var/lib/mcpanel "$B/data"
install -m 0755 mcpanel /usr/local/bin/mcpanel
systemctl start mcpanel
systemctl enable minecraft-main-perms.path
if systemctl is-active --quiet minecraft-main.service; then systemctl start minecraft-main-perms.path minecraft-main-perms.service; fi
for u in $(systemctl list-units 'mcserver@*.service' --state=active --plain --no-legend | awk '{print $1}'); do
  i=${u#mcserver@}; i=${i%.service}
  systemctl start "mcserver-perms@$i.path" "mcserver-perms@$i.service"
done
systemctl is-active mcpanel
/usr/local/bin/mcpanel version
