#!/usr/bin/env bash
set -euo pipefail
systemctl daemon-reload
systemctl enable argus-api
systemctl restart argus-api
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15; do
    if curl -fsS http://127.0.0.1:8080/v1/health; then
        exit 0
    fi
    sleep 2
done
systemctl status argus-api --no-pager || true
exit 1
