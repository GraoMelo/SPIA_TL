#!/bin/sh
set -eu

MAX_CRAP="${1:-60.0}"

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

REPORT_DIR="reports"
COV_FILE="crap_coverage_$$.out"
CC_FILE="reports/crap_cc.txt"
CRAP_CSV="reports/crap-report.csv"
CRAP_MD="reports/crap-report.md"

mkdir -p "$REPORT_DIR"
trap 'rm -f "$COV_FILE"' EXIT

echo "=== Sepia CRAP Audit Report ==="
echo ""
echo "--- Installing gocyclo ---"
GO_INSTALL_DIR="$ROOT/.tmp-gocyclo"
mkdir -p "$GO_INSTALL_DIR"
if [ ! -x "$GO_INSTALL_DIR/gocyclo" ]; then
    GOBIN="$GO_INSTALL_DIR" go install github.com/fzipp/gocyclo/cmd/gocyclo@latest
fi
export PATH="$GO_INSTALL_DIR:$PATH"

echo ""
echo "--- Generating coverage profile ---"
go test -count=1 -coverprofile="$COV_FILE" -covermode=atomic ./cmd/... ./internal/...

echo ""
echo "--- Collecting cyclomatic complexity ---"
# gocyclo does not support ./... wildcard, enumerate dirs instead
dirs=""
for d in internal/ cmd/; do
    for sub in "$d"*/; do
        [ -d "$sub" ] || continue
        case "$sub" in
            internal/ui/) continue ;;
        esac
        dirs="$dirs $sub"
    done
done
# shellcheck disable=SC2086
gocyclo -top 999999 $dirs > "$CC_FILE"

echo ""
echo "--- Computing CRAP scores ---"
go run ./scripts/tools/crap/main.go \
    -coverage "$COV_FILE" \
    -cc "$CC_FILE" \
    -csv "$CRAP_CSV" \
    -md "$CRAP_MD" \
    -max "$MAX_CRAP" \
    -skip-test-files \
    -fail-on-critical

echo ""
echo "--- Summary ---"
[ -f "$CRAP_MD" ] && cat "$CRAP_MD"
