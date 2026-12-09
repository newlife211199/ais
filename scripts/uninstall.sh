#!/bin/sh
# Remove integration only. Retain credentials until the user performs offline cleanup.
set -eu
prefix=${AIS_INSTALL_DIR:-"$HOME/.local/share/ais"}
case "$prefix" in /*) ;; *) echo 'AIS_INSTALL_DIR must be absolute' >&2; exit 1;; esac
[ ! -L "$prefix" ] && [ -f "$prefix/.ais-install" ] && [ ! -L "$prefix/.ais-install" ] && [ "$(cat "$prefix/.ais-install")" = 'ais-local-install-v1' ] || { echo 'Unrecognized AIS installation; nothing removed.' >&2; exit 1; }
[ ! -L "$prefix/bin" ] || { echo 'Refusing symlink bin directory' >&2; exit 1; }
for name in codex claude agy; do
 if [ -e "$prefix/bin/$name" ] || [ -L "$prefix/bin/$name" ]; then
  [ -L "$prefix/bin/$name" ] && [ "$(readlink "$prefix/bin/$name")" = ais ] || { echo "Foreign $name found; nothing removed." >&2; exit 1; }
 fi
done
[ ! -L "$prefix/bin/ais" ] && [ ! -L "$prefix/env.sh" ] || { echo 'Foreign symlink found; nothing removed.' >&2; exit 1; }
for name in codex claude agy; do rm -f "$prefix/bin/$name"; done
rm -f "$prefix/bin/ais" "$prefix/env.sh" "$prefix/.ais-install"
rmdir "$prefix/bin" 2>/dev/null || true
rmdir "$prefix" 2>/dev/null || true
printf '%s\n' 'AIS integration removed. Native CLI files were never modified.'
printf '%s\n' 'Remove your AIS source line from shell startup, then start a new terminal (or hash -r / rehash).'
printf '%s\n' 'Profile credentials are retained. Close all sessions and follow README offline cleanup to remove them.'
