#!/usr/bin/env bash
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
script_dir="$(cd "$(dirname "$0")" && pwd)"
apt-get update
apt-get install -y nginx curl
if ! id argus >/dev/null 2>&1; then
    useradd --system --home-dir /opt/argus --shell /usr/sbin/nologin argus
fi
mkdir -p /opt/argus/data/tenants
binary_src=""
if [ "${1:-}" != "" ] && [ -f "$1" ]; then
    binary_src="$1"
elif [ -f "$script_dir/api" ]; then
    binary_src="$script_dir/api"
elif [ -f "$script_dir/argus-api" ]; then
    binary_src="$script_dir/argus-api"
fi
if [ -n "$binary_src" ]; then
    install -m 0755 "$binary_src" /opt/argus/api
fi
if [ -f "$script_dir/api.env" ]; then
    install -m 0600 "$script_dir/api.env" /opt/argus/api.env
    chown argus:argus /opt/argus/api.env
fi
install -m 0644 "$script_dir/argus-api.service" /etc/systemd/system/argus-api.service
install -m 0644 "$script_dir/nginx-api.conf" /etc/nginx/sites-available/api.anyscapelabs.com
ln -sf /etc/nginx/sites-available/api.anyscapelabs.com /etc/nginx/sites-enabled/api.anyscapelabs.com
rm -f /etc/nginx/sites-enabled/default
if [ -f /opt/argus/api.env ]; then
    chmod 0600 /opt/argus/api.env
fi
chown -R argus:argus /opt/argus/data
systemctl daemon-reload
systemctl enable nginx
nginx -t
systemctl restart nginx
if [ -f /opt/argus/api ] && [ -f /opt/argus/api.env ]; then
    systemctl enable argus-api
    systemctl restart argus-api
fi
