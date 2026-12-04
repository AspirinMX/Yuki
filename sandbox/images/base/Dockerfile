# syntax=docker/dockerfile:1.7

# ===== Stage 1: Build static Linux yuki-sandboxd guest agent =====
FROM golang:1.27-bookworm AS builder
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w" -o /out/yuki-sandboxd ./cmd/sandboxd

# ===== Stage 2: CubeSandbox envd data plane (pinned base) =====
# CubeSandbox v0.8.0 ships envd (readiness probe + POST /init data plane) in
# this base image. Pin the exact base the template was validated against.
FROM ghcr.io/tencentcloud/cubesandbox-base@sha256:127ca10b571c9790f8f08794fa91196edca86baba69acc86ff9995589bda68aa AS envd-src

# ===== Stage 3: Hardened non-root OCI Sandbox Base Image =====
FROM debian:bookworm-slim

# Host Xray / SOCKS gateway the guest tunnel forwards to. Override at build time
# for local deployments, e.g. --build-arg SANDBOX_HOST_XRAY_IP=10.0.2.2
# --build-arg SANDBOX_HOST_XRAY_PORT=7897.
ARG SANDBOX_HOST_XRAY_IP=169.254.1.1
ARG SANDBOX_HOST_XRAY_PORT=10808

ENV DEBIAN_FRONTEND=noninteractive \
    SANDBOX_HOST_XRAY_IP=${SANDBOX_HOST_XRAY_IP} \
    SANDBOX_HOST_XRAY_PORT=${SANDBOX_HOST_XRAY_PORT} \
    LANG=C.UTF-8 \
    LC_ALL=C.UTF-8 \
    NODE_MAJOR=22 \
    COREPACK_HOME=/usr/local/share/corepack \
    PNPM_HOME=/usr/local/share/pnpm \
    PATH="/home/workspace/.local/bin:/usr/local/share/pnpm:/usr/local/bin:/usr/bin:/bin"

# 1. Install Python 3, Node.js 22 LTS, Git, CLI dev tools, and TUN/iptables tools.
#    Explicitly omit sudo and strip SUID/SGID bits after installation.
RUN apt-get update && apt-get install -y --no-install-recommends \
        bash \
        ca-certificates \
        curl \
        fd-find \
        git \
        gnupg \
        iproute2 \
        iptables \
        libcap2-bin \
        jq \
        openssh-client \
        python3 \
        python3-pip \
        python3-venv \
        ripgrep \
        sqlite3 \
        tar \
        unzip \
        zip \
    && mkdir -p /etc/apt/keyrings \
    && curl -fsSL https://deb.nodesource.com/gpgkey/nodesource-repo.gpg.key \
        | gpg --dearmor -o /etc/apt/keyrings/nodesource.gpg \
    && echo "deb [signed-by=/etc/apt/keyrings/nodesource.gpg] https://deb.nodesource.com/node_${NODE_MAJOR}.x nodistro main" \
        > /etc/apt/sources.list.d/nodesource.list \
    && apt-get update && apt-get install -y --no-install-recommends nodejs \
    && corepack enable \
    && corepack install --global pnpm@10.27.0 \
    && pnpm add --global tsx typescript \
    && pip3 install --no-cache-dir --break-system-packages \
        uv numpy pandas matplotlib pillow openpyxl pypdf requests \
    && apt-get purge -y --auto-remove gnupg \
    && rm -rf /var/lib/apt/lists/* \
    # Strip all SUID/SGID bits to eliminate privilege escalation vectors
    && find / -xdev -perm /6000 -type f -exec chmod a-s {} +

# 2. Install Xray Core binary + bundled geoip.dat/geosite.dat for guest TUN transparent forwarding.
ARG XRAY_VERSION=v26.11.9
ENV XRAY_LOCATION_ASSET=/usr/local/share/xray
RUN mkdir -p /usr/local/share/xray \
    && curl -fsSL "https://github.com/XTLS/Xray-core/releases/download/${XRAY_VERSION}/Xray-linux-64.zip" -o /tmp/xray.zip \
    && unzip -q /tmp/xray.zip xray -d /usr/local/bin \
    && unzip -q /tmp/xray.zip geoip.dat geosite.dat -d /usr/local/share/xray \
    && chmod 0755 /usr/local/bin/xray \
    && chmod 0644 /usr/local/share/xray/geoip.dat /usr/local/share/xray/geosite.dat \
    && rm -f /tmp/xray.zip

# 3. Create separated non-root accounts:
#    - sandboxd (UID 999): owns yuki-sandboxd control process & auth token
#    - yukitun   (UID 998): owns guest TUN forwarder
#    - workspace(UID 1000): unprivileged user running all AI shell commands & code
RUN export PATH="/usr/sbin:/sbin:$PATH" \
    && groupadd -g 999 sandboxd && useradd -u 999 -g 999 -M -s /usr/sbin/nologin sandboxd \
    && groupadd -g 998 yukitun && useradd -u 998 -g 998 -M -s /usr/sbin/nologin yukitun \
    && groupadd -g 1000 workspace && useradd -u 1000 -g 1000 -m -d /home/workspace -s /bin/bash workspace \
    && mkdir -p /workspace /tmp/yuki-sandboxd /etc/yuki-sandbox /etc/yuki-sandbox/selinux \
    && chown 1000:1000 /workspace \
    && chmod 2770 /workspace \
    && chown 999:1000 /tmp/yuki-sandboxd \
    && chmod 0710 /tmp/yuki-sandboxd

# Install the locked Playwright runtime and its matching Chromium into a read-only system path.
ENV PLAYWRIGHT_BROWSERS_PATH=/opt/yuki-browser/chromium
COPY sandbox/browser/package.json sandbox/browser/pnpm-lock.yaml /opt/yuki-browser/
RUN pnpm --dir /opt/yuki-browser install --prod --frozen-lockfile --ignore-scripts \
    && pnpm --dir /opt/yuki-browser exec playwright install --with-deps --only-shell chromium \
    && apt-get install -y --no-install-recommends fonts-noto-cjk fonts-noto-color-emoji \
    && rm -rf /var/lib/apt/lists/*
# 4. Copy static yuki-sandboxd, TUN network config, and SELinux policy sources.
COPY --from=builder /out/yuki-sandboxd /usr/local/bin/yuki-sandboxd
COPY sandbox/network/guest-xray-tun.json /etc/yuki-sandbox/guest-xray-tun.json
COPY sandbox/network/tun-setup.sh /usr/local/bin/yuki-tun-setup
COPY sandbox/selinux/yuki_sandbox.te /etc/yuki-sandbox/selinux/yuki_sandbox.te
COPY sandbox/selinux/yuki_sandbox.fc /etc/yuki-sandbox/selinux/yuki_sandbox.fc
RUN chown 999:root /usr/local/bin/yuki-sandboxd \
    && chmod 0500 /usr/local/bin/yuki-sandboxd \
    && /sbin/setcap cap_setgid,cap_setuid,cap_kill=ep /usr/local/bin/yuki-sandboxd \
    && chmod 0755 /usr/local/bin/yuki-tun-setup \
    && chmod 0440 /etc/yuki-sandbox/guest-xray-tun.json \
    && chgrp 998 /etc/yuki-sandbox/guest-xray-tun.json \
    && sed -e 's/__HOST_XRAY_IP__/169.254.1.1/g' -e 's/__HOST_XRAY_PORT__/10808/g' /etc/yuki-sandbox/guest-xray-tun.json > /tmp/yuki-xray-test.json \
    && xray run -test -config /tmp/yuki-xray-test.json \
    && rm /tmp/yuki-xray-test.json

COPY sandbox/browser/worker.mjs /opt/yuki-browser/worker.mjs

# 5. Bake CubeSandbox envd and the root boot entrypoint. The entrypoint starts
#    envd as UID 997, reads the per-sandbox token from envd /init, installs the
#    egress kill-switch, starts guest Xray as UID 998, then drops to sandboxd
#    (UID 999/GID 1000). tini reaps orphaned envd/Xray children as PID 1.
COPY --from=envd-src /usr/bin/envd /usr/bin/envd
COPY sandbox/images/base/entrypoint.sh /usr/local/bin/yuki-entrypoint
RUN export PATH="/usr/sbin:/sbin:$PATH" \
    && chmod 0755 /usr/local/bin/yuki-entrypoint \
    && groupadd -g 997 envd \
    && useradd -u 997 -g 997 -M -d /tmp -s /usr/sbin/nologin envd \
    && install -o 997 -g 997 -m 0640 /dev/null /var/log/envd.log \
    && install -o 998 -g 998 -m 0640 /dev/null /var/log/xray.log \
    && apt-get update \
    && apt-get install -y --no-install-recommends tini \
    && rm -rf /var/lib/apt/lists/*

# CubeSandbox envd listens on :49983; yuki-sandboxd listens on :49990.
EXPOSE 49983 49990

# Boot as root only to install the trusted-boot network policy and drop
# privileges; every long-lived process runs as its own non-root account.
USER 0:0
WORKDIR /workspace
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/yuki-entrypoint"]
CMD ["--addr", ":49990", "--workspace", "/workspace", "--shell-uid", "1000", "--shell-gid", "1000", "--browser-worker", "/opt/yuki-browser/worker.mjs"]
