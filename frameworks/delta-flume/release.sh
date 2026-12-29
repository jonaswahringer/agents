#!/bin/sh
# Builds what install.sh downloads: ./release.sh <version> <folder>
set -eu

version="$1"
mkdir -p "$2"
out="$(cd "$2" && pwd)"
cd "$(dirname "$0")"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
for build in darwin-arm64 darwin-amd64 linux-arm64 linux-amd64; do
  CGO_ENABLED=0 GOOS="${build%-*}" GOARCH="${build#*-}" go build -trimpath \
    -ldflags "-s -w -X main.version=$version" -o "$work/delta-flume" ./src/cmd/delta-flume
  tar -czf "$out/delta-flume-$build.tar.gz" -C "$work" delta-flume
done
cd "$out"
if command -v sha256sum >/dev/null 2>&1; then
  sha256sum delta-flume-*.tar.gz
else
  shasum -a 256 delta-flume-*.tar.gz
fi >checksums.txt
