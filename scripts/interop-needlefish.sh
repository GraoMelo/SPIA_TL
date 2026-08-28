#!/bin/sh
set -eu
# Round-trip Catfish merkle vectors against Needlefish.
# Exit 77 means skip. This script must never print "interop: ok"
# unless a real Needlefish binary has compared roots.

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$ROOT"

NEEDLEFISH="${NEEDLEFISH_BIN:-}"
if [ -z "$NEEDLEFISH" ]; then
  if command -v needlefish >/dev/null 2>&1; then
    NEEDLEFISH=$(command -v needlefish)
  elif command -v needlefish.exe >/dev/null 2>&1; then
    NEEDLEFISH=$(command -v needlefish.exe)
  fi
fi

if [ -z "${NEEDLEFISH}" ] || [ ! -x "$NEEDLEFISH" ]; then
  echo "interop: unverified (needlefish binary not found)" >&2
  exit 77
fi

echo "interop: unverified (needlefish found at $NEEDLEFISH but verify interface is not wired)" >&2
exit 77
