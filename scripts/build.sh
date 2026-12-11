#!/bin/sh
# Cross-build locally; no hosted CI, release upload, package service or signing fee.
set -eu
cd "$(dirname "$0")/.."
version=${AIS_VERSION:-0.1.0-rc10}
mkdir -p dist
for target in darwin/arm64 darwin/amd64 linux/arm64 linux/amd64 windows/amd64 windows/arm64; do
 os=${target%/*}; arch=${target#*/}; suffix=
 [ "$os" != windows ] || suffix=.exe
 CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags="-s -w -X ais/internal/ais.Version=$version" -o "dist/ais-$os-$arch$suffix" ./cmd/ais
done
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X ais/internal/ais.Version=$version" -o dist/ais ./cmd/ais
(cd dist && shasum -a 256 ais-darwin-amd64 ais-darwin-arm64 ais-linux-amd64 ais-linux-arm64 ais-windows-amd64.exe ais-windows-arm64.exe) > dist/SHA256SUMS
printf '%s\n' 'Local builds complete; other architectures are compile-tested, not runtime-certified.'
