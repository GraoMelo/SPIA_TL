#!/bin/sh
# Coverage is NOT a gating requirement and must never block evidence processing.
# These scripts exist solely for maintainers to identify regressions in test breadth.

set -e
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

cov_file="coverage_cov"
html_file="coverage.html"
min="${SEPIA_COVERAGE_MIN:-100}"

go test -count=1 -coverprofile="$cov_file" -covermode=atomic ./cmd/... ./internal/...

echo ""
echo "--- Per-function coverage ---"
go tool cover -func="$cov_file"

echo ""
echo "--- Package totals ---"
total_line=$(go tool cover -func="$cov_file" | grep "total:")
echo "$total_line"

echo ""
echo "--- Generating HTML report ---"
go tool cover -html="$cov_file" -o "$html_file"
echo "HTML report written to $html_file"

pct=$(echo "$total_line" | sed -n 's/.*([[:space:]]*\([0-9.]*\)%).*/\1/p')
echo ""
echo "Total coverage: ${pct}%  (minimum: ${min}%)"
if [ "$(echo "$pct < $min" | bc)" = "1" ]; then
    echo "ERROR: Total coverage below minimum (${pct}% < ${min}%)"
    exit 1
fi

rm -f "$cov_file"
