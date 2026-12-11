# AIS Desktop Local Build Guide

## Prerequisites

- **Go**: `1.25.2` (or `>= 1.25.0`)
- **Node.js & npm**: Used at build time only (`node v24.x` / `npm 11.x` verified; end users do not need Node.js or Go installed)
- **Wails 3 CLI** (for binding regeneration if Go service signatures change):
  ```sh
  go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0-beta.30
  ```
- **Platform native toolchain**:
  - macOS: Xcode Command Line Tools (`clang`, `codesign`, `Cocoa` & `WebKit` frameworks)
  - Linux: `webkit2gtk-4.1` & `gtk3` development headers (not runtime-tested in this environment)
  - Windows: MSVC / MinGW + WebView2 runtime (not runtime-tested in this environment)

## Pinned Dependencies

- Root (`go.mod`): `module ais`, `go 1.25.0`, zero external dependencies.
- Desktop Go (`desktop/go.mod` + `desktop/go.sum`): `github.com/wailsapp/wails/v3 v3.0.0-beta.30`, `github.com/fsnotify/fsnotify v1.10.1`.
- Desktop Frontend (`desktop/frontend/package.json` + `package-lock.json`): `vite ^8.0.5`, `typescript ^4.9.3`, `@wailsio/runtime`.

## Build Commands

```sh
# Install frontend deps (first time)
cd desktop/frontend && npm ci && cd ../..

# Build AIS CLI (unchanged pure stdlib binary)
make build

# Build AIS Desktop (production bundle + ad-hoc signed AIS.app on macOS)
make desktop-build

# Package AIS Desktop release archive + SHA256SUMS
make desktop-package

# Run Desktop Go tests + TypeScript typecheck
make desktop-test

# Regenerate Wails 3 TypeScript bindings (only after changing desktop/service.go methods)
cd desktop && wails3 generate bindings -ts -d frontend/bindings
```

### Windows Build (PowerShell, Experimental)

Requires **Go >= 1.25**, **Node.js >= 20**, a C compiler (`gcc` via MinGW/MSYS2 or MSVC), and the WebView2 runtime:

```powershell
cd desktop\frontend
npm ci
npx tsc --noEmit
npm run build
cd ..
$env:CGO_ENABLED = "1"
go build -tags production -trimpath -buildvcs=false -ldflags="-w -s -H windowsgui -X main.Version=0.1.0-rc9" -o bin\ais-desktop.exe .
```

Outputs on macOS:
- `desktop/bin/ais-desktop` (standalone binary, ~8.4 MiB)
- `desktop/bin/AIS.app` (macOS app bundle, ~10.0 MiB)
- `dist/ais-desktop-macos-arm64-0.1.0-rc9.tar.gz` + `dist/DESKTOP_SHA256SUMS`

Output on Windows:
- `desktop\bin\ais-desktop.exe` (standalone GUI binary)
