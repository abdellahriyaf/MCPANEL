#!/bin/sh
# One-time setup for one-click servers. Installs one service template and lets the panel
# start/stop/restart only units made from it. Run after enable-add-servers.sh.
# Usage: sudo sh scripts/setup-new-servers.sh        (safe to run again)
set -eu
CFG=/etc/mcpanel/config.json
RUN_AS=mcservers
die() { echo "ERROR: $*" >&2; exit 1; }
[ "$(id -u)" = 0 ] || die "run with sudo"
# Install the Java versions Minecraft needs, without changing which Java other servers use.
OLDJAVA=$(readlink -f /usr/bin/java || true)
export NEEDRESTART_MODE=l DEBIAN_FRONTEND=noninteractive
apt-get update -qq || echo "NOTE: could not refresh the package list"
for v in 8 17 21 25; do
  apt-get install -y -qq --no-upgrade "openjdk-$v-jre-headless" >/dev/null 2>&1 || echo "NOTE: Java $v is not available"
  # Put the old default back after each install, so a failure cannot leave it changed.
  [ -z "$OLDJAVA" ] || update-alternatives --set java "$OLDJAVA" >/dev/null || die "could not restore the default Java ($OLDJAVA)"
done
[ -d /etc/polkit-1/rules.d ] || die "polkit rules folder not found"
ROOT=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("instancesRoot",""))' "$CFG")
[ -n "$ROOT" ] && [ -d "$ROOT" ] && [ ! -L "$ROOT" ] || die "run enable-add-servers.sh first"
case "$ROOT" in *..*|*[[:space:]]*|*%*) die "unsafe folder name $ROOT" ;; esac
PANEL=$(systemctl show mcpanel.service -p User --value)
[ -n "$PANEL" ] && [ "$PANEL" != root ] || die "could not find the panel's unprivileged user"
PGROUP=$(id -gn "$PANEL")

id "$RUN_AS" >/dev/null 2>&1 || useradd --system --user-group --no-create-home --shell /usr/sbin/nologin "$RUN_AS"
# Panel and servers share files through the servers' group; the servers cannot read panel data.
usermod -a -G "$RUN_AS" "$PANEL"
chown "$PANEL:$RUN_AS" "$ROOT"
chmod 2750 "$ROOT"

cat > /etc/systemd/system/mcserver@.socket <<UNIT
[Unit]
Description=Console input for Minecraft server %i
PartOf=mcserver@%i.service

[Socket]
ListenFIFO=/run/mcserver-%i.stdin
SocketMode=0620
SocketUser=$RUN_AS
SocketGroup=$PGROUP
RemoveOnStop=true
FlushPending=true
UNIT

# The "+" lines run as root: they repair group access after uploads and restores.
cat > /etc/systemd/system/mcserver@.service <<UNIT
[Unit]
Description=Minecraft server %i
After=network-online.target mcserver@%i.socket
Wants=network-online.target
Wants=mcserver-perms@%i.path
Requires=mcserver@%i.socket
# A server that keeps crashing stops being restarted.
StartLimitIntervalSec=600
StartLimitBurst=3

[Service]
User=$RUN_AS
Group=$RUN_AS
WorkingDirectory=$ROOT/%i
ExecStartPre=+/bin/sh -c 'chgrp -R -P $RUN_AS $ROOT/%i && chmod -R g+rwX $ROOT/%i && find $ROOT/%i -type d -exec chmod g+s {} +'
# Minecraft writes some world files owner-only (for example world/playerdata/*.dat), so the
# panel cannot back them up until group access is repaired. This "+" line runs as root after stop.
ExecStopPost=+/bin/sh -c 'chgrp -R -P $RUN_AS $ROOT/%i; chmod -R g+rwX $ROOT/%i'
ExecStart=/bin/sh -c 'if [ -f start.sh ]; then exec /bin/sh start.sh; fi; exec /usr/bin/java @jvm.args -jar server.jar nogui'
Sockets=mcserver@%i.socket
StandardInput=socket
StandardOutput=journal
StandardError=journal
Restart=on-failure
RestartSec=10
KillSignal=SIGINT
TimeoutStopSec=120
SuccessExitStatus=0 130 143
UMask=0007
Nice=5
CPUWeight=50
OOMScoreAdjust=500
NoNewPrivileges=true
CapabilityBoundingSet=
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
ReadWritePaths=$ROOT/%i

[Install]
WantedBy=multi-user.target
UNIT

# Minecraft rewrites world/playerdata/*.dat owner-only (0600) while the server runs, so the
# panel cannot edit an offline player until group access is repaired. This path
# unit watches the player folders and starts the oneshot repair below when they change.
cat > /etc/systemd/system/mcserver-perms@.path <<UNIT
[Unit]
Description=Watch player files of Minecraft server %i
PartOf=mcserver@%i.service

[Path]
PathChanged=$ROOT/%i/world/playerdata
PathChanged=$ROOT/%i/world/players/data
Unit=mcserver-perms@%i.service

[Install]
WantedBy=multi-user.target
UNIT

# Runs as the servers' game user, never root.
install -D -o root -g root -m 0755 "$(dirname "$0")/fix-player-perms.sh" /usr/local/lib/mcpanel/fix-player-perms.sh
cat > /etc/systemd/system/mcserver-perms@.service <<UNIT
[Unit]
Description=Repair group access to Minecraft player files
PartOf=mcserver@%i.service

[Service]
Type=oneshot
User=$RUN_AS
Group=$RUN_AS
ExecStart=/bin/sh /usr/local/lib/mcpanel/fix-player-perms.sh $ROOT/%i
NoNewPrivileges=true
CapabilityBoundingSet=
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=$ROOT/%i
UNIT

cat > /etc/polkit-1/rules.d/51-mcpanel-new-servers.rules <<RULE
polkit.addRule(function(action, subject) {
  if (action.id === "org.freedesktop.systemd1.manage-units" && subject.user === "$PANEL" &&
      /^mcserver@[a-z0-9][a-z0-9-]{0,31}\\.service\$/.test(action.lookup("unit")) &&
      ["start", "stop", "restart", "kill", "reset-failed"].indexOf(action.lookup("verb")) >= 0) {
    return polkit.Result.YES;
  }
});
RULE
chmod 644 /etc/polkit-1/rules.d/51-mcpanel-new-servers.rules

mkdir -p /etc/systemd/system/mcpanel.service.d
printf '[Service]\nSupplementaryGroups=%s\n' "$RUN_AS" > /etc/systemd/system/mcpanel.service.d/61-new-servers.conf
systemctl daemon-reload
systemctl restart polkit
systemctl restart mcpanel.service
sleep 3
systemctl is-active --quiet mcpanel.service || die "the panel did not start. Run: journalctl -u mcpanel -n 30"
# Start the permission watchers for servers already running, without restarting any server.
for id in $(systemctl list-units --state=active --plain --no-legend 'mcserver@*.service' | awk '{print $1}' | sed -e 's/^mcserver@//' -e 's/\.service$//'); do
  systemctl start "mcserver-perms@$id.path" || echo "NOTE: could not start the permission watcher for $id"
done
echo "OK: one-click servers are ready."
