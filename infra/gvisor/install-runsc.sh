#!/usr/bin/env bash
# Install gVisor's runsc and register it as a Docker runtime.
# Pin RUNSC_VERSION to a release from https://github.com/google/gvisor/releases
# for reproducible hosts; "latest" is convenient for a first local setup.
set -euo pipefail

if [ "$(id -u)" -ne 0 ]; then
    echo "run as root: sudo RUNSC_VERSION=<release> $0" >&2
    exit 1
fi

RUNSC_VERSION="${RUNSC_VERSION:-latest}"
ARCH="$(uname -m)"
case "$ARCH" in
    x86_64) RUNSC_ARCH=x86_64 ;;
    aarch64) RUNSC_ARCH=aarch64 ;;
    *) echo "unsupported architecture: $ARCH" >&2; exit 1 ;;
esac

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
URL="https://storage.googleapis.com/gvisor/releases/release/${RUNSC_VERSION}/${RUNSC_ARCH}/runsc"
echo "downloading $URL"
curl -fsSL "$URL" -o "$TMP/runsc"
install -m 0755 "$TMP/runsc" /usr/local/bin/runsc

# runsc install writes /etc/docker/daemon.json's runtimes entry and enables
# the runtime for Docker. Existing daemon.json content is preserved by runsc.
runsc install
systemctl restart docker

echo "registered Docker runtimes:"
docker info --format '{{json .Runtimes}}'
echo "runsc version:"
runsc --version
