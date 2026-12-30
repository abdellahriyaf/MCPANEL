#!/usr/bin/env bash
# Puts HTTPS in front of the panel with Caddy. Usage: sudo ./enable-https.sh name.duckdns.org
set -euo pipefail
domain=${1:?give your domain name}
[[ $domain =~ ^[A-Za-z0-9.-]+$ ]] || { echo "bad domain"; exit 1; }
if ss -ltnH '( sport = :80 or sport = :443 )' | grep -v caddy | grep -q .; then
  echo "Port 80 or 443 is already in use. Nothing was changed."; exit 1
fi
apt-get update && apt-get install -y caddy iptables-persistent
cp -n /etc/caddy/Caddyfile /etc/caddy/Caddyfile.before-mcpanel || true
printf '%s {\n\treverse_proxy 127.0.0.1:8080\n}\n' "$domain" > /etc/caddy/Caddyfile
for port in 80 443; do
  iptables -C INPUT -p tcp --dport $port -j ACCEPT 2>/dev/null || iptables -I INPUT -p tcp --dport $port -j ACCEPT
done
netfilter-persistent save
cp /etc/mcpanel/config.json /etc/mcpanel/config.json.before-https
python3 - <<'PY'
import json
p='/etc/mcpanel/config.json'
c=json.load(open(p)); c['trustedProxies']=['127.0.0.1/32']
json.dump(c,open(p,'w'),indent=2)
PY
systemctl restart caddy mcpanel
echo "Done. Also open ports 80 and 443 in the Oracle Cloud security list, then visit https://$domain"
