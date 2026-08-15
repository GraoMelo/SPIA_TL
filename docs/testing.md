# Testing

## Running tests

```sh
go test -count=1 ./...
```

PowerShell:
```powershell
go test -count=1 ./...
```

## Running coverage

```sh
./scripts/coverage.sh
```

PowerShell:
```powershell
.\scripts\coverage.ps1
```

The minimum coverage threshold defaults to 100% and can be overridden via the
`SEPIA_COVERAGE_MIN` environment variable. The scripts exit with code 1 if
total coverage is below the threshold. Coverage and CRAP gates measure product
code under `cmd/` and `internal/`; maintainer tooling under `scripts/tools/` is
outside that scope.

## Coverage report

After running a coverage script, open `coverage.html` in a browser for the
interactive HTML report. The coverage profile is written to `coverage_cov` and
removed automatically.

## Package-by-package coverage status

| Package | Coverage |
|---------|----------|
| `cmd/sepia` | 100.0% |
| `cmd/sepia-cli` | 100.0% |
| `internal/adapter` | 100.0% |
| `internal/app` | 100.0% |
| `internal/bundle` | 100.0% |
| `internal/config` | 100.0% |
| `internal/controller` | 100.0% |
| `internal/correlation` | 100.0% |
| `internal/domain` | no statements |
| `internal/encoder` | 100.0% |
| `internal/export` | 100.0% |
| `internal/filter` | 100.0% |
| `internal/fsutil` | 100.0% |
| `internal/insight` | 100.0% |
| `internal/inventory` | 100.0% |
| `internal/normalize` | 100.0% |
| `internal/operation` | 100.0% |
| `internal/parser` | 100.0% |
| `internal/receipt` | 100.0% |
| `internal/rules` | 100.0% |
| `internal/search` | 100.0% |
| `internal/serror` | 100.0% |
| `internal/testutil` | 100.0% |
| `internal/timeline` | 100.0% |
| `internal/trust` | 100.0% |
| `internal/version` | no statements |
| `internal/workspace` | 100.0% |
| `internal/yara` | 100.0% |
| **Total** | **100.0%** |

## Test patterns

### Table-driven tests
Most test files use table-driven tests with a slice of test cases, each
containing name, input, and expected output/error. Examples:

- `internal/bundle/intake_test.go`
- `internal/parser/parser_test.go`
- `internal/search/index_test.go`
- `internal/correlation/correlation_test.go`

### Helper functions
Common test setup is extracted into `t.Helper()` functions:

- `testRunner(t, mode, stderrLimit)` in `internal/adapter/runner_test.go`
- Temp directory creation via `t.TempDir()`
- Bundle workspace setup helpers in `internal/bundle/`

### Subprocess helpers
The adapter package uses a subprocess-based test approach where the test binary
re-executes itself with a specific `-test.run=TestRunnerHelperProcess` flag:

```go
func TestRunnerHelperProcess(t *testing.T) {
    // Only runs as a subprocess child
    mode := os.Args[len(os.Args)-1]
    switch mode {
    case "echo": // echo stdin to stdout, fill stderr
    case "sleep": // sleep for 10s to trigger timeout
    }
}
```

### Fault injection
Some tests inject controlled failures:

- `internal/fsutil/atomic_extra_test.go`: closure returns `os.ErrClosed` to
  verify temp file cleanup
- `internal/fsutil/atomic_extra_test.go`: passes an unencodable value to
  trigger marshal error
- `internal/receipt/receipt_extra_test.go`: broken fragment files to test
  recovery paths

### Parallel tests
Tests use `t.Parallel()` for concurrent execution where safe.

## Special notes per package

### `cmd/sepia` and `cmd/sepia-cli`
`cmd/sepia` has no test files — the Fyne GUI is build-tag-gated and tested
manually. `cmd/sepia-cli` achieves 79.5% coverage; uncovered branches are
invocations of external adapter binaries that only run in E2E tests.

### `internal/adapter` (78.4%)
Subprocess runner. Uncovered branches are the pipe creation, process start,
stdout scanner error, and executable verification I/O failures — all require
OS-level fault injection.

### `internal/app` (72.6%)
Orchestrator that wires all phases together. Coverage is moderate because many
error paths involve multi-phase pipeline failures that are expensive to
enumerate in unit tests. E2E tests cover the main success path.

### `internal/bundle` (73.2%)
Archive intake and validation. Uncovered branches are I/O errors from
os.Open, tar.NewReader, zstd.NewReader, json.Decode — wrapping OS errors that
are impractical to inject.

### `internal/parser` (60.5%)
Lowest coverage. The parser has many format-specific parsers (EVTX, Prefetch,
journald, registry, browser data, syslog, auth log). Several `ID()` methods
returning format constants are untested (0.0%). The journald binary parser is
the most complex and has many uncovered branches for malformed data.

### `internal/receipt` (78.9%)
Durable marker and receipt writer. Uncovered branches are I/O operations on
fragment files (create, sync, close, rename, read) and marker/receipt decoding
errors.

### `internal/testutil` (0.0%)
Contains `ioutil` helpers (writing test data, cancelled context wrappers) used
by other test packages. No tests for the helpers themselves — they are simple
enough that the risk is negligible.

### `internal/workspace` (81.4%)
Filesystem layout creation and locking. Uncovered branches are the OS-level
mkdir, open, write, and remove operations on lock/metadata files.

### `internal/trust` (84.2%)
TOFU trust store. Uncovered branches are OS-level file operations (mkdir,
write, read) and JSON decode errors on stored records.
