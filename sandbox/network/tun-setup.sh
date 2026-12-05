#!/usr/bin/env bash
# Configure the in-sandbox TUN routing table and egress kill-switch before
# dropping to the unprivileged workspace. Runs once during microVM boot.
set -euo pipefail
export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin

SOCKS5_ADDR="${SANDBOX_EGRESS_SOCKS5_ADDR:-}"
SOCKS5_PORT="${SANDBOX_EGRESS_SOCKS5_PORT:-1080}"
SOCKS5_UDP_ADDR="${SANDBOX_EGRESS_SOCKS5_UDP_ADDR:-}"
SOCKS5_UDP_MODE="${SANDBOX_EGRESS_SOCKS5_UDP_MODE:-udp}"
TUN_UID="${SANDBOX_TUN_UID:-998}"
TUN_IFACE="tun0"
CONF="/run/yuki-tun/hev-socks5-tunnel.yml"

log() { printf '[yuki-tun-setup] %s\n' "$*" >&2; }
die() { log "$*"; exit 1; }

[ -n "$SOCKS5_ADDR" ] || die "SANDBOX_EGRESS_SOCKS5_ADDR is required"
case "$SOCKS5_PORT" in
  '' | *[!0-9]*) die "invalid SANDBOX_EGRESS_SOCKS5_PORT '$SOCKS5_PORT'" ;;
esac
if [ "$SOCKS5_PORT" -lt 1 ] || [ "$SOCKS5_PORT" -gt 65535 ]; then
  die "invalid SANDBOX_EGRESS_SOCKS5_PORT '$SOCKS5_PORT'"
fi

install -d -m 0755 /run/yuki-tun
rm -f /run/yuki-tun/ready

# Render the upstream SOCKS5 configuration before the tunnel process starts.
/usr/local/bin/yuki-render-hev-config "$CONF"

# 1. Pre-create tun0 owned by the non-root tunnel account. hev-socks5-tunnel
#    attaches to the existing device and configures its address, MTU and state.
chgrp "$TUN_UID" /dev/net/tun && chmod 0660 /dev/net/tun
if ! ip link show "$TUN_IFACE" >/dev/null 2>&1; then
  ip tuntap add dev "$TUN_IFACE" mode tun user "$TUN_UID"
fi
ip link set dev "$TUN_IFACE" up

# Reverse-path filtering would reject packets arriving from the tunnel with
# external source addresses.
for f in /proc/sys/net/ipv4/conf/all/rp_filter "/proc/sys/net/ipv4/conf/${TUN_IFACE}/rp_filter"; do
  [ -w "$f" ] && printf '0\n' >"$f" || true
done

# 2. Policy routing: all egress enters tun0, except the tunnel's own SOCKS5
#    connections and CubeProxy control-plane replies.
ip route replace default dev "$TUN_IFACE" table 100

UP_LINE="$(ip -4 route show default | head -n1)"
UP_DEV="$(printf '%s\n' "$UP_LINE" | awk '{for (i=1;i<=NF;i++) if ($i=="dev") {print $(i+1); exit}}')"
UP_GW="$(printf '%s\n' "$UP_LINE" | awk '{for (i=1;i<=NF;i++) if ($i=="via") {print $(i+1); exit}}')"
[ -n "$UP_DEV" ] || die "no IPv4 default route found"
UP_IP="$(ip -4 -o addr show dev "$UP_DEV" 2>/dev/null | awk '{print $4}' | cut -d/ -f1 | head -n1)"

route_via_uplink() {
  local dst="$1/32"
  if [ -n "$UP_GW" ] && [ -n "$UP_IP" ]; then
    ip route replace "$dst" via "$UP_GW" dev "$UP_DEV" src "$UP_IP" table 100
  elif [ -n "$UP_GW" ]; then
    ip route replace "$dst" via "$UP_GW" dev "$UP_DEV" table 100
  elif [ -n "$UP_IP" ]; then
    ip route replace "$dst" dev "$UP_DEV" src "$UP_IP" table 100
  else
    ip route replace "$dst" dev "$UP_DEV" table 100
  fi
}

route_via_uplink "$SOCKS5_ADDR"
if [ -n "$SOCKS5_UDP_ADDR" ] && [ "$SOCKS5_UDP_ADDR" != "$SOCKS5_ADDR" ]; then
  route_via_uplink "$SOCKS5_UDP_ADDR"
fi

ip rule del fwmark 0x100 lookup main 2>/dev/null || true
ip rule del pref 200 lookup 100 2>/dev/null || true
ip rule add pref 100 fwmark 0x100 lookup main
ip rule add pref 200 lookup 100

# 3. Egress kill-switch. Only the tunnel interface, loopback and the
#    configured SOCKS5 upstream may receive traffic; everything else fails
#    closed, including private networks and cloud metadata.
iptables -t mangle -F OUTPUT
iptables -t mangle -A OUTPUT -p tcp --sport 49983 -j MARK --set-mark 0x100
iptables -t mangle -A OUTPUT -p tcp --sport 49990 -j MARK --set-mark 0x100

iptables -F OUTPUT
# Keep the control plane unreachable from unprivileged processes.
iptables -A OUTPUT -o lo -p tcp --dport 49983 -j DROP
iptables -A OUTPUT -o lo -p tcp --dport 49990 -j DROP
iptables -A OUTPUT -o lo -j ACCEPT
iptables -A OUTPUT -m conntrack --ctstate ESTABLISHED,RELATED -p tcp --sport 49983 -j ACCEPT
iptables -A OUTPUT -m conntrack --ctstate ESTABLISHED,RELATED -p tcp --sport 49990 -j ACCEPT

# The upstream proxy is allowed before the private-range block so deployments
# may place it on a private network.
iptables -A OUTPUT -d "$SOCKS5_ADDR" -p tcp --dport "$SOCKS5_PORT" -j ACCEPT
if [ "$SOCKS5_UDP_MODE" = "udp" ]; then
  # The SOCKS5 server may return a UDP relay address/port different from the
  # TCP endpoint, so allow all UDP to the trusted upstream hosts.
  iptables -A OUTPUT -d "$SOCKS5_ADDR" -p udp -j ACCEPT
  if [ -n "$SOCKS5_UDP_ADDR" ] && [ "$SOCKS5_UDP_ADDR" != "$SOCKS5_ADDR" ]; then
    iptables -A OUTPUT -d "$SOCKS5_UDP_ADDR" -p udp -j ACCEPT
  fi
fi

# Never let workspace traffic reach private, link-local, metadata or reserved
# destinations directly. 198.18.0.0/15 is deliberately not blocked: it is the
# tun0 address and the mapped-DNS fake-IP range.
for cidr in \
  0.0.0.0/8 10.0.0.0/8 100.64.0.0/10 127.0.0.0/8 169.254.0.0/16 \
  172.16.0.0/12 192.0.0.0/24 192.0.2.0/24 192.168.0.0/16 \
  198.51.100.0/24 203.0.113.0/24 224.0.0.0/4 240.0.0.0/4; do
  iptables -A OUTPUT -d "$cidr" -j DROP
done

# High-risk service and P2P/BitTorrent ports inherited from the previous
# egress baseline.
for port in 25 465 587 3333 4444 5555 6969 8333 9999 14433 14444 45700 51413; do
  iptables -A OUTPUT -p tcp --dport "$port" -j DROP
  iptables -A OUTPUT -p udp --dport "$port" -j DROP
done
iptables -A OUTPUT -p tcp --dport 6881:6889 -j DROP
iptables -A OUTPUT -p udp --dport 6881:6889 -j DROP

iptables -A OUTPUT -o "$TUN_IFACE" -j ACCEPT
iptables -A OUTPUT -j DROP

# The managed tunnel carries IPv4 only; prevent direct IPv6 egress.
if [ -e /proc/net/if_inet6 ] && command -v ip6tables >/dev/null 2>&1; then
  ip6tables -F OUTPUT
  ip6tables -A OUTPUT -o lo -p tcp --dport 49983 -j DROP
  ip6tables -A OUTPUT -o lo -p tcp --dport 49990 -j DROP
  ip6tables -A OUTPUT -o lo -j ACCEPT
  ip6tables -A OUTPUT -j DROP
fi

if command -v restorecon >/dev/null && [ -e /sys/fs/selinux/enforce ]; then
  restorecon -F /run/yuki-tun 2>/dev/null || true
fi
log "egress kill-switch active -> ${SOCKS5_ADDR}:${SOCKS5_PORT} (udp=${SOCKS5_UDP_MODE})"
