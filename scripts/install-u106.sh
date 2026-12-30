#!/bin/sh
# Usage (from the source folder, after building ./mcpanel): sudo sh scripts/install-u106.sh
# Needs Update 95 to 105. Replaces the panel program only.
set -eu
cd "$(dirname "$0")/.."
B=/root/mcpanel-before-u106
die() { echo "ERROR: $*" >&2; exit 1; }
[ "$(id -u)" = 0 ] || die "run with sudo"
[ "$(./mcpanel version)" = u106 ] || die "build ./mcpanel first (VERSION=u106)"
case "$(/usr/local/bin/mcpanel version)" in u105|u104|u95|u96|u97|u98|u99|u100|u101|u102|u103) ;; *) die "Update 95 to 105 must be installed first" ;; esac
[ ! -e "$B" ] || die "$B already exists (run before?)"
mkdir -p "$B"
cp -a /usr/local/bin/mcpanel "$B/mcpanel"
systemctl stop mcpanel
cp -a /var/lib/mcpanel "$B/data"
install -m 0755 mcpanel /usr/local/bin/mcpanel
systemctl start mcpanel
systemctl is-active mcpanel
/usr/local/bin/mcpanel version
