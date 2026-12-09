#!/bin/sh
# Local-only installer. Does not download anything or modify native executables.
set -eu
umask 077
script_dir=$(CDPATH= cd "$(dirname "$0")" && pwd -P)
if [ -x "$script_dir/ais" ]; then
 default_binary=$script_dir/ais
else
 default_binary=./dist/ais
fi
binary=${1:-$default_binary}
prefix=${AIS_INSTALL_DIR:-"$HOME/.local/share/ais"}
case "$prefix" in /*) ;; *) echo 'AIS_INSTALL_DIR must be absolute' >&2; exit 1;; esac
case "$prefix" in *'
'*) echo 'Newlines in installation path are not supported' >&2; exit 1;; esac
[ -x "$binary" ] || { echo 'Build dist/ais first, or pass a binary path.' >&2; exit 1; }
"$binary" --version | grep '^ais ' >/dev/null || { echo 'Not an AIS binary' >&2; exit 1; }
if [ -e "$prefix" ] || [ -L "$prefix" ]; then
 [ ! -L "$prefix" ] && [ -f "$prefix/.ais-install" ] && [ ! -L "$prefix/.ais-install" ] && [ "$(cat "$prefix/.ais-install")" = 'ais-local-install-v1' ] || { echo 'Refusing to overwrite an unrecognized installation directory' >&2; exit 1; }
else
 mkdir -p "$prefix"
 printf '%s\n' 'ais-local-install-v1' > "$prefix/.ais-install"
fi
[ ! -L "$prefix/bin" ] || { echo 'Refusing symlink bin directory' >&2; exit 1; }
mkdir -p "$prefix/bin"
for name in codex claude agy; do
 if [ -e "$prefix/bin/$name" ] || [ -L "$prefix/bin/$name" ]; then
  [ -L "$prefix/bin/$name" ] && [ "$(readlink "$prefix/bin/$name")" = ais ] || { echo "Refusing to replace foreign $name" >&2; exit 1; }
 fi
done
[ ! -L "$prefix/bin/ais" ] || { echo 'Refusing symlink ais binary' >&2; exit 1; }
[ ! -L "$prefix/env.sh" ] || { echo 'Refusing symlink env.sh' >&2; exit 1; }
tmp=$(mktemp "$prefix/bin/.ais-install.XXXXXX")
trap 'rm -f "$tmp"' EXIT HUP INT TERM
cp "$binary" "$tmp"
chmod 700 "$tmp"
mv -f "$tmp" "$prefix/bin/ais"
for name in codex claude agy; do
 [ -L "$prefix/bin/$name" ] || ln -s ais "$prefix/bin/$name"
done
# Single-quote escaping; never eval caller-controlled paths.
escaped=$(printf '%s' "$prefix/bin" | sed "s/'/'\\\\''/g")
printf "# AIS PATH integration; native CLIs remain installed.\nexport PATH='%s':\"\$PATH\"\n" "$escaped" > "$prefix/env.sh"
printf 'Installed AIS in %s\n' "$prefix/bin"
printf 'Source this file in your shell, and add the same source line to ~/.zshrc or ~/.bashrc:\n'
printf '  . "%s/env.sh"\n' "$prefix"
printf 'Existing aliases/functions named codex, claude or agy take precedence; check with type -a.\n'
