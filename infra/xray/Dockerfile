# syntax=docker/dockerfile:1.7

ARG XRAY_IMAGE=ghcr.io/xtls/xray-core:latest

# Stage 1: Fetch verified geosite.dat / geoip.dat (Loyalsoldier) and threat-intel
# security-geosite.dat / security-geoip.dat (malware, phishing, cryptominers).
FROM alpine:3.21 AS geodata

ARG GEOSITE_URL="https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat"
ARG GEOSITE_SHA_URL="https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat.sha256sum"
ARG GEOIP_URL="https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat"
ARG GEOIP_SHA_URL="https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat.sha256sum"
ARG SECURITY_GEOSITE_URL="https://github.com/Chocolate4U/Iran-v2ray-rules/releases/latest/download/geosite.dat"
ARG SECURITY_GEOIP_URL="https://github.com/Chocolate4U/Iran-v2ray-rules/releases/latest/download/geoip.dat"

WORKDIR /assets

RUN apk add --no-cache curl ca-certificates \
    && curl -fsSL --retry 3 "${GEOSITE_URL}" -o geosite.dat \
    && curl -fsSL --retry 3 "${GEOSITE_SHA_URL}" -o geosite.dat.sha256sum \
    && sha256sum -c geosite.dat.sha256sum \
    && curl -fsSL --retry 3 "${GEOIP_URL}" -o geoip.dat \
    && curl -fsSL --retry 3 "${GEOIP_SHA_URL}" -o geoip.dat.sha256sum \
    && sha256sum -c geoip.dat.sha256sum \
    && curl -fsSL --retry 3 "${SECURITY_GEOSITE_URL}" -o security-geosite.dat \
    && curl -fsSL --retry 3 "${SECURITY_GEOIP_URL}" -o security-geoip.dat \
    && rm -f *.sha256sum \
    && chmod 0644 /assets/*.dat

# Stage 2: Official distroless Xray-core image bundled with geodata & build-time config validation.
FROM ${XRAY_IMAGE}

ENV XRAY_LOCATION_ASSET=/usr/local/share/xray

COPY --from=geodata --chmod=0644 /assets/geosite.dat /usr/local/share/xray/geosite.dat
COPY --from=geodata --chmod=0644 /assets/geoip.dat /usr/local/share/xray/geoip.dat
COPY --from=geodata --chmod=0644 /assets/security-geosite.dat /usr/local/share/xray/security-geosite.dat
COPY --from=geodata --chmod=0644 /assets/security-geoip.dat /usr/local/share/xray/security-geoip.dat
COPY --chmod=0644 sandbox-egress.json /etc/xray/config.json

# Fail image build immediately if any geosite:/geoip:/ext: category or JSON rule is invalid.
RUN ["/usr/local/bin/xray", "run", "-test", "-c", "/etc/xray/config.json"]
