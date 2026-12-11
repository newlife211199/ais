#!/bin/sh
# Package macOS Universal and Windows offline installers.
set -eu
umask 022
cd "$(dirname "$0")/.."
version=${AIS_VERSION:-0.1.0-rc10}
name=ais-macos-universal-$version
win_name=ais-windows-$version
for arch in arm64 amd64; do
 [ -x "dist/ais-darwin-$arch" ] || { echo "Missing dist/ais-darwin-$arch; run make release first." >&2; exit 1; }
 [ -f "dist/ais-windows-$arch.exe" ] || { echo "Missing dist/ais-windows-$arch.exe; run make release first." >&2; exit 1; }
done
command -v lipo >/dev/null || { echo 'Apple lipo is required to build the universal package.' >&2; exit 1; }
stage=$(mktemp -d "$PWD/dist/.ais-package.XXXXXX")
trap 'rm -rf "$stage"' EXIT HUP INT TERM
mkdir "$stage/$name"
lipo -create dist/ais-darwin-arm64 dist/ais-darwin-amd64 -output "$stage/$name/ais"
chmod 755 "$stage/$name/ais"
cp scripts/install.sh scripts/uninstall.sh README.md "$stage/$name/"
cat > "$stage/$name/README.txt" <<EOF
AIS $version — macOS Intel and Apple Silicon

Install (no Go, admin rights, network or account migration required):
  sh install.sh

Open a new Terminal window after installation. AIS is added to your shell
startup file automatically; no source command is needed.

Check:
  ais doctor
  ais ls

Uninstall the command integration:
  sh uninstall.sh

The installer and uninstaller leave native AI CLIs and account credentials alone.
See the project README for profile cleanup and limitations.
EOF
COPYFILE_DISABLE=1 tar -czf "dist/$name.tar.gz" -C "$stage" "$name"

mkdir "$stage/$win_name"
cp dist/ais-windows-amd64.exe dist/ais-windows-arm64.exe scripts/install.ps1 scripts/uninstall.ps1 README.md "$stage/$win_name/"
cat > "$stage/$win_name/README.txt" <<EOF
AIS $version — Windows (Experimental)

Install in PowerShell (no Go or admin rights required):
  powershell -ExecutionPolicy Bypass -File install.ps1

Open a new terminal window after installation.

Check:
  ais doctor
  ais ls

Uninstall the command integration:
  powershell -ExecutionPolicy Bypass -File uninstall.ps1

The installer and uninstaller leave native AI CLIs and account credentials alone.
Note: Windows support is experimental; managed agy profiles require macOS.
EOF
rm -f "dist/$win_name.zip"
python3 - "$stage" "$win_name" "dist/$win_name.zip" <<'PY'
import pathlib, sys, zipfile
stage, folder, out = pathlib.Path(sys.argv[1]), sys.argv[2], sys.argv[3]
root = stage / folder
with zipfile.ZipFile(out, "w", compression=zipfile.ZIP_DEFLATED) as zf:
    for path in sorted(root.rglob("*")):
        zf.write(path, path.relative_to(stage).as_posix())
PY

(cd dist && shasum -a 256 "$name.tar.gz" "$win_name.zip") > dist/PACKAGE_SHA256SUMS
printf 'Created dist/%s.tar.gz, dist/%s.zip and dist/PACKAGE_SHA256SUMS\n' "$name" "$win_name"
