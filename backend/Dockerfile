# syntax=docker/dockerfile:1.7

# One image per backend command. Pick the command with --build-arg SERVICE=...
ARG SERVICE=api

# ===== Stage 1: Build the selected static Linux binary =====
FROM golang:1.27-bookworm AS builder
ARG SERVICE
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN case "$SERVICE" in \
        api | worker | migrate | indexer | audit-sink) ;; \
        *) echo "unsupported SERVICE: $SERVICE" >&2; exit 1 ;; \
    esac \
    && mkdir -p /out \
    && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
       go build -trimpath -ldflags="-s -w" -o /out/yuki "./cmd/$SERVICE"

# ===== Stage 2: Minimal runtime image =====
FROM debian:bookworm-slim
ARG SERVICE

RUN export PATH="/usr/sbin:/sbin:$PATH" \
    && apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates tzdata \
    && case "$SERVICE" in api | worker) apt-get install -y --no-install-recommends libvips-tools ;; esac \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd -g 65532 yuki \
    && useradd -u 65532 -g 65532 -M -s /usr/sbin/nologin yuki \
    && mkdir -p /app \
    && chown 65532:65532 /app

COPY --from=builder /out/yuki /usr/local/bin/yuki
RUN chmod 0755 /usr/local/bin/yuki

EXPOSE 8080
USER 65532:65532
WORKDIR /app
ENTRYPOINT ["/usr/local/bin/yuki"]
