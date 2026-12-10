# syntax=docker/dockerfile:1.7

FROM node:25-bookworm-slim AS libraries
WORKDIR /src/js-worker
COPY js-worker/package.json js-worker/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm \
    npm ci --ignore-scripts --no-audit --no-fund
COPY js-worker/bundle.mjs ./
RUN npm run build

FROM rust:1.100-bookworm AS builder
ARG CARGO_BUILD_JOBS=4
RUN apt-get update \
    && apt-get install -y --no-install-recommends cmake libclang-dev \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /src/js-worker
COPY js-worker/Cargo.toml js-worker/Cargo.lock js-worker/build.rs ./
COPY --from=libraries /src/js-worker/bundled ./bundled
COPY proto /src/proto
# Pre-compile all Cargo dependencies in a cacheable Docker layer so source-only
# edits in js-worker/src/ skip recompiling deno_runtime/v8/tonic. Also archive
# cargo-registry JS/TS sources here since deno_runtime resolves them by their
# absolute build-time paths at runtime when no startup snapshot is embedded.
RUN mkdir -p src \
    && printf 'fn main() {}\n' > src/main.rs \
    && : > src/program_bindings.js \
    && cargo build --release --locked \
    && rm -rf src target/release/yuki-js-worker target/release/deps/yuki_js_worker* \
    && cd /usr/local/cargo/registry/src \
    && find . -type f \( -name '*.js' -o -name '*.mjs' -o -name '*.ts' \) -print0 \
       | tar --null -czf /src/js-sources.tar.gz -T -

COPY js-worker/src ./src
RUN touch src/main.rs src/program_bindings.js \
    && cargo build --release --locked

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

COPY --chmod=0755 --from=builder /src/js-worker/target/release/yuki-js-worker /usr/local/bin/yuki-js-worker

EXPOSE 8090
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/yuki-js-worker"]
