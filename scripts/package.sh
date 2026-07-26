#!/bin/sh
set -eu
ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
TARGET=${1:-linux}
case "$TARGET" in linux|windows) ;; *) echo 'usage: package.sh [linux|windows]' >&2; exit 2;; esac
"$ROOT/scripts/test.sh"
"$ROOT/scripts/build.sh" "$TARGET"
EXT=''; [ "$TARGET" = windows ] && EXT='.exe'
STAGE="$ROOT/dist/package"
rm -rf "$STAGE"
mkdir -p "$STAGE"
cp "$ROOT/dist/sepia-$TARGET-amd64$EXT" "$ROOT/README.md" "$STAGE/"
cp -R "$ROOT/docs" "$ROOT/schemas" "$ROOT/rules" "$STAGE/"
(cd "$STAGE" && tar -czf "$ROOT/dist/sepia-$TARGET-amd64.tar.gz" .)
rm -rf "$STAGE"
