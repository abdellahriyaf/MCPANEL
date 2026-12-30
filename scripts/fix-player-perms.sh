#!/bin/sh
# Restores group read/write on one server's player files. Runs as that server's game
# user (never root) and only touches files that user owns. Arg: the server folder.
set -eu
[ "$(id -u)" != 0 ] || { echo "refusing to run as root" >&2; exit 1; }
ROOT=${1:?server folder}
G=$(id -gn)
U=$(id -u)
for P in "$ROOT/world/playerdata" "$ROOT/world/players/data"; do
  [ -d "$P" ] && [ ! -L "$P" ] || continue
  find "$P" -user "$U" \( -type f -o -type d \) ! -group "$G" -exec chgrp "$G" {} +
  find "$P" -user "$U" -type f ! -perm -g=rw -exec chmod g+rw {} +
  find "$P" -user "$U" -type d \( ! -perm -g=rwx -o ! -perm -g=s \) -exec chmod g+rwxs {} +
done
