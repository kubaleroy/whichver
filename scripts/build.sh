#!/bin/sh
# Builds release binaries for every platform into dist/. Usage: scripts/build.sh [VERSION]
set -eu
cd "$(dirname "$0")/.."
version=${1:-0.1.0}
rm -rf dist && mkdir dist
for t in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
  os=${t%/*} arch=${t#*/} ext=
  [ "$os" = windows ] && ext=.exe
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath \
    -ldflags "-s -w -X main.Version=$version" -o "dist/whichver-$os-$arch$ext" ./cmd/whichver
done
cd dist && sha256sum whichver-* > SHA256SUMS
