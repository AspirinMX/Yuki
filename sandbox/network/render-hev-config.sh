#!/bin/sh
# Render the hev-socks5-tunnel YAML configuration for this sandbox.
#
# The SOCKS5 upstream is injected by the backend through CubeSandbox envVars;
# image build arguments provide deployment defaults for manual template use.
set -eu

OUT="${1:-/run/yuki-tun/hev-socks5-tunnel.yml}"
ADDR="${SANDBOX_EGRESS_SOCKS5_ADDR:-}"
PORT="${SANDBOX_EGRESS_SOCKS5_PORT:-1080}"
USERNAME="${SANDBOX_EGRESS_SOCKS5_USERNAME:-}"
PASSWORD="${SANDBOX_EGRESS_SOCKS5_PASSWORD:-}"
UDP_ADDR="${SANDBOX_EGRESS_SOCKS5_UDP_ADDR:-}"
UDP_MODE="${SANDBOX_EGRESS_SOCKS5_UDP_MODE:-udp}"
DNS_MODE="${SANDBOX_EGRESS_DNS_MODE:-mapdns}"

log() { printf '[yuki-hev-config] %s\n' "$*" >&2; }
die() { log "$*"; exit 1; }

is_ipv4() {
  case "$1" in
    '' | *[!0-9.]* | .* | *.) return 1 ;;
  esac
  case "$1" in
    *.*.*.*.*) return 1 ;;
  esac
  old_ifs=$IFS
  IFS=.
  # shellcheck disable=SC2086
  set -- $1
  IFS=$old_ifs
  [ "$#" -eq 4 ] || return 1
  for octet in "$@"; do
    case "$octet" in
      0 | [1-9] | [1-9][0-9] | 1[0-9][0-9] | 2[0-4][0-9] | 25[0-5]) ;;
      *) return 1 ;;
    esac
  done
  return 0
}

is_port() {
  case "$1" in
    '' | *[!0-9]*) return 1 ;;
  esac
  [ "${#1}" -le 5 ] || return 1
  [ "$1" -ge 1 ] 2>/dev/null && [ "$1" -le 65535 ] 2>/dev/null
}

validate_upstream_ip() {
  local_ip="$1"
  first_octet=$(printf '%s' "$local_ip" | cut -d. -f1)
  second_octet=$(printf '%s' "$local_ip" | cut -d. -f2)
  case "$first_octet" in
    0 | 127 | 224 | 225 | 226 | 227 | 228 | 229 | 23[0-9] | 24[0-9] | 25[0-5])
      die "$2 must not use a loopback, multicast or reserved address (got '$local_ip')"
      ;;
  esac
  if [ "$first_octet" = "198" ] && { [ "$second_octet" = "18" ] || [ "$second_octet" = "19" ]; }; then
    die "$2 must not use the sandbox TUN/mapped-DNS range 198.18.0.0/15 (got '$local_ip')"
  fi
}

validate_credential() {
  if printf '%s' "$2" | grep -q '[[:cntrl:]]'; then
    die "$1 contains control characters"
  fi
}

yaml_quote() {
  printf "'%s'" "$(printf '%s' "$1" | sed "s/'/''/g")"
}

[ -n "$ADDR" ] || die "SANDBOX_EGRESS_SOCKS5_ADDR is required"
is_ipv4 "$ADDR" || die "SANDBOX_EGRESS_SOCKS5_ADDR must be an IPv4 literal (got '$ADDR')"
validate_upstream_ip "$ADDR" SANDBOX_EGRESS_SOCKS5_ADDR
is_port "$PORT" || die "SANDBOX_EGRESS_SOCKS5_PORT must be 1-65535 (got '$PORT')"
case "$UDP_MODE" in
  udp | tcp) ;;
  *) die "SANDBOX_EGRESS_SOCKS5_UDP_MODE must be udp or tcp (got '$UDP_MODE')" ;;
esac
case "$DNS_MODE" in
  mapdns | system) ;;
  *) die "SANDBOX_EGRESS_DNS_MODE must be mapdns or system (got '$DNS_MODE')" ;;
esac
if [ -n "$UDP_ADDR" ]; then
  is_ipv4 "$UDP_ADDR" || die "SANDBOX_EGRESS_SOCKS5_UDP_ADDR must be an IPv4 literal (got '$UDP_ADDR')"
  validate_upstream_ip "$UDP_ADDR" SANDBOX_EGRESS_SOCKS5_UDP_ADDR
fi
if [ -n "$PASSWORD" ] && [ -z "$USERNAME" ]; then
  die "SANDBOX_EGRESS_SOCKS5_PASSWORD requires SANDBOX_EGRESS_SOCKS5_USERNAME"
fi
validate_credential SANDBOX_EGRESS_SOCKS5_USERNAME "$USERNAME"
validate_credential SANDBOX_EGRESS_SOCKS5_PASSWORD "$PASSWORD"

mkdir -p "$(dirname "$OUT")"
umask 077

{
  cat <<EOF
tunnel:
  name: tun0
  mtu: 1500
  multi-queue: false
  ipv4: 198.18.0.1
  icmp: 'reply'
socks5:
  address: '${ADDR}'
  port: ${PORT}
  udp: '${UDP_MODE}'
  mark: 256
  pipeline: false
EOF
  if [ -n "$UDP_ADDR" ]; then
    printf "  udp-address: '%s'\n" "$UDP_ADDR"
  fi
  if [ -n "$USERNAME" ]; then
    printf '  username: %s\n' "$(yaml_quote "$USERNAME")"
  fi
  if [ -n "$PASSWORD" ]; then
    printf '  password: %s\n' "$(yaml_quote "$PASSWORD")"
  fi
  if [ "$DNS_MODE" = "mapdns" ]; then
    cat <<'EOF'
mapdns:
  address: 198.18.0.2
  port: 53
  network: 198.19.0.0
  netmask: 255.255.0.0
  cache-size: 10000
EOF
  fi
  cat <<'EOF'
misc:
  connect-timeout: 10000
  tcp-read-write-timeout: 300000
  udp-read-write-timeout: 60000
  limit-nofile: 65535
  log-level: info
EOF
} >"$OUT"

if [ "$(id -u)" -eq 0 ]; then
  chown 998:998 "$OUT"
fi
chmod 0400 "$OUT"
