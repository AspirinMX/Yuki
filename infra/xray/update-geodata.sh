#!/usr/bin/env bash
set -euo pipefail

# Refresh Xray geosite/geoip + threat-intel dat files locally (for volume mounting or rebuild).
OUT_DIR="${1:-$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/geodata}"
mkdir -p "${OUT_DIR}"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "${TMP_DIR}"' EXIT

echo "[xray-geodata] Downloading Loyalsoldier geosite.dat & geoip.dat..."
curl -fsSL --retry 3 "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat" -o "${TMP_DIR}/geosite.dat"
curl -fsSL --retry 3 "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat.sha256sum" -o "${TMP_DIR}/geosite.dat.sha256sum"
curl -fsSL --retry 3 "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat" -o "${TMP_DIR}/geoip.dat"
curl -fsSL --retry 3 "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat.sha256sum" -o "${TMP_DIR}/geoip.dat.sha256sum"
(cd "${TMP_DIR}" && sha256sum -c geosite.dat.sha256sum && sha256sum -c geoip.dat.sha256sum)

echo "[xray-geodata] Downloading threat-intel security-geosite.dat & security-geoip.dat..."
curl -fsSL --retry 3 "https://github.com/Chocolate4U/Iran-v2ray-rules/releases/latest/download/geosite.dat" -o "${TMP_DIR}/security-geosite.dat"
curl -fsSL --retry 3 "https://github.com/Chocolate4U/Iran-v2ray-rules/releases/latest/download/geoip.dat" -o "${TMP_DIR}/security-geoip.dat"

chmod 0644 "${TMP_DIR}"/*.dat
mv -f "${TMP_DIR}/geosite.dat" "${OUT_DIR}/geosite.dat"
mv -f "${TMP_DIR}/geoip.dat" "${OUT_DIR}/geoip.dat"
mv -f "${TMP_DIR}/security-geosite.dat" "${OUT_DIR}/security-geosite.dat"
mv -f "${TMP_DIR}/security-geoip.dat" "${OUT_DIR}/security-geoip.dat"

echo "[xray-geodata] Updated geodata files in ${OUT_DIR}"
