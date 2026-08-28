#!/bin/sh
set -eu

TASK="${1:-T00}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

mkdir -p reports/tasks

fail() {
    echo "GATE FAIL: $1" >&2
    exit 1
}

echo "=== gate $TASK ==="

echo "--- build ---"
go build ./... || fail build

echo "--- vet ---"
go vet ./... || fail vet

echo "--- test ---"
go test -count=1 ./cmd/... ./internal/... || fail test

echo "--- race ---"
go test -count=1 -race ./internal/... || fail race

echo "--- coverage ---"
sh ./scripts/coverage.sh || fail coverage

echo "--- crap ---"
sh ./scripts/crap.sh 60.0 || fail crap

echo "--- diff-check ---"
git diff --check || fail diff

COMMIT="$(git rev-parse HEAD 2>/dev/null || echo unknown)"
cat > "reports/tasks/${TASK}.json" <<EOF
{
  "task": "${TASK}",
  "status": "done",
  "commit": "${COMMIT}",
  "gates": {"build": true, "vet": true, "test": true, "coverage": true, "crap": true},
  "coverage": {},
  "crap": {"max": 0, "critical": 0, "attention": 0},
  "artifacts": ["reports/crap-report.md"],
  "notes": "written by scripts/gate.sh",
  "deviations": []
}
EOF

echo "=== gate $TASK PASS ==="
