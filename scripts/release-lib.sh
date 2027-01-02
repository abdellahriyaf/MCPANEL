# Shared by install.sh and rollback.sh. Not run by itself.
# Expects BIN, CONFIG, STORE, WAIT and STABLE to be set.

die() { echo "ERROR: $*" >&2; exit 1; }

# num u127 -> 127
num() {
  case "$1" in u*[!0-9]* | u) return 1 ;; u*) echo "${1#u}" ;; *) return 1 ;; esac
}

setting() { sed -n "s/.*\"$1\"[[:space:]]*:[[:space:]]*\"\([^\"]*\)\".*/\1/p" "$CONFIG" 2>/dev/null | head -n 1; }

preflight_common() {
  [ "$(id -u)" = 0 ] || die "run with sudo"
  [ -f "$BIN" ] || die "no panel is installed at $BIN"
  DATA=$(setting dataDir)
  DATA=${DATA:-/var/lib/mcpanel}
  [ -f "$DATA/panel.db" ] || die "panel data not found at $DATA"
}

# The local address the panel listens on, or nothing if it cannot be checked.
address() {
  command -v curl >/dev/null 2>&1 || return 0
  a=$(setting listen)
  case "$a" in
    '') ;;
    :*) echo "127.0.0.1$a" ;;
    0.0.0.0:* | '[::]:'*) echo "127.0.0.1:${a##*:}" ;;
    *) echo "$a" ;;
  esac
}

answers() {
  a=$(address)
  [ -n "$a" ] && curl -s -o /dev/null --noproxy '*' --max-time 3 "http://$a/"
}

# True when the panel is up (and answers, if NEED_HTTP=1) and then keeps the same
# process for STABLE seconds, so a program that crashes and restarts is caught.
healthy() {
  i=0
  until systemctl is-active --quiet mcpanel && { [ "$NEED_HTTP" = 0 ] || answers; }; do
    i=$((i + 1))
    [ "$i" -lt "$WAIT" ] || return 1
    sleep 1
  done
  pid=$(systemctl show mcpanel -p MainPID --value)
  i=0
  while [ "$i" -lt "$STABLE" ]; do
    sleep 1
    systemctl is-active --quiet mcpanel || return 1
    [ "$(systemctl show mcpanel -p MainPID --value)" = "$pid" ] || return 1
    i=$((i + 1))
  done
}

# Replaces the program in one step, so a half-written file is never left behind.
put_program() {
  install -m 0755 "$1" "$BIN.new" && mv -f "$BIN.new" "$BIN" && return 0
  rm -f "$BIN.new"
  return 1
}

# put_data SOURCE KEEP: make the data folder a copy of SOURCE; the replaced data goes to KEEP.
put_data() {
  t="$DATA.restore.$$"
  cp -a "$1" "$t" || { rm -rf "$t"; return 1; }
  mv "$DATA" "$2" || { rm -rf "$t"; return 1; }
  mv "$t" "$DATA" || { mv "$2" "$DATA"; return 1; }
}
