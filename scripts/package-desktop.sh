#!/bin/sh
# Package AIS Desktop release artifact locally (macOS).
set -eu
umask 022
cd "$(dirname "$0")/.."
version=${AIS_VERSION:-0.1.0-rc9}
arch=$(go env GOARCH)

AIS_VERSION="$version" sh scripts/build-desktop.sh

mkdir -p dist
if [ "$(go env GOOS)" = "darwin" ]; then
  pkg="ais-desktop-macos-${arch}-${version}"
  stage=$(mktemp -d "$PWD/dist/.ais-desktop-pkg.XXXXXX")
  trap 'rm -rf "$stage"' EXIT HUP INT TERM
  mkdir -p "$stage/$pkg"
  cp -R desktop/bin/AIS.app "$stage/$pkg/"
  cp docs/DESKTOP_GUIDE.md "$stage/$pkg/GUIDE.md"
  COPYFILE_DISABLE=1 tar -czf "dist/$pkg.tar.gz" -C "$stage" "$pkg"
  (cd dist && shasum -a 256 "$pkg.tar.gz") > dist/DESKTOP_SHA256SUMS
  printf 'Created dist/%s.tar.gz and dist/DESKTOP_SHA256SUMS\n' "$pkg"
fi
