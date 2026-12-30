#!/bin/sh
# Usage (from the source folder, after building ./mcpanel): sudo sh scripts/install-u103.sh
# Needs Update 95 to 102 installed. Replaces the panel program only; no service files change.
set -eu
cd "$(dirname "$0")/.."
B=/root/mcpanel-before-u103
die() { echo "ERROR: $*" >&2; exit 1; }
[ "$(id -u)" = 0 ] || die "run with sudo"
[ "$(./mcpanel version)" = u103 ] || die "build ./mcpanel first"
case "$(/usr/local/bin/mcpanel version)" in u95|u96|u97|u98|u99|u100|u101|u102) ;; *) die "Update 95 to 102 must be installed first" ;; esac
[ ! -e "$B" ] || die "$B already exists (run before?)"
mkdir -p "$B"
cp -a /usr/local/bin/mcpanel "$B/mcpanel"
systemctl stop mcpanel
cp -a /var/lib/mcpanel "$B/data"
install -m 0755 mcpanel /usr/local/bin/mcpanel
systemctl start mcpanel
systemctl is-active mcpanel
/usr/local/bin/mcpanel version
