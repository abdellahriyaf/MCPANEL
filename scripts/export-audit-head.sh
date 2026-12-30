#!/bin/sh
set -eu
umask 077

# Send the locally verified audit-chain head to a separately administered collector.
# The collector key must be restricted server-side to an append-only command.
MCPANEL_BIN=${MCPANEL_BIN:-/usr/local/bin/mcpanel}
MCPANEL_CONFIG=${MCPANEL_CONFIG:-/etc/mcpanel/config.json}
: "${MCPANEL_AUDIT_COLLECTOR:?set user@host for the audit-head collector}"
: "${MCPANEL_AUDIT_SSH_KEY:?set path to the dedicated collector SSH key}"

collector_user=${MCPANEL_AUDIT_COLLECTOR%@*}
collector_host=${MCPANEL_AUDIT_COLLECTOR#*@}
case "$MCPANEL_AUDIT_COLLECTOR" in *"@"*) ;; *) echo "collector must be user@host" >&2; exit 2 ;; esac
case "$collector_user" in ''|*[!A-Za-z0-9_.-]*) echo "invalid collector user" >&2; exit 2 ;; esac
case "$collector_host" in ''|*[!A-Za-z0-9.-]*) echo "invalid collector host" >&2; exit 2 ;; esac
case "$MCPANEL_AUDIT_SSH_KEY" in
  /*) ;;
  *) echo "MCPANEL_AUDIT_SSH_KEY must be an absolute path" >&2; exit 2 ;;
esac
[ -x "$MCPANEL_BIN" ] || { echo "mcpanel binary is not executable" >&2; exit 2; }
[ -r "$MCPANEL_CONFIG" ] || { echo "mcpanel config is not readable" >&2; exit 2; }
[ -r "$MCPANEL_AUDIT_SSH_KEY" ] || { echo "collector SSH key is not readable" >&2; exit 2; }

head_line=$("$MCPANEL_BIN" audit-head -config "$MCPANEL_CONFIG")
printf '%s\n' "$head_line" | /usr/bin/ssh -T \
  -o BatchMode=yes \
  -o IdentitiesOnly=yes \
  -o StrictHostKeyChecking=yes \
  -i "$MCPANEL_AUDIT_SSH_KEY" \
  "$MCPANEL_AUDIT_COLLECTOR" append-mcpanel-audit-head
