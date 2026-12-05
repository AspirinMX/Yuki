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

# ===== Stage 3: Build hev-socks5-tunnel from a pinned source tag =====
FROM debian:bookworm-slim AS hev-builder

ARG HEV_SOCKS5_TUNNEL_VERSION=2.20.0

RUN apt-get update && apt-get install -y --no-install-recommends \
        build-essential \
        ca-certificates \
        git \
        linux-libc-dev \
    && rm -rf /var/lib/apt/lists/* \
    && git clone --recursive --branch "${HEV_SOCKS5_TUNNEL_VERSION}" \
        https://github.com/heiher/hev-socks5-tunnel.git /src \
    && make -C /src \
    && test -x /src/bin/hev-socks5-tunnel

# ===== Stage 4: Hardened non-root OCI Sandbox Base Image =====
FROM debian:bookworm-slim

# Pinned Obscura release and its published SHA-256. Update both together.
ARG OBSCURA_VERSION=0.2.8
ARG OBSCURA_SHA256=f651a7f478affbc386d2b1a64b8583893b7d81760fb00de7b1ce75a7f8c244ec

# Upstream SOCKS5 used by the sandbox egress tunnel. These are deployment
# defaults; the backend overrides them per sandbox through CubeSandbox envVars.
ARG SANDBOX_EGRESS_SOCKS5_ADDR=
ARG SANDBOX_EGRESS_SOCKS5_PORT=1080
ARG SANDBOX_EGRESS_SOCKS5_UDP_MODE=udp
ARG SANDBOX_EGRESS_DNS_MODE=mapdns

ENV DEBIAN_FRONTEND=noninteractive \
    SANDBOX_EGRESS_SOCKS5_ADDR=${SANDBOX_EGRESS_SOCKS5_ADDR} \
    SANDBOX_EGRESS_SOCKS5_PORT=${SANDBOX_EGRESS_SOCKS5_PORT} \
    SANDBOX_EGRESS_SOCKS5_UDP_MODE=${SANDBOX_EGRESS_SOCKS5_UDP_MODE} \
    SANDBOX_EGRESS_DNS_MODE=${SANDBOX_EGRESS_DNS_MODE} \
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

# 2. Copy the hev-socks5-tunnel forwarder built in the pinned source stage.
COPY --from=hev-builder /src/bin/hev-socks5-tunnel /usr/local/bin/hev-socks5-tunnel
RUN chmod 0755 /usr/local/bin/hev-socks5-tunnel

# 3. Create separated non-root accounts:
#    - sandboxd (UID 999): owns yuki-sandboxd control process & auth token
#    - yukitun   (UID 998): owns guest TUN forwarder
#    - workspace(UID 1000): unprivileged user running all AI shell commands & code
#    - browser  (UID 1001): owns the single Obscura process
RUN export PATH="/usr/sbin:/sbin:$PATH" \
    && groupadd -g 999 sandboxd && useradd -u 999 -g 999 -M -s /usr/sbin/nologin sandboxd \
    && groupadd -g 998 yukitun && useradd -u 998 -g 998 -M -s /usr/sbin/nologin yukitun \
    && groupadd -g 1000 workspace && useradd -u 1000 -g 1000 -m -d /home/workspace -s /bin/bash workspace \
    && groupadd -g 1001 browser && useradd -u 1001 -g 1001 -M -d /run/yuki-browser -s /usr/sbin/nologin browser \
    && mkdir -p /workspace /tmp/yuki-sandboxd \
    && chown 1000:1000 /workspace \
    && chmod 2770 /workspace \
    && chown 999:1000 /tmp/yuki-sandboxd \
    && chmod 0710 /tmp/yuki-sandboxd

# 4. Install the pinned Obscura headless browser. It is not Chromium and has no
#    runtime browser dependencies; the release archive is checksum-verified.
RUN apt-get update && apt-get install -y --no-install-recommends \
        fontconfig \
        fonts-noto-cjk \
        fonts-noto-color-emoji \
    && curl -fsSL -o /tmp/obscura.tar.gz \
        "https://github.com/h4ckf0r0day/obscura/releases/download/v${OBSCURA_VERSION}/obscura-x86_64-linux.tar.gz" \
    && echo "${OBSCURA_SHA256}  /tmp/obscura.tar.gz" | sha256sum -c - \
    && mkdir -p /tmp/obscura /opt/yuki-browser \
    && tar -xzf /tmp/obscura.tar.gz -C /tmp/obscura \
    && install -m 0500 -o 1001 -g 1001 \
        "$(find /tmp/obscura -type f -name obscura -print -quit)" \
        /opt/yuki-browser/obscura \
    && rm -rf /tmp/obscura /tmp/obscura.tar.gz /var/lib/apt/lists/*

# 5. Copy static yuki-sandboxd and TUN network setup.
COPY --from=builder /out/yuki-sandboxd /usr/local/bin/yuki-sandboxd
COPY sandbox/network/tun-setup.sh /usr/local/bin/yuki-tun-setup
COPY sandbox/network/render-hev-config.sh /usr/local/bin/yuki-render-hev-config
RUN chown 999:root /usr/local/bin/yuki-sandboxd \
    && chmod 0500 /usr/local/bin/yuki-sandboxd \
    && /sbin/setcap cap_setgid,cap_setuid,cap_kill=ep /usr/local/bin/yuki-sandboxd \
    && chmod 0755 /usr/local/bin/yuki-tun-setup /usr/local/bin/yuki-render-hev-config

# 6. Bake CubeSandbox envd and the root boot entrypoint. The entrypoint starts
#    envd as UID 997, reads the per-sandbox token and SOCKS5 configuration from
#    envd /init, installs the egress kill-switch, starts hev-socks5-tunnel as
#    UID 998, then drops to sandboxd (UID 999/GID 1000). tini reaps orphaned
#    envd/tunnel children as PID 1.
COPY --from=envd-src /usr/bin/envd /usr/bin/envd
COPY sandbox/images/base/entrypoint.sh /usr/local/bin/yuki-entrypoint
RUN export PATH="/usr/sbin:/sbin:$PATH" \
    && chmod 0755 /usr/local/bin/yuki-entrypoint \
    && groupadd -g 997 envd \
    && useradd -u 997 -g 997 -M -d /tmp -s /usr/sbin/nologin envd \
    && install -o 997 -g 997 -m 0640 /dev/null /var/log/envd.log \
    && install -o 998 -g 998 -m 0640 /dev/null /var/log/hev-socks5-tunnel.log \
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
CMD ["--addr", ":49990", "--workspace", "/workspace", "--shell-uid", "1000", "--shell-gid", "1000", "--browser-bin", "/opt/yuki-browser/obscura"]
