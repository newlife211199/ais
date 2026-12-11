#!/bin/sh
# Build AIS Desktop locally using pinned Go + Vite dependencies.
set -eu
cd "$(dirname "$0")/../desktop"
version=${AIS_VERSION:-0.1.0-rc10}

(cd frontend && npx tsc --noEmit && npm run build)

os=$(go env GOOS)
arch=$(go env GOARCH)
mkdir -p bin

case "$os" in
  darwin)
    CGO_ENABLED=1 CGO_CFLAGS="-mmacosx-version-min=12.0" CGO_LDFLAGS="-mmacosx-version-min=12.0" MACOSX_DEPLOYMENT_TARGET=12.0 \
      go build -tags production -trimpath -buildvcs=false -ldflags="-w -s -X main.Version=$version" -o bin/ais-desktop .
    rm -rf bin/AIS.app
    mkdir -p bin/AIS.app/Contents/MacOS bin/AIS.app/Contents/Resources
    cp bin/ais-desktop bin/AIS.app/Contents/MacOS/
    cp build/darwin/Info.plist bin/AIS.app/Contents/
    cp build/darwin/icons.icns bin/AIS.app/Contents/Resources/
    if [ -f build/darwin/Assets.car ]; then
      cp build/darwin/Assets.car bin/AIS.app/Contents/Resources/
    fi
    xattr -cr bin/AIS.app
    codesign --force --deep --sign - bin/AIS.app
    codesign --verify --deep --strict bin/AIS.app
    printf 'Built desktop/bin/AIS.app (%s/%s)\n' "$os" "$arch"
    ;;
  windows)
    CGO_ENABLED=0 go build -tags production -trimpath -buildvcs=false -ldflags="-w -s -H windowsgui -X main.Version=$version" -o bin/ais-desktop.exe .
    printf 'Built desktop/bin/ais-desktop.exe (%s/%s)\n' "$os" "$arch"
    ;;
  *)
    CGO_ENABLED=1 go build -tags production -trimpath -buildvcs=false -ldflags="-w -s -X main.Version=$version" -o bin/ais-desktop .
    printf 'Built desktop/bin/ais-desktop (%s/%s)\n' "$os" "$arch"
    ;;
esac
