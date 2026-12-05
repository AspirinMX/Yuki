#!/bin/sh
# Yuki sandbox microVM boot entrypoint.
#
# CubeSandbox starts the container as root during the trusted boot phase. This
# script:
#   1. starts envd (CubeSandbox readiness probe + POST /init data plane),
#   2. waits for the per-sandbox bearer token from envd POST /init,
#   3. installs the guest firewall on the CubeSandbox network,
#   4. drops to sandboxd (UID 999, GID 1000) with only the capability set it
#      needs to launch workspace shells (UID 1000).
set -eu

ENVD_PORT="${ENVD_PORT:-49983}"
ENVD_BIN="${ENVD_BIN:-/usr/bin/envd}"
ENVD_UID=997
SANDBOXD_UID=999
WORKSPACE_GID=1000
BROWSER_UID=1001
BROWSER_GID=1001
BASE_PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
export PATH="$BASE_PATH"

log() { printf '[yuki-entrypoint] %s\n' "$*" >&2; }

if [ "$(id -u)" -ne 0 ]; then
  log "must start as root (uid=$(id -u)); refusing to boot"
  exit 1
fi

install -d -m 0755 /run/yuki-network
rm -f /run/yuki-network/ready
install -d -o "$ENVD_UID" -g "$ENVD_UID" -m 0755 /run/e2b
install -d -o "$BROWSER_UID" -g "$BROWSER_GID" -m 0755 /run/yuki-browser
install -d -o "$BROWSER_UID" -g "$BROWSER_GID" -m 0700 /run/yuki-browser/tmp

# Obscura publishes its CDP address with mode 0600 as the browser UID, while
# sandboxd runs as a different UID. Keep the ready file readable so browser
# startup can complete without weakening the browser process itself.
(
  while :; do
    for f in /run/yuki-browser/cdp-*.addr; do
      [ -f "$f" ] || continue
      chmod 0644 "$f" 2>/dev/null || true
    done
    sleep 0.05
  done
) &
log "browser ready-file permission guard started"

# 1. envd runs as its own unprivileged identity so it can never share the
#    sandboxd control account or the workspace credentials.
if [ -x "$ENVD_BIN" ]; then
  install -o "$ENVD_UID" -g "$ENVD_UID" -m 0640 /dev/null /var/log/envd.log
  setpriv --reuid="$ENVD_UID" --regid="$ENVD_UID" --clear-groups \
    env -i PATH="$BASE_PATH" HOME=/tmp ENVD_PORT="$ENVD_PORT" \
      "$ENVD_BIN" -port "$ENVD_PORT" -isnotfc >>/var/log/envd.log 2>&1 &
  log "envd started as uid $ENVD_UID on :$ENVD_PORT"
else
  log "envd binary missing at $ENVD_BIN"
  exit 1
fi

# 2. CubeSandbox delivers create-time env vars via envd POST /init; envd keeps
#    them in its own state, so read them back through GET /envs. Credentials
#    never enter the long-lived workspace process environment.
envs_json=""
token=""
i=0
while [ "$i" -lt 2400 ]; do
  envs_json="$(curl --noproxy '*' -fsS --max-time 2 "http://127.0.0.1:$ENVD_PORT/envs" 2>/dev/null)" || envs_json=""
  if [ -n "$envs_json" ]; then
    token="$(printf '%s' "$envs_json" | jq -r 'first(.. | objects | .SANDBOX_AUTH_TOKEN? // empty) // empty' 2>/dev/null)" || token=""
    [ -n "$token" ] && break
  fi
  i=$((i + 1))
  sleep 0.05
done
if [ -z "$token" ]; then
  log "SANDBOX_AUTH_TOKEN was not delivered by envd /init; refusing to start sandboxd"
  exit 1
fi
log "received per-sandbox auth token"

# Apply the guest firewall while the entrypoint still runs as root.
if ! /usr/local/bin/yuki-egress-setup >/var/log/egress-setup.log 2>&1; then
  log "yuki-egress-setup failed; refusing to start sandboxd"
  cat /var/log/egress-setup.log >&2 || true
  exit 1
fi
install -m 0444 /dev/null /run/yuki-network/ready
log "sandbox egress policy ready"

# Drop to the control agent account after the network policy is installed.
# sandboxd removes the token from its environment before launching children.
log "launching sandboxd as uid $SANDBOXD_UID"
exec setpriv --reuid="$SANDBOXD_UID" --regid="$WORKSPACE_GID" --clear-groups --no-new-privs \
  --bounding-set=-all,+setuid,+setgid,+kill \
  --inh-caps=+setuid,+setgid,+kill --ambient-caps=+setuid,+setgid,+kill \
  env SANDBOX_AUTH_TOKEN="$token" /usr/local/bin/yuki-sandboxd "$@"
