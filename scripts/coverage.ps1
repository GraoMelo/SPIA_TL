# Coverage is NOT a gating requirement and must never block evidence processing.
# These scripts exist solely for maintainers to identify regressions in test breadth.

param(
    [double]$MinCoverage = [double]::NaN
)

if ([double]::IsNaN($MinCoverage)) {
    $covEnv = [Environment]::GetEnvironmentVariable("SEPIA_COVERAGE_MIN")
    if ($covEnv) { $MinCoverage = [double]::Parse($covEnv) }
    else { $MinCoverage = 100.0 }
}

Write-Host "=== Sepia Test Coverage Report ==="
$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
try {
    $covFile = "coverage_cov"
    $htmlFile = "coverage.html"

    go test -count=1 "-coverprofile=$covFile" -covermode=atomic ./cmd/... ./internal/...
    if ($LASTEXITCODE -ne 0) { exit 1 }

    Write-Host ""
    Write-Host "--- Per-function coverage ---"
    go tool cover -func=$covFile

    Write-Host ""
    Write-Host "--- Package totals ---"
    $totalLine = go tool cover -func=$covFile | Select-String 'total:'
    Write-Host $totalLine

    Write-Host ""
    Write-Host "--- Generating HTML report ---"
    go tool cover -html=$covFile -o $htmlFile
    Write-Host "HTML report written to $htmlFile"

    $match = [regex]::Match($totalLine, '(\d+\.\d+)%')
    if ($match.Success) {
        $pct = [double]::Parse($match.Groups[1].Value, [System.Globalization.CultureInfo]::InvariantCulture)
        Write-Host ""
        Write-Host "Total coverage: ${pct}%  (minimum: ${MinCoverage}%)"
        if ($pct -lt $MinCoverage) {
            Write-Host "ERROR: Total coverage below minimum (${pct}% < ${MinCoverage}%)"
            exit 1
        }
    }

    Remove-Item -LiteralPath $covFile -Force -ErrorAction SilentlyContinue
} finally { Pop-Location }
