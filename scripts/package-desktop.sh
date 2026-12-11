#!/bin/sh
# Package AIS Desktop release artifacts (macOS native + Windows cross-built).
set -eu
umask 022
cd "$(dirname "$0")/.."
version=${AIS_VERSION:-0.1.0-rc10}
arch=$(go env GOARCH)

AIS_VERSION="$version" sh scripts/build-desktop.sh

mkdir -p dist
stage=$(mktemp -d "$PWD/dist/.ais-desktop-pkg.XXXXXX")
trap 'rm -rf "$stage"' EXIT HUP INT TERM

pkg_list=""

if [ "$(go env GOOS)" = "darwin" ]; then
  pkg="ais-desktop-macos-${arch}-${version}"
  mkdir -p "$stage/$pkg"
  cp -R desktop/bin/AIS.app "$stage/$pkg/"
  cp docs/DESKTOP_GUIDE.md "$stage/$pkg/GUIDE.md"
  COPYFILE_DISABLE=1 tar -czf "dist/$pkg.tar.gz" -C "$stage" "$pkg"
  pkg_list="$pkg.tar.gz"
fi

for win_arch in amd64 arm64; do
  win_pkg="ais-desktop-windows-${win_arch}-${version}"
  mkdir -p "$stage/$win_pkg"
  (
    cd desktop
    GOOS=windows GOARCH="$win_arch" CGO_ENABLED=0 \
      go build -tags production -trimpath -buildvcs=false \
      -ldflags="-w -s -H windowsgui -X main.Version=$version" \
      -o "$stage/$win_pkg/ais-desktop.exe" .
  )
  cp docs/DESKTOP_GUIDE.md "$stage/$win_pkg/GUIDE.md"
  cp desktop/build/windows/icon.ico "$stage/$win_pkg/icon.ico"
  rm -f "dist/$win_pkg.zip"
  python3 - "$stage" "$win_pkg" "dist/$win_pkg.zip" <<'PY'
import pathlib, sys, zipfile
stage, folder, out = pathlib.Path(sys.argv[1]), sys.argv[2], sys.argv[3]
root = stage / folder
with zipfile.ZipFile(out, "w", compression=zipfile.ZIP_DEFLATED) as zf:
    for path in sorted(root.rglob("*")):
        zf.write(path, path.relative_to(stage).as_posix())
PY
  pkg_list="$pkg_list $win_pkg.zip"
done

(
  cd dist
  # shellcheck disable=SC2086
  shasum -a 256 $pkg_list
) > dist/DESKTOP_SHA256SUMS
printf 'Created desktop packages (%s) and dist/DESKTOP_SHA256SUMS\n' "$pkg_list"
