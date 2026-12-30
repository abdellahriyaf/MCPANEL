#!/bin/sh
# Usage: sudo sh install-server.sh
set -eu
cd "$(dirname "$0")"
install -m 755 mcpanel-pack.py /usr/local/bin/mcpanel-pack
cat > /etc/systemd/system/mcpanel-pack.service <<UNIT
[Unit]
Description=Backup set for PC download
[Service]
Type=oneshot
ExecStart=/usr/local/bin/mcpanel-pack
Nice=10
UNIT
cat > /etc/systemd/system/mcpanel-pack.timer <<UNIT
[Unit]
Description=Daily PC backup set
[Timer]
OnCalendar=daily
Persistent=true
[Install]
WantedBy=timers.target
UNIT
systemctl daemon-reload
systemctl enable --now mcpanel-pack.timer
systemctl start mcpanel-pack.service
echo "SERVER BACKUP READY"
ls /home/ubuntu/mc-backups/sets/
