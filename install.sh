#!/bin/sh
# One-command installer for AIS CLI (macOS / Linux) and AIS Desktop (macOS).
# Verifies SHA256 checksums against GitHub Release sums before installing.
set -eu

REPO="newlife211199/ais"

say() { printf '%s\n' "$*"; }
fail() { printf 'ais install: %s\n' "$*" >&2; exit 1; }

command -v curl >/dev/null 2>&1 || fail "curl is required"
command -v tar >/dev/null 2>&1 || fail "tar is required"

sha256_file() {
  if command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  elif command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    fail "shasum or sha256sum is required"
  fi
}

verify_checksum() {
  file_path=$1
  asset_name=$2
  sums_file=$3
  expected=$(awk -v f="$asset_name" '$2 == f || $2 == ("*" f) {print $1; exit}' "$sums_file")
  [ -n "$expected" ] || fail "Checksum entry for $asset_name not found in $sums_file"
  actual=$(sha256_file "$file_path")
  [ "$expected" = "$actual" ] || fail "SHA256 mismatch for $asset_name (expected $expected, got $actual)"
}

uname_s=$(uname -s)
case "$uname_s" in
  Darwin) os="darwin" ;;
  Linux) os="linux" ;;
  *) fail "Unsupported OS: $uname_s (use install.ps1 on Windows)" ;;
esac

uname_m=$(uname -m)
case "$uname_m" in
  arm64|aarch64) arch="arm64" ;;
  x86_64|amd64) arch="amd64" ;;
  *) fail "Unsupported architecture: $uname_m" ;;
esac

resolve_version() {
  if [ -n "${AIS_VERSION:-}" ]; then
    printf '%s\n' "${AIS_VERSION#v}"
    return
  fi
  tag=""
  if atom=$(curl -fsSL "https://github.com/$REPO/releases.atom" 2>/dev/null); then
    tag=$(printf '%s' "$atom" | sed -n 's|.*/releases/tag/\(v[^"/?#<]*\).*|\1|p' | head -n 1)
  fi
  if [ -z "$tag" ] && api_json=$(curl -fsSL "https://api.github.com/repos/$REPO/releases?per_page=20" 2>/dev/null); then
    tag=$(printf '%s' "$api_json" | tr ',' '\n' | awk -F'"' '
      /"tag_name"/ { for (i=1;i<=NF;i++) if ($i=="tag_name") t=$(i+2) }
      /"published_at"/ { for (i=1;i<=NF;i++) if ($i=="published_at") { p=$(i+2); if (t!="" && p>best) { best=p; res=t } } t="" }
      END { if (res!="") print res }
    ')
  fi
  [ -n "$tag" ] || fail "Could not determine latest release version (set AIS_VERSION=0.1.0-rc10 and retry)"
  printf '%s\n' "${tag#v}"
}

version=$(resolve_version)
base_url="https://github.com/$REPO/releases/download/v$version"
raw_url="https://raw.githubusercontent.com/$REPO/v$version"

tmp=$(mktemp -d "${TMPDIR:-/tmp}/ais-install.XXXXXX")
trap 'rm -rf "$tmp"' EXIT HUP INT TERM

say "Installing AIS v$version ($os/$arch)..."

if [ "$os" = "darwin" ]; then
  pkg="ais-macos-universal-$version"
  archive="$pkg.tar.gz"
  curl -fsSL "$base_url/PACKAGE_SHA256SUMS" -o "$tmp/PACKAGE_SHA256SUMS"
  curl -fsSL "$base_url/$archive" -o "$tmp/$archive"
  verify_checksum "$tmp/$archive" "$archive" "$tmp/PACKAGE_SHA256SUMS"

  tar -xzf "$tmp/$archive" -C "$tmp"
  sh "$tmp/$pkg/install.sh"

  if [ "${AIS_NO_DESKTOP:-0}" != "1" ]; then
    desktop_archive="ais-desktop-macos-$arch-$version.tar.gz"
    if curl -fsSL "$base_url/DESKTOP_SHA256SUMS" -o "$tmp/DESKTOP_SHA256SUMS" 2>/dev/null && \
       awk -v f="$desktop_archive" '$2 == f {found=1} END {exit !found}' "$tmp/DESKTOP_SHA256SUMS"; then
      curl -fsSL "$base_url/$desktop_archive" -o "$tmp/$desktop_archive"
      verify_checksum "$tmp/$desktop_archive" "$desktop_archive" "$tmp/DESKTOP_SHA256SUMS"
      tar -xzf "$tmp/$desktop_archive" -C "$tmp"
      desktop_pkg="ais-desktop-macos-$arch-$version"
      app_src="$tmp/$desktop_pkg/AIS.app"
      if [ -d "$app_src" ]; then
        if [ -n "${AIS_DESKTOP_DIR:-}" ]; then
          apps_dir=$AIS_DESKTOP_DIR
        elif [ -w "/Applications" ]; then
          apps_dir="/Applications"
        else
          apps_dir="$HOME/Applications"
        fi
        mkdir -p "$apps_dir"
        app_dest="$apps_dir/AIS.app"
        if [ -e "$app_dest" ] || [ -L "$app_dest" ]; then
          [ -d "$app_dest" ] && [ ! -L "$app_dest" ] || fail "Refusing to replace non-bundle at $app_dest"
          rm -rf "$app_dest"
        fi
        cp -R "$app_src" "$app_dest"
        say "Installed AIS Desktop to $app_dest (if Gatekeeper blocks first launch, right-click -> Open)."
      fi
    else
      say "No prebuilt AIS Desktop archive for macOS/$arch in v$version; CLI installed."
    fi
  fi
else
  bin_name="ais-linux-$arch"
  curl -fsSL "$base_url/SHA256SUMS" -o "$tmp/SHA256SUMS"
  curl -fsSL "$base_url/$bin_name" -o "$tmp/$bin_name"
  verify_checksum "$tmp/$bin_name" "$bin_name" "$tmp/SHA256SUMS"
  chmod +x "$tmp/$bin_name"
  curl -fsSL "$raw_url/scripts/install.sh" -o "$tmp/install.sh" 2>/dev/null || \
    curl -fsSL "https://raw.githubusercontent.com/$REPO/main/scripts/install.sh" -o "$tmp/install.sh"
  sh "$tmp/install.sh" "$tmp/$bin_name"
fi

say "Done. Open a new terminal and run: ais doctor"
