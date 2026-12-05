#!/bin/sh
# Keep the CubeSandbox routes and resolver, and filter traffic before the
# workspace or browser can start. This script runs as root inside the guest.
set -eu
export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin

if ! ip -4 route show default | grep -q '^default '; then
  printf '[yuki-egress-setup] no IPv4 default route found\n' >&2
  exit 1
fi

chain=YUKI_GUEST_EGRESS
control_ports='49983 49990'
blocked_ipv4='0.0.0.0/8 10.0.0.0/8 100.64.0.0/10 127.0.0.0/8 169.254.0.0/16
172.16.0.0/12 192.0.0.0/24 192.0.2.0/24 192.168.0.0/16 198.18.0.0/15
198.51.100.0/24 203.0.113.0/24 224.0.0.0/4 240.0.0.0/4'
blocked_ports='25 465 587 3333 4444 5555 6881:6889 6969 8333 9999 14433 14444 45700 51413'

# The platform can supply a private DNS resolver. Exempt only DNS traffic to
# the configured IPv4 resolvers, and leave the host's egress policy in effect.
resolvers="$(awk '$1 == "nameserver" && $2 ~ /^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$/ {print $2}' /etc/resolv.conf)"
{
  printf '*filter\n:%s - [0:0]\n' "$chain"
  for port in $control_ports; do
    printf -- '-A %s -o lo -p tcp --dport %s -j DROP\n' "$chain" "$port"
  done
  printf -- '-A %s -o lo -j RETURN\n' "$chain"
  for port in $control_ports; do
    printf -- '-A %s -m conntrack --ctstate ESTABLISHED,RELATED -p tcp --sport %s -j RETURN\n' "$chain" "$port"
  done
  for resolver in $resolvers; do
    for protocol in tcp udp; do
      printf -- '-A %s -d %s/32 -p %s --dport 53 -j RETURN\n' "$chain" "$resolver" "$protocol"
    done
  done
  for cidr in $blocked_ipv4; do
    printf -- '-A %s -d %s -j DROP\n' "$chain" "$cidr"
  done
  for port in $blocked_ports; do
    for protocol in tcp udp; do
      printf -- '-A %s -p %s --dport %s -j DROP\n' "$chain" "$protocol" "$port"
    done
  done
  printf 'COMMIT\n'
} | iptables-restore --wait --noflush
iptables --wait -C OUTPUT -j "$chain" 2>/dev/null || iptables --wait -I OUTPUT -j "$chain"

# CubeSandbox egress is configured for IPv4. Keep IPv6 confined to loopback.
if [ -e /proc/net/if_inet6 ]; then
  {
    printf '*filter\n:%s - [0:0]\n' "$chain"
    for port in $control_ports; do
      printf -- '-A %s -o lo -p tcp --dport %s -j DROP\n' "$chain" "$port"
    done
    printf -- '-A %s -o lo -j RETURN\n' "$chain"
    printf -- '-A %s -j DROP\n' "$chain"
    printf 'COMMIT\n'
  } | ip6tables-restore --wait --noflush
  ip6tables --wait -C OUTPUT -j "$chain" 2>/dev/null || ip6tables --wait -I OUTPUT -j "$chain"
fi

printf '[yuki-egress-setup] direct IPv4 egress policy installed\n'
