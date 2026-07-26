#!/bin/sh
set -eu
ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$ROOT"
TARGET=${1:-check}
case "$TARGET" in
  check) go build ./... ;;
  windows|linux)
    mkdir -p dist
    EXT=''; [ "$TARGET" = windows ] && EXT='.exe'
    GOOS=$TARGET GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o "dist/sepia-$TARGET-amd64$EXT" ./cmd/sepia-cli
    ;;
  fyne)
    mkdir -p dist
    go build -tags fyne -trimpath -o dist/sepia-gui ./cmd/sepia
    ;;
  *) echo 'usage: build.sh [check|windows|linux|fyne]' >&2; exit 2 ;;
esac
