#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"

: "${E2B_API_KEY:?E2B_API_KEY is required}"
E2B_CLI="${E2B_CLI:-e2b}"
TEMPLATE_NAME="${E2B_TEMPLATE_NAME:-yuki-desktop-v1}"

"$E2B_CLI" template create "$TEMPLATE_NAME" \
    --dockerfile Dockerfile \
    --cmd "/opt/yuki/start-desktop.sh" \
    --ready-cmd "curl -fsS --max-time 2 http://127.0.0.1:6080/vnc.html >/dev/null" \
    --cpu-count 2 \
    --memory-mb 4096 \
    --min-free-disk-mb 0
