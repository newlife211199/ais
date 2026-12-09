#!/bin/sh
# Package the two locally built macOS architectures as one offline installer.
set -eu
umask 022
cd "$(dirname "$0")/.."
version=${AIS_VERSION:-0.1.0-rc4}
name=ais-macos-universal-$version
for arch in arm64 amd64; do
 [ -x "dist/ais-darwin-$arch" ] || { echo "Missing dist/ais-darwin-$arch; run make release first." >&2; exit 1; }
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

Activate in this terminal:
  . "\$HOME/.local/share/ais/env.sh"

To activate in future terminals, add this line to ~/.zshrc or ~/.bashrc:
  [ ! -f "\$HOME/.local/share/ais/env.sh" ] || . "\$HOME/.local/share/ais/env.sh"

Check:
  ais doctor
  ais ls

Uninstall the command integration:
  sh uninstall.sh

The installer and uninstaller leave native AI CLIs and account credentials alone.
See the project README for profile cleanup and limitations.
EOF
COPYFILE_DISABLE=1 tar -czf "dist/$name.tar.gz" -C "$stage" "$name"
(cd dist && shasum -a 256 "$name.tar.gz") > dist/PACKAGE_SHA256SUMS
printf 'Created dist/%s.tar.gz and dist/PACKAGE_SHA256SUMS\n' "$name"
