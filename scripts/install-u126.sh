#!/bin/sh
# Usage (from the source folder, after building ./mcpanel): sudo sh scripts/install-u126.sh
# Needs Update 95 to 125 installed. Replaces the panel program only; no service files change.
set -eu
cd "$(dirname "$0")/.."
B=/root/mcpanel-before-u126
die() { echo "ERROR: $*" >&2; exit 1; }
[ "$(id -u)" = 0 ] || die "run with sudo"
[ "$(./mcpanel version)" = u126 ] || die "build ./mcpanel first (VERSION=u126)"
case "$(/usr/local/bin/mcpanel version)" in u125|u124|u123|u122|u121|u120|u119|u118|u117|u116|u115|u114|u113|u112|u111|u110|u109|u108|u107|u106|u105|u104|u95|u96|u97|u98|u99|u100|u101|u102|u103) ;; *) die "Update 95 to 125 must be installed first" ;; esac
[ ! -e "$B" ] || die "$B already exists (run before?)"
mkdir -p "$B"
cp -a /usr/local/bin/mcpanel "$B/mcpanel"
systemctl stop mcpanel
cp -a /var/lib/mcpanel "$B/data"
install -m 0755 mcpanel /usr/local/bin/mcpanel
systemctl start mcpanel
systemctl is-active mcpanel
/usr/local/bin/mcpanel version
