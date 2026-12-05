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

# deno_runtime/telemetry extensions resolve lazy JS/TS sources by their
# absolute cargo-registry paths when no startup snapshot is embedded. Preserve
# those sources in the runtime image; otherwise the child V8 runtime panics
# with "No such file or directory" and the gRPC caller sees an EOF.
RUN cd /usr/local/cargo/registry/src \
    && find . -type f \( -name '*.js' -o -name '*.mjs' -o -name '*.ts' \) -print0 \
       | tar --null -czf /src/js-sources.tar.gz -T -

FROM debian:bookworm-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates tar \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd -g 65532 yuki \
    && useradd -u 65532 -g 65532 -M -s /usr/sbin/nologin yuki

COPY --from=builder /src/js-sources.tar.gz /tmp/js-sources.tar.gz
RUN mkdir -p /usr/local/cargo/registry/src \
    && tar -xzf /tmp/js-sources.tar.gz -C /usr/local/cargo/registry/src \
    && rm -f /tmp/js-sources.tar.gz

# deno_core records the extension ESM source by its build-time absolute path.
COPY --from=builder /src/js-worker/src/program_bindings.js /src/js-worker/src/program_bindings.js

COPY --from=builder /src/js-worker/target/release/yuki-js-worker /usr/local/bin/yuki-js-worker
RUN chmod 0755 /usr/local/bin/yuki-js-worker

EXPOSE 8090
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/yuki-js-worker"]
