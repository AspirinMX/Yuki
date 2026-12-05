#!/bin/sh
# Yuki sandbox microVM boot entrypoint.
#
# CubeSandbox starts the container as root during the trusted boot phase. This
# script:
#   1. starts envd (CubeSandbox readiness probe + POST /init data plane),
#   2. waits for the per-sandbox bearer token and egress configuration that
#      CubeSandbox delivers through envd POST /init,
#   3. installs the TUN policy routing + iptables egress kill-switch,
#   4. starts hev-socks5-tunnel as yukitun (UID 998),
#   5. drops to sandboxd (UID 999, GID 1000) with only the capability set it
#      needs to launch workspace shells (UID 1000).
set -eu

ENVD_PORT="${ENVD_PORT:-49983}"
ENVD_BIN="${ENVD_BIN:-/usr/bin/envd}"
ENVD_UID=997
TUN_UID=998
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

install -d -m 0755 /run/yuki-tun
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

cube_env() {
  printf '%s' "$envs_json" | jq -r --arg key "$1" 'first(.. | objects | .[$key]? // empty) // empty' 2>/dev/null || true
}

# Backend-injected CubeSandbox envVars take precedence over image build args.
SOCKS5_ADDR="$(cube_env SANDBOX_EGRESS_SOCKS5_ADDR)"
[ -n "$SOCKS5_ADDR" ] || SOCKS5_ADDR="${SANDBOX_EGRESS_SOCKS5_ADDR:-}"
SOCKS5_PORT="$(cube_env SANDBOX_EGRESS_SOCKS5_PORT)"
[ -n "$SOCKS5_PORT" ] || SOCKS5_PORT="${SANDBOX_EGRESS_SOCKS5_PORT:-1080}"
SOCKS5_USERNAME="$(cube_env SANDBOX_EGRESS_SOCKS5_USERNAME)"
[ -n "$SOCKS5_USERNAME" ] || SOCKS5_USERNAME="${SANDBOX_EGRESS_SOCKS5_USERNAME:-}"
SOCKS5_PASSWORD="$(cube_env SANDBOX_EGRESS_SOCKS5_PASSWORD)"
[ -n "$SOCKS5_PASSWORD" ] || SOCKS5_PASSWORD="${SANDBOX_EGRESS_SOCKS5_PASSWORD:-}"
SOCKS5_UDP_ADDR="$(cube_env SANDBOX_EGRESS_SOCKS5_UDP_ADDR)"
[ -n "$SOCKS5_UDP_ADDR" ] || SOCKS5_UDP_ADDR="${SANDBOX_EGRESS_SOCKS5_UDP_ADDR:-}"
SOCKS5_UDP_MODE="$(cube_env SANDBOX_EGRESS_SOCKS5_UDP_MODE)"
[ -n "$SOCKS5_UDP_MODE" ] || SOCKS5_UDP_MODE="${SANDBOX_EGRESS_SOCKS5_UDP_MODE:-udp}"
DNS_MODE="$(cube_env SANDBOX_EGRESS_DNS_MODE)"
[ -n "$DNS_MODE" ] || DNS_MODE="${SANDBOX_EGRESS_DNS_MODE:-mapdns}"

export SANDBOX_EGRESS_SOCKS5_ADDR="$SOCKS5_ADDR"
export SANDBOX_EGRESS_SOCKS5_PORT="$SOCKS5_PORT"
export SANDBOX_EGRESS_SOCKS5_USERNAME="$SOCKS5_USERNAME"
export SANDBOX_EGRESS_SOCKS5_PASSWORD="$SOCKS5_PASSWORD"
export SANDBOX_EGRESS_SOCKS5_UDP_ADDR="$SOCKS5_UDP_ADDR"
export SANDBOX_EGRESS_SOCKS5_UDP_MODE="$SOCKS5_UDP_MODE"
export SANDBOX_EGRESS_DNS_MODE="$DNS_MODE"

# 3. Trusted boot: policy routing + egress kill-switch. Fail closed so a
#    sandbox never runs with unmediated network access.
if ! /usr/local/bin/yuki-tun-setup >/var/log/tun-setup.log 2>&1; then
  log "yuki-tun-setup failed; refusing to boot unconfined"
  cat /var/log/tun-setup.log >&2 || true
  exit 1
fi
log "egress kill-switch ready"

# 4. Point DNS at the configured resolver. Mapped DNS answers locally with
#    fake IPs so the upstream SOCKS5/Xray receives the original domain name.
case "$DNS_MODE" in
  mapdns)
    printf 'nameserver 198.18.0.2\noptions timeout:2 attempts:2\n' >/etc/resolv.conf 2>/dev/null \
      || log "warning: failed to write /etc/resolv.conf"
    ;;
  *)
    # Force TCP so DNS survives SOCKS5 servers without UDP ASSOCIATE.
    printf 'nameserver 1.1.1.1\nnameserver 8.8.8.8\noptions use-vc timeout:2 attempts:2\n' >/etc/resolv.conf 2>/dev/null \
      || log "warning: failed to write /etc/resolv.conf"
    ;;
esac

# 5. hev-socks5-tunnel (UID 998) forwards tun0 to the configured SOCKS5
#    upstream. CAP_NET_ADMIN is needed to own tun0 and set SO_MARK.
install -o "$TUN_UID" -g "$TUN_UID" -m 0640 /dev/null /var/log/hev-socks5-tunnel.log
setpriv --reuid="$TUN_UID" --regid="$TUN_UID" --clear-groups --no-new-privs \
  --bounding-set=-all,+net_admin,+net_raw \
  --inh-caps=+net_admin,+net_raw --ambient-caps=+net_admin,+net_raw \
  env -i PATH="$BASE_PATH" \
    /usr/local/bin/hev-socks5-tunnel /run/yuki-tun/hev-socks5-tunnel.yml \
    >>/var/log/hev-socks5-tunnel.log 2>&1 &
HEV_PID=$!
log "hev-socks5-tunnel started as uid $TUN_UID (pid $HEV_PID)"

i=0
while [ "$i" -lt 100 ]; do
  if ip -4 addr show dev tun0 2>/dev/null | grep -q 'inet 198\.18\.0\.1/' \
    && ip link show dev tun0 2>/dev/null | grep -q 'UP'; then
    break
  fi
  if ! kill -0 "$HEV_PID" 2>/dev/null; then
    log "hev-socks5-tunnel exited during startup"
    cat /var/log/hev-socks5-tunnel.log >&2 || true
    exit 1
  fi
  i=$((i + 1))
  sleep 0.1
done
if [ "$i" -ge 100 ]; then
  log "hev-socks5-tunnel did not bring up tun0 in time"
  cat /var/log/hev-socks5-tunnel.log >&2 || true
  exit 1
fi

install -m 0444 /dev/null /run/yuki-tun/ready
log "sandbox egress tunnel ready"

# 6. Drop to the control-agent account. sandboxd unsets the token from its own
#    environment and never passes it to workspace shells.
log "launching sandboxd as uid $SANDBOXD_UID"
exec setpriv --reuid="$SANDBOXD_UID" --regid="$WORKSPACE_GID" --clear-groups --no-new-privs \
  --bounding-set=-all,+setuid,+setgid,+kill \
  --inh-caps=+setuid,+setgid,+kill --ambient-caps=+setuid,+setgid,+kill \
  env SANDBOX_AUTH_TOKEN="$token" /usr/local/bin/yuki-sandboxd "$@"
