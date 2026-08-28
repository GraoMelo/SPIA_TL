#!/bin/sh
set -eu

ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
cd "$ROOT"

fail() {
	echo "FAIL: $1"
	exit 1
}

echo "=== verify-portability ==="
echo "loopback route: (runtime; see go test LoopbackRoute)"
echo "encoderfile url: ${SEPIA_ENCODERFILE_URL:-http://127.0.0.1:8080/health}"

TMP="$(mktemp -d "${TMPDIR:-/tmp}/sepia-port.XXXXXX")"
trap 'rm -rf "$TMP"' EXIT HUP INT TERM

echo "--- build-windows ---"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o "$TMP/sepia-windows-amd64.exe" ./cmd/sepia-cli || fail build-windows
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o "$TMP/platform-windows.a" ./internal/platform || fail build-windows

echo "--- build-linux ---"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o "$TMP/sepia-linux-amd64" ./cmd/sepia-cli || fail build-linux
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o "$TMP/platform-linux.a" ./internal/platform || fail build-linux

echo "--- parity ---"
go test -count=1 -run TestIngestParityHash ./internal/platform || fail parity

echo "--- encoderfile-health ---"
URL="${SEPIA_ENCODERFILE_URL:-http://127.0.0.1:8080/health}"
health_ok=0
if command -v curl >/dev/null 2>&1; then
	if curl -sf --max-time 2 "$URL" >/dev/null 2>&1; then
		health_ok=1
	fi
elif command -v wget >/dev/null 2>&1; then
	if wget -q -T 2 -O /dev/null "$URL" >/dev/null 2>&1; then
		health_ok=1
	fi
fi
if [ "$health_ok" -eq 1 ]; then
	echo "encoderfile-health OK ($URL)"
elif [ "${SEPIA_ENCODERFILE_REQUIRED:-0}" = "1" ]; then
	fail encoderfile-health
else
	echo "SKIP encoderfile-health: no sidecar at $URL"
fi

echo "--- arm-c-clean ---"
if [ "${SEPIA_ARM_C_REQUIRED:-0}" = "1" ]; then
	go test -count=1 ./internal/index/native || fail arm-c-clean
else
	echo "SKIP arm-c-clean: native arm not implemented (T09)"
fi

echo "=== verify-portability PASS ==="
