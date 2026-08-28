#!/bin/sh
# Per-package coverage floor + ratchet. Scope is ./cmd/... ./internal/... never ./...
set -eu

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

mkdir -p reports
covFile="cover-$$.out"

go test -count=1 -covermode=count "-coverprofile=$covFile" ./cmd/... ./internal/...
go tool cover -func="$covFile" | tail -n 1

go run ./scripts/tools/coverfloor -profile "$covFile" -floor reports/coverage-floor.json -update

mv -f "$covFile" "reports/$covFile"
echo "coverage profile: reports/$covFile"
