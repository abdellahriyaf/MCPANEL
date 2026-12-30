#!/bin/sh
# Usage (from the source folder, after building ./mcpanel): sudo sh scripts/install-u97.sh
# Needs Update 95 or 96 installed. Replaces the panel program only; no service files change.
set -eu
cd "$(dirname "$0")/.."
B=/root/mcpanel-before-u97
die() { echo "ERROR: $*" >&2; exit 1; }
[ "$(id -u)" = 0 ] || die "run with sudo"
[ "$(./mcpanel version)" = u97 ] || die "build ./mcpanel first"
case "$(/usr/local/bin/mcpanel version)" in u95|u96) ;; *) die "Update 95 or 96 must be installed first" ;; esac
[ ! -e "$B" ] || die "$B already exists (run before?)"
mkdir -p "$B"
cp -a /usr/local/bin/mcpanel "$B/mcpanel"
systemctl stop mcpanel
cp -a /var/lib/mcpanel "$B/data"
install -m 0755 mcpanel /usr/local/bin/mcpanel
systemctl start mcpanel
systemctl is-active mcpanel
/usr/local/bin/mcpanel version
