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
sed "s/__HOST_XRAY_IP__/${HOST_XRAY_IP}/g" "${CONF_TMPL}" > "${CONF_RUN}"
chown "${TUN_UID}:${TUN_UID}" "${CONF_RUN}"
chmod 0400 "${CONF_RUN}"

# 1. Pre-create tun0 owned by dedicated non-root yukitun user (UID 998).
ip tuntap add dev "${TUN_IFACE}" mode tun user "${TUN_UID}" || true
ip addr replace "${TUN_CIDR}" dev "${TUN_IFACE}"
ip link set dev "${TUN_IFACE}" mtu 1500 up

# 2. Policy routing: route all guest egress into tun0 EXCEPT traffic originated by yukitun
#    (UID 998) going to the host Xray gateway, and replies to CubeProxy control ports.
ip route replace default dev "${TUN_IFACE}" table 100
ip rule del fwmark 0x100 lookup main 2>/dev/null || true
ip rule del pref 200 lookup 100 2>/dev/null || true
ip rule add pref 100 fwmark 0x100 lookup main
ip rule add pref 200 lookup 100

# 3. Egress kill-switch (iptables): prevent any workspace process from bypassing tun0.
iptables -t mangle -F OUTPUT
# Mark host-gateway traffic from yukitun UID so it uses main table instead of looping into tun0.
iptables -t mangle -A OUTPUT -m owner --uid-owner "${TUN_UID}" -d "${HOST_XRAY_IP}" -p tcp --dport "${HOST_XRAY_PORT}" -j MARK --set-mark 0x100
iptables -t mangle -A OUTPUT -m owner --uid-owner "${TUN_UID}" -d "${HOST_XRAY_IP}" -p udp --dport "${HOST_XRAY_PORT}" -j MARK --set-mark 0x100
# Keep CubeProxy control-plane replies on main routing table (envd :49983 & yuki-sandboxd :49990).
iptables -t mangle -A OUTPUT -p tcp --sport 49983 -j MARK --set-mark 0x100
iptables -t mangle -A OUTPUT -p tcp --sport 49990 -j MARK --set-mark 0x100

iptables -F OUTPUT
# Workspace processes may use their own loopback services, with the control ports reserved.
iptables -A OUTPUT -o lo -m owner --uid-owner "$WORKSPACE_UID" -p tcp -m multiport --dports 49983,49990 -j REJECT --reject-with tcp-reset
iptables -A OUTPUT -o lo -j ACCEPT
iptables -A OUTPUT -o "${TUN_IFACE}" -j ACCEPT
iptables -A OUTPUT -m conntrack --ctstate ESTABLISHED,RELATED -p tcp --sport 49983 -j ACCEPT
iptables -A OUTPUT -m conntrack --ctstate ESTABLISHED,RELATED -p tcp --sport 49990 -j ACCEPT
iptables -A OUTPUT -m owner --uid-owner "${TUN_UID}" -d "${HOST_XRAY_IP}" -p tcp --dport "${HOST_XRAY_PORT}" -j ACCEPT
iptables -A OUTPUT -m owner --uid-owner "${TUN_UID}" -d "${HOST_XRAY_IP}" -p udp --dport "${HOST_XRAY_PORT}" -j ACCEPT
# Default deny all other direct egress (prevents raw socket bypass to private IPs / metadata).
iptables -A OUTPUT -j REJECT --reject-with icmp-net-prohibited

# The egress tunnel routes IPv4. Prevent workspace processes from reaching external IPv6 directly.
if [[ -e /proc/net/if_inet6 ]]; then
  ip6tables -I OUTPUT -o lo -m owner --uid-owner "$WORKSPACE_UID" -p tcp -m multiport --dports 49983,49990 -j REJECT --reject-with tcp-reset
  ip6tables -I OUTPUT ! -o lo -m owner --uid-owner "$WORKSPACE_UID" -j REJECT
fi

install -m 0444 /dev/null /run/yuki-tun/ready
if command -v restorecon >/dev/null && [[ -e /sys/fs/selinux/enforce ]]; then
  restorecon -F /run/yuki-tun /run/yuki-tun/ready
fi
echo "[yuki-sandbox] TUN egress kill-switch active -> ${HOST_XRAY_IP}:${HOST_XRAY_PORT}"
