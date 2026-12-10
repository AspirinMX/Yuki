#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
cd "$SCRIPT_DIR"

: "${E2B_API_KEY:?E2B_API_KEY is required}"
read -r -a E2B_CMD <<< "${E2B_CLI:-e2b}"
TEMPLATE_NAME="${E2B_TEMPLATE_NAME:-${E2B_TEMPLATE_ID:-yuki-desktop-v1}}"

cleanup() {
    rm -f "$SCRIPT_DIR/yuki-desktopd"
}
trap cleanup EXIT

echo "Building static yuki-desktopd (linux/amd64)..."
(
    cd "$REPO_ROOT/backend"
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
        go build -trimpath -ldflags="-s -w" -o "$SCRIPT_DIR/yuki-desktopd" ./cmd/desktopd
)

"${E2B_CMD[@]}" template create "$TEMPLATE_NAME" \
    --dockerfile Dockerfile \
    --cmd "/opt/yuki/start-desktop.sh" \
    --ready-cmd "curl -fsS --max-time 2 http://127.0.0.1:6080/healthz >/dev/null" \
    --cpu-count 2 \
    --memory-mb 4096 \
    --min-free-disk-mb 0
