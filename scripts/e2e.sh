#!/bin/sh
set -eu
ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
: "${SEPIA_E2E_BUNDLE:?SEPIA_E2E_BUNDLE is required}"
case "$SEPIA_E2E_BUNDLE" in *.tar.zst) ;; *) echo 'SEPIA_E2E_BUNDLE must end in .tar.zst' >&2; exit 2;; esac
[ -f "$SEPIA_E2E_BUNDLE" ] || { echo 'SEPIA_E2E_BUNDLE is not a regular file' >&2; exit 2; }
TMP="$ROOT/.tmp-e2e"
[ ! -e "$TMP" ] || { echo "$TMP already exists; inspect or remove it before E2E" >&2; exit 2; }
mkdir "$TMP"
trap 'rm -rf "$TMP"' EXIT HUP INT TERM
if [ -z "${SEPIA_E2E_TRUST_DIR:-}" ]; then SEPIA_E2E_TRUST_DIR="$TMP/trust"; export SEPIA_E2E_TRUST_DIR; fi
export SEPIA_E2E_BUNDLE
cd "$ROOT"
if [ -n "${SEPIA_E2E_SHA256:-}" ]; then
  go run ./cmd/sepia-cli validate --bundle "$SEPIA_E2E_BUNDLE" --sha256 "$SEPIA_E2E_SHA256" --trust-dir "$SEPIA_E2E_TRUST_DIR" --json
else
  go run ./cmd/sepia-cli validate --bundle "$SEPIA_E2E_BUNDLE" --trust-dir "$SEPIA_E2E_TRUST_DIR" --json
fi
