#!/bin/sh
# Lets one SSH public key run the panel's MCP tools, and nothing else.
# Usage: sudo sh scripts/setup-mcp-key.sh /path/to/key.pub      (run again to replace the key)
#        sudo sh scripts/setup-mcp-key.sh --remove
set -eu
KEYS=/etc/ssh/mcpanel_mcp_keys
CONF=/etc/ssh/sshd_config.d/60-mcpanel-mcp.conf
CMD="/usr/local/bin/mcpanel mcp-stdio -config /etc/mcpanel/config.json"
die() { echo "ERROR: $*" >&2; exit 1; }
reload() { systemctl reload ssh 2>/dev/null || systemctl reload sshd 2>/dev/null || echo "NOTE: ssh is not running as a service; new connections read the new settings"; }

[ "$(id -u)" = 0 ] || die "run with sudo"
if [ "${1:-}" = "--remove" ]; then
  rm -f "$KEYS" "$CONF"; reload; echo "MCP key removed."; exit 0
fi
[ -f "${1:-}" ] || die "give the public key file (ends in .pub)"
USER_NAME=$(systemctl show mcpanel.service -p User --value 2>/dev/null || true)
[ -n "$USER_NAME" ] || USER_NAME=mcpanel
id "$USER_NAME" >/dev/null 2>&1 || die "user $USER_NAME does not exist"
[ "$(id -u "$USER_NAME")" != 0 ] || die "the panel runs as root; refusing to give an AI key to root"

# Exactly one plain key line: "type base64 [comment]", so no options can be smuggled in.
KEY=$(tr -d '\r' < "$1" | grep -v '^[[:space:]]*$' || true)
[ "$(printf '%s\n' "$KEY" | wc -l)" = 1 ] || die "the file must hold one key"
case "$KEY" in "ssh-ed25519 "*) ;; *) die "not an ssh-ed25519 public key" ;; esac
printf '%s\n' "$KEY" | ssh-keygen -l -f - >/dev/null 2>&1 || die "the key is damaged"

SSHD=$(command -v sshd || echo /usr/sbin/sshd)
grep -Eq '^[[:space:]]*Include[[:space:]]+/etc/ssh/sshd_config\.d/' /etc/ssh/sshd_config || die "sshd_config does not include sshd_config.d"

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
[ ! -f "$CONF" ] || cp -p "$CONF" "$TMP/conf"
[ ! -f "$KEYS" ] || cp -p "$KEYS" "$TMP/keys"
restore() {
  rm -f "$CONF" "$KEYS"
  [ ! -f "$TMP/conf" ] || cp -p "$TMP/conf" "$CONF"
  [ ! -f "$TMP/keys" ] || cp -p "$TMP/keys" "$KEYS"
}

# Root owns the key file, so the panel itself cannot add keys.
printf 'restrict,command="%s" %s\n' "$CMD" "$KEY" > "$KEYS"
chown root:root "$KEYS"; chmod 644 "$KEYS"
cat > "$CONF" <<CONF_END
Match User $USER_NAME
    AuthorizedKeysFile $KEYS
    AuthenticationMethods publickey
    ForceCommand $CMD
    DisableForwarding yes
    PermitTTY no
    PermitUserRC no
CONF_END
chmod 644 "$CONF"
"$SSHD" -t || { restore; die "ssh rejected the new settings; nothing changed"; }
EFF=$("$SSHD" -T -C "user=$USER_NAME,host=client,addr=203.0.113.1") || { restore; die "could not check settings; nothing changed"; }
printf '%s\n' "$EFF" | grep -qx "authorizedkeysfile $KEYS" || { restore; die "another ssh setting overrides this one; nothing changed"; }
if printf '%s\n' "$EFF" | grep -q '^allowusers ' && ! printf '%s\n' "$EFF" | grep -qx "allowusers $USER_NAME"; then
  restore; die "sshd has AllowUsers without $USER_NAME; nothing changed"
fi

# sshd runs the forced command through the user's shell, so "nologin" would block it.
case "$(getent passwd "$USER_NAME" | cut -d: -f7)" in
  */nologin|*/false) usermod -s /bin/sh "$USER_NAME"; echo "Set the shell of $USER_NAME to /bin/sh (this key still only runs MCP)." ;;
esac
reload
echo "OK: the key can now run MCP as $USER_NAME."
