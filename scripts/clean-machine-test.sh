#!/bin/sh
set -eu

ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
cd "$ROOT"

fail() {
	echo "FAIL: $1"
	exit 1
}

echo "=== clean-machine-test ==="
TMP="$(mktemp -d "${TMPDIR:-/tmp}/sepia-clean.XXXXXX")"
trap 'rm -rf "$TMP"' EXIT HUP INT TERM

echo "--- build CGO_ENABLED=0 ---"
CGO_ENABLED=0 go build -o "$TMP/sepia-cli" ./cmd/sepia-cli || fail build-cli
CGO_ENABLED=0 go build -o "$TMP/native.a" ./internal/index/native || fail build-native

CLEAN="$TMP/machine"
mkdir -p "$CLEAN/case"
cp "$TMP/sepia-cli" "$CLEAN/sepia-cli"
printf 'stub case\n' > "$CLEAN/case/README.txt"

echo "--- run copied exe ---"
"$CLEAN/sepia-cli" help || fail run-copied-exe
echo "=== clean-machine-test PASS ==="
