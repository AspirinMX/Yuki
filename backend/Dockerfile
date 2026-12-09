# syntax=docker/dockerfile:1.7

# One image per backend command. Pick the command with --build-arg SERVICE=...
ARG SERVICE=api

# ===== Build the selected static Linux binary =====
FROM golang:1.27-bookworm AS builder
ARG SERVICE
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations
COPY pkg ./pkg
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    case "$SERVICE" in \
        api | worker | summarizer | migrate | indexer | audit-sink) ;; \
        *) echo "unsupported SERVICE: $SERVICE" >&2; exit 1 ;; \
    esac \
    && mkdir -p /out \
    && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
       go build -trimpath -ldflags="-s -w" -o /out/yuki "./cmd/$SERVICE"

# ===== Shared minimal runtime base =====
FROM debian:bookworm-slim AS runtime-base
RUN export PATH="/usr/sbin:/sbin:$PATH" \
    && apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates tzdata \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd -g 65532 yuki \
    && useradd -u 65532 -g 65532 -M -s /usr/sbin/nologin yuki \
    && mkdir -p /app \
    && chown 65532:65532 /app

# ===== Runtime base with libvips for media-processing services =====
FROM runtime-base AS runtime-media
RUN export PATH="/usr/sbin:/sbin:$PATH" \
    && apt-get update \
    && apt-get install -y --no-install-recommends libvips-tools restic \
    && rm -rf /var/lib/apt/lists/*

FROM runtime-media AS runtime-api
FROM runtime-media AS runtime-worker
FROM runtime-base AS runtime-migrate
FROM runtime-base AS runtime-indexer
FROM runtime-base AS runtime-summarizer
FROM runtime-base AS runtime-audit-sink

# ===== CI fast path: package a prebuilt static binary =====
FROM runtime-${SERVICE} AS prebuilt
ARG SERVICE
COPY --chmod=0755 ${SERVICE} /usr/local/bin/yuki
EXPOSE 8080
USER 65532:65532
WORKDIR /app
ENTRYPOINT ["/usr/local/bin/yuki"]

# ===== Default standalone build =====
FROM runtime-${SERVICE} AS final
COPY --chmod=0755 --from=builder /out/yuki /usr/local/bin/yuki
EXPOSE 8080
USER 65532:65532
WORKDIR /app
ENTRYPOINT ["/usr/local/bin/yuki"]
