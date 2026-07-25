#!/bin/sh
set -eu
ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$ROOT"
if [ "${1:-}" != "--e2e-only" ]; then
  go test ./...
  go vet ./...
  CHECK="$ROOT/.tmp-jsoncheck"
  [ ! -e "$CHECK" ] || { echo "$CHECK already exists" >&2; exit 2; }
  mkdir "$CHECK"
  trap 'rm -rf "$CHECK"' EXIT HUP INT TERM
  cat > "$CHECK/main.go" <<'EOF'
package main
import (
  "encoding/json"
  "fmt"
  "os"
)
func main() {
  for _, name := range os.Args[1:] {
    data, err := os.ReadFile(name)
    if err != nil { panic(err) }
    var value any
    if err := json.Unmarshal(data, &value); err != nil { panic(fmt.Errorf("%s: %w", name, err)) }
  }
}
EOF
  go run "$CHECK/main.go" schemas/*.json testdata/examples/*.json rules/*.json
  rm -rf "$CHECK"
  trap - EXIT HUP INT TERM
fi
if [ -n "${SEPIA_E2E_BUNDLE:-}" ]; then "$ROOT/scripts/e2e.sh"; elif [ "${1:-}" = "--e2e-only" ]; then echo 'SEPIA_E2E_BUNDLE is required' >&2; exit 2; fi
