#!/bin/sh
# Puts back the previous program. Panel data is left as it is.
set -eu
B=/root/mcpanel-before-u101
[ "$(id -u)" = 0 ] && [ -f "$B/mcpanel" ] || { echo "ERROR: run with sudo after an install" >&2; exit 1; }
systemctl stop mcpanel
install -m 0755 "$B/mcpanel" /usr/local/bin/mcpanel
systemctl start mcpanel
systemctl is-active mcpanel
/usr/local/bin/mcpanel version
