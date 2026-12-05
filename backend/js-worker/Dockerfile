# syntax=docker/dockerfile:1.7

FROM node:24-bookworm-slim AS libraries
WORKDIR /src/js-worker
COPY js-worker/package.json js-worker/package-lock.json js-worker/bundle.mjs ./
RUN npm ci --ignore-scripts --no-audit --no-fund && npm run build

FROM rust:1.100-bookworm AS builder
ARG CARGO_BUILD_JOBS=4
RUN apt-get update \
    && apt-get install -y --no-install-recommends cmake libclang-dev \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /src/js-worker
COPY js-worker/Cargo.toml js-worker/Cargo.lock js-worker/build.rs ./
COPY js-worker/src ./src
COPY --from=libraries /src/js-worker/bundled ./bundled
COPY proto /src/proto
RUN cargo build --release --locked

FROM debian:bookworm-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd -g 65532 yuki \
    && useradd -u 65532 -g 65532 -M -s /usr/sbin/nologin yuki

COPY --from=builder /src/js-worker/target/release/yuki-js-worker /usr/local/bin/yuki-js-worker
RUN chmod 0755 /usr/local/bin/yuki-js-worker

EXPOSE 8090
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/yuki-js-worker"]
