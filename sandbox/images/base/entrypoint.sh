#!/bin/sh
# Yuki sandbox microVM boot entrypoint.
#
# CubeSandbox starts the container as root during the trusted boot phase. This
# script:
#   1. starts envd (CubeSandbox readiness probe + POST /init data plane),
#   2. waits for the per-sandbox bearer token that CubeSandbox delivers through
#      envd POST /init (create-time env vars never reach this process env),
#   3. installs the TUN policy routing + iptables egress kill-switch,
#   4. starts the guest Xray forwarder as yukitun (UID 998),
#   5. drops to sandboxd (UID 999, GID 1000) with only the capability set it
#      needs to launch workspace shells (UID 1000).
set -eu

ENVD_PORT="${ENVD_PORT:-49983}"
ENVD_BIN="${ENVD_BIN:-/usr/bin/envd}"
ENVD_UID=997
TUN_UID=998
SANDBOXD_UID=999
WORKSPACE_GID=1000
BASE_PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin

log() { printf '[yuki-entrypoint] %s\n' "$*" >&2; }

if [ "$(id -u)" -ne 0 ]; then
  log "must start as root (uid=$(id -u)); refusing to boot"
  exit 1
fi

install -d -m 0755 /run/yuki-tun
install -d -o "$ENVD_UID" -g "$ENVD_UID" -m 0755 /run/e2b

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
#    them in its own state, so read the token back through GET /envs. The token
#    never enters the container process environment wholesale.
token=""
i=0
while [ "$i" -lt 2400 ]; do
  token=$(curl --noproxy '*' -fsS --max-time 2 "http://127.0.0.1:$ENVD_PORT/envs" 2>/dev/null \
    | sed -n 's/.*"SANDBOX_AUTH_TOKEN"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p') || token=""
  [ -n "$token" ] && break
  i=$((i + 1))
  sleep 0.05
done
if [ -z "$token" ]; then
  log "SANDBOX_AUTH_TOKEN was not delivered by envd /init; refusing to start sandboxd"
  exit 1
fi
log "received per-sandbox auth token"

# 3. Trusted boot: policy routing + egress kill-switch. Fail closed so a
#    sandbox never runs with unmediated network access.
if ! /usr/local/bin/yuki-tun-setup >/var/log/tun-setup.log 2>&1; then
  log "yuki-tun-setup failed; refusing to boot unconfined"
  cat /var/log/tun-setup.log >&2 || true
  exit 1
fi
log "egress kill-switch ready"

# DNS queries leave through the SOCKS tunnel; force TCP so they are not lost
# when the upstream proxy does not relay UDP ASSOCIATE.
if [ -f /etc/resolv.conf ] && ! grep -q '^options .*use-vc' /etc/resolv.conf; then
  printf 'options use-vc\n' >> /etc/resolv.conf 2>/dev/null || true
fi

# 4. Guest Xray (UID 998) forwards tun0 traffic to the host Xray blacklist
#    proxy. CAP_NET_ADMIN/CAP_NET_RAW are needed to own the pre-created tun0.
if [ -r /run/yuki-tun/guest-xray-tun.json ] && [ -x /usr/local/bin/xray ]; then
  install -o "$TUN_UID" -g "$TUN_UID" -m 0640 /dev/null /var/log/xray.log
  setpriv --reuid="$TUN_UID" --regid="$TUN_UID" --clear-groups \
    --inh-caps=+net_admin,+net_raw --ambient-caps=+net_admin,+net_raw \
    env -i PATH="$BASE_PATH" XRAY_LOCATION_ASSET=/usr/local/share/xray \
      /usr/local/bin/xray run -config /run/yuki-tun/guest-xray-tun.json \
      >>/var/log/xray.log 2>&1 &
  log "guest xray started as uid $TUN_UID"
else
  log "guest xray configuration missing"
  exit 1
fi

# 5. Drop to the control-agent account. sandboxd unsets the token from its own
#    environment and never passes it to workspace shells.
log "launching sandboxd as uid $SANDBOXD_UID"
exec setpriv --reuid="$SANDBOXD_UID" --regid="$WORKSPACE_GID" --clear-groups \
  --inh-caps=+setuid,+setgid,+kill --ambient-caps=+setuid,+setgid,+kill \
  env SANDBOX_AUTH_TOKEN="$token" /usr/local/bin/yuki-sandboxd "$@"
