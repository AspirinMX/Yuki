#!/usr/bin/env bash
# Configures in-sandbox TUN transparent forwarding + egress kill-switch before dropping
# to non-root workspace privileges. Run once during microVM boot by init/entrypoint.
set -euo pipefail
export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin

HOST_XRAY_IP="${SANDBOX_HOST_XRAY_IP:-169.254.1.1}"
HOST_XRAY_PORT="${SANDBOX_HOST_XRAY_PORT:-10808}"
TUN_UID="${SANDBOX_TUN_UID:-998}"
WORKSPACE_UID=1000
TUN_IFACE="tun0"
TUN_CIDR="198.18.0.1/30"
CONF_TMPL="/etc/yuki-sandbox/guest-xray-tun.json"
CONF_RUN="/run/yuki-tun/guest-xray-tun.json"

install -d -m 0755 /run/yuki-tun
rm -f /run/yuki-tun/ready
sed -e "s/__HOST_XRAY_IP__/${HOST_XRAY_IP}/g" \
    -e "s/__HOST_XRAY_PORT__/${HOST_XRAY_PORT}/g" \
    "${CONF_TMPL}" > "${CONF_RUN}"
chown "${TUN_UID}:${TUN_UID}" "${CONF_RUN}"
chmod 0400 "${CONF_RUN}"

# 1. Pre-create tun0 owned by dedicated non-root yukitun user (UID 998).
#    The guest /dev/net/tun is root-only, so grant the forwarder account access
#    before Xray attaches to the pre-created interface.
chgrp "${TUN_UID}" /dev/net/tun && chmod 0660 /dev/net/tun
ip tuntap add dev "${TUN_IFACE}" mode tun user "${TUN_UID}" || true
ip addr replace "${TUN_CIDR}" dev "${TUN_IFACE}"
ip link set dev "${TUN_IFACE}" mtu 1500 up

# 2. Policy routing: route all guest egress into tun0 EXCEPT traffic originated by yukitun
#    (UID 998) going to the host Xray gateway, and replies to CubeProxy control ports.
ip route replace default dev "${TUN_IFACE}" table 100

# Pin the host Xray/SOCKS gateway to the sandbox uplink with an explicit source
# address. The policy-routing lookup (table 100) runs before skb marks are
# applied; without this route it selects tun0's address, so packets leave eth0
# with 198.18.0.1 as their source and are rejected upstream.
UP_DEV="$(ip -4 route show default | awk '/^default/ {print $5; exit}')"
UP_GW="$(ip -4 route show default | awk '/^default/ {print $3; exit}')"
UP_IP="$(ip -4 -o addr show dev "${UP_DEV}" 2>/dev/null | awk '{print $4}' | cut -d/ -f1 | head -n1)"
if [[ -n "${UP_DEV}" && -n "${UP_IP}" ]]; then
  ip route replace "${HOST_XRAY_IP}/32" via "${UP_GW}" dev "${UP_DEV}" src "${UP_IP}" table 100
fi

ip rule del fwmark 0x100 lookup main 2>/dev/null || true
ip rule del pref 200 lookup 100 2>/dev/null || true
ip rule add pref 100 fwmark 0x100 lookup main
ip rule add pref 200 lookup 100

# 3. Egress kill-switch (iptables): prevent any workspace process from bypassing tun0.
iptables -t mangle -F OUTPUT
# Keep CubeProxy control-plane replies on main routing table (envd :49983 & yuki-sandboxd :49990).
# The host-gateway traffic is handled by the explicit source route above.
iptables -t mangle -A OUTPUT -p tcp --sport 49983 -j MARK --set-mark 0x100
iptables -t mangle -A OUTPUT -p tcp --sport 49990 -j MARK --set-mark 0x100

iptables -F OUTPUT
# Workspace processes may use their own loopback services, with the control ports reserved.
# The microVM kernel has no xt_multiport/REJECT/owner modules, so use plain
# --dport/DROP and reserve the control ports for all local callers.
iptables -A OUTPUT -o lo -p tcp --dport 49983 -j DROP
iptables -A OUTPUT -o lo -p tcp --dport 49990 -j DROP
iptables -A OUTPUT -o lo -j ACCEPT
iptables -A OUTPUT -o "${TUN_IFACE}" -j ACCEPT
iptables -A OUTPUT -m conntrack --ctstate ESTABLISHED,RELATED -p tcp --sport 49983 -j ACCEPT
iptables -A OUTPUT -m conntrack --ctstate ESTABLISHED,RELATED -p tcp --sport 49990 -j ACCEPT
iptables -A OUTPUT -d "${HOST_XRAY_IP}" -p tcp --dport "${HOST_XRAY_PORT}" -j ACCEPT
iptables -A OUTPUT -d "${HOST_XRAY_IP}" -p udp --dport "${HOST_XRAY_PORT}" -j ACCEPT
# Default deny all other direct egress (prevents raw socket bypass to private IPs / metadata).
iptables -A OUTPUT -j DROP

# The egress tunnel routes IPv4. Prevent workspace processes from reaching external IPv6 directly.
if [[ -e /proc/net/if_inet6 ]]; then
  ip6tables -I OUTPUT -o lo -p tcp --dport 49983 -j DROP
  ip6tables -I OUTPUT -o lo -p tcp --dport 49990 -j DROP
  ip6tables -I OUTPUT ! -o lo -j DROP
fi

install -m 0444 /dev/null /run/yuki-tun/ready
if command -v restorecon >/dev/null && [[ -e /sys/fs/selinux/enforce ]]; then
  restorecon -F /run/yuki-tun /run/yuki-tun/ready
fi
echo "[yuki-sandbox] TUN egress kill-switch active -> ${HOST_XRAY_IP}:${HOST_XRAY_PORT}"
