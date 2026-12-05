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

# Pinned Obscura release and its published SHA-256. Update both together.
ARG OBSCURA_VERSION=0.2.8
ARG OBSCURA_SHA256=f651a7f478affbc386d2b1a64b8583893b7d81760fb00de7b1ce75a7f8c244ec

ENV DEBIAN_FRONTEND=noninteractive \
    LANG=C.UTF-8 \
    LC_ALL=C.UTF-8 \
    NODE_MAJOR=22 \
    COREPACK_HOME=/usr/local/share/corepack \
    PNPM_HOME=/usr/local/share/pnpm \
    PATH="/home/workspace/.local/bin:/usr/local/share/pnpm:/usr/local/bin:/usr/bin:/bin"

# 1. Install Python 3, Node.js 22 LTS, Git, CLI tools, and iptables.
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

# 2. Create separated non-root accounts:
#    - sandboxd (UID 999): owns yuki-sandboxd control process & auth token
#    - workspace(UID 1000): unprivileged user running all AI shell commands & code
#    - browser  (UID 1001): owns the single Obscura process
RUN export PATH="/usr/sbin:/sbin:$PATH" \
    && groupadd -g 999 sandboxd && useradd -u 999 -g 999 -M -s /usr/sbin/nologin sandboxd \
    && groupadd -g 1000 workspace && useradd -u 1000 -g 1000 -m -d /home/workspace -s /bin/bash workspace \
    && groupadd -g 1001 browser && useradd -u 1001 -g 1001 -M -d /run/yuki-browser -s /usr/sbin/nologin browser \
    && mkdir -p /workspace /tmp/yuki-sandboxd \
    && chown 1000:1000 /workspace \
    && chmod 2770 /workspace \
    && chown 999:1000 /tmp/yuki-sandboxd \
    && chmod 0710 /tmp/yuki-sandboxd

# 3. Install the pinned Obscura headless browser. It is not Chromium and has no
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

# 4. Copy static yuki-sandboxd and guest firewall setup.
COPY --from=builder /out/yuki-sandboxd /usr/local/bin/yuki-sandboxd
COPY --chmod=0755 sandbox/network/egress-setup.sh /usr/local/bin/yuki-egress-setup
RUN chown 999:root /usr/local/bin/yuki-sandboxd \
    && chmod 0500 /usr/local/bin/yuki-sandboxd \
    && /sbin/setcap cap_setgid,cap_setuid,cap_kill=ep /usr/local/bin/yuki-sandboxd

# 5. Bake CubeSandbox envd and the root boot entrypoint. The entrypoint reads
#    the per-sandbox token from envd, installs the guest firewall, then drops
#    to sandboxd (UID 999/GID 1000). tini reaps orphaned children as PID 1.
COPY --from=envd-src /usr/bin/envd /usr/bin/envd
COPY sandbox/images/base/entrypoint.sh /usr/local/bin/yuki-entrypoint
RUN export PATH="/usr/sbin:/sbin:$PATH" \
    && chmod 0755 /usr/local/bin/yuki-entrypoint \
    && groupadd -g 997 envd \
    && useradd -u 997 -g 997 -M -d /tmp -s /usr/sbin/nologin envd \
    && install -o 997 -g 997 -m 0640 /dev/null /var/log/envd.log \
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
