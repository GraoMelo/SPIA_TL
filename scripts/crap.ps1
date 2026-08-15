[CmdletBinding()]
param(
    [double]$MaxCRAP = 60.0
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
try {
    $reportDir = "reports"
    $covFile = "crap_coverage_$PID.out"
    $ccFile = "reports\crap_cc.txt"
    $crapCSV = "reports\crap-report.csv"
    $crapMD = "reports\crap-report.md"

    if (-not (Test-Path -LiteralPath $reportDir)) { New-Item -ItemType Directory -Path $reportDir | Out-Null }

    Write-Host "=== Sepia CRAP Audit Report ==="
    Write-Host ""
    Write-Host "--- Installing gocyclo ---"
    $gocycloDir = Join-Path $env:LOCALAPPDATA 'gocyclo-bin'
    if (-not (Test-Path -LiteralPath $gocycloDir)) { New-Item -ItemType Directory -Path $gocycloDir | Out-Null }
    $gocycloExe = Join-Path $gocycloDir 'gocyclo.exe'
    if (-not (Test-Path -LiteralPath $gocycloExe)) {
        go install github.com/fzipp/gocyclo/cmd/gocyclo@latest
        $installed = Join-Path $(go env GOPATH) 'bin\gocyclo.exe'
        if (Test-Path -LiteralPath $installed) { Copy-Item -LiteralPath $installed -Destination $gocycloExe -Force }
    }
    $env:PATH = "$gocycloDir;$env:PATH"

    Write-Host ""
    Write-Host "--- Generating coverage profile ---"
    go test -count=1 "-coverprofile=$covFile" -covermode=atomic ./cmd/... ./internal/...
    if ($LASTEXITCODE -ne 0) { exit 1 }

    Write-Host ""
    Write-Host "--- Collecting cyclomatic complexity ---"
    $dirs = @()
    Get-ChildItem -LiteralPath internal -Directory | Where-Object { $_.Name -ne 'ui' } | ForEach-Object { $dirs += $_.FullName }
    if (Test-Path -LiteralPath cmd) { Get-ChildItem -LiteralPath cmd -Directory | ForEach-Object { $dirs += $_.FullName } }
    & $gocycloExe -top 999999 @dirs | Out-File -FilePath $ccFile -Encoding utf8
    if ($LASTEXITCODE -ne 0) { exit 1 }

    Write-Host ""
    Write-Host "--- Computing CRAP scores ---"
    go run ./scripts/tools/crap/main.go -coverage $covFile -cc $ccFile -csv $crapCSV -md $crapMD -max $MaxCRAP -skip-test-files -fail-on-critical
    if ($LASTEXITCODE -ne 0) { exit 1 }

    Write-Host ""
    Write-Host "--- Checking CRAP gate (max=$MaxCRAP) ---"
    $critical = Import-Csv -LiteralPath $crapCSV | Where-Object { [double]$_.CRAP -gt $MaxCRAP }
    if ($critical) {
        Write-Host "ERROR: $($critical.Count) function(s) exceed CRAP threshold of $MaxCRAP"
        $critical | Format-Table Package, Function, CC, Coverage, CRAP, Severity -AutoSize
        exit 1
    }
    Write-Host "OK: All functions below CRAP threshold of $MaxCRAP"

} finally {
    Remove-Item -LiteralPath $covFile -Force -ErrorAction SilentlyContinue
    Pop-Location
}
