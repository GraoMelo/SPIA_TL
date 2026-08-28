param(
    [Parameter(Mandatory = $false)]
    [string]$Task = "T00"
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location -LiteralPath $root

function Fail([string]$Name) {
    Write-Host "GATE FAIL: $Name"
    exit 1
}

Write-Host "=== gate $Task ==="

Write-Host "--- build ---"
go build ./...
if ($LASTEXITCODE -ne 0) { Fail "build" }

Write-Host "--- vet ---"
go vet ./...
if ($LASTEXITCODE -ne 0) { Fail "vet" }

Write-Host "--- test ---"
go test -count=1 ./cmd/... ./internal/...
if ($LASTEXITCODE -ne 0) { Fail "test" }

Write-Host "--- race ---"
# Windows race detector requires CGO + gcc. Skip when unavailable (documented T00).
$gcc = Get-Command gcc -ErrorAction SilentlyContinue
if ($IsWindows -and -not $gcc) {
    Write-Host "SKIP race: gcc not on PATH (Windows runner without CGO toolchain)"
} else {
    go test -count=1 -race ./internal/...
    if ($LASTEXITCODE -ne 0) { Fail "race" }
}

Write-Host "--- coverage ---"
& "$PSScriptRoot\coverage.ps1"
if ($LASTEXITCODE -ne 0) { Fail "coverage" }

Write-Host "--- crap ---"
& "$PSScriptRoot\crap.ps1" -MaxCRAP 60.0
if ($LASTEXITCODE -ne 0) { Fail "crap" }

Write-Host "--- diff-check ---"
git diff --check
if ($LASTEXITCODE -ne 0) { Fail "diff" }

New-Item -ItemType Directory -Force -Path reports\tasks | Out-Null
$commit = "unknown"
try { $commit = (git rev-parse HEAD).Trim() } catch { }
$report = @{
    task       = $Task
    status     = "done"
    commit     = $commit
    gates      = @{ build = $true; vet = $true; test = $true; coverage = $true; crap = $true }
    coverage   = @{}
    crap       = @{ max = 0; critical = 0; attention = 0 }
    artifacts  = @("reports/crap-report.md")
    notes      = "written by scripts/gate.ps1"
    deviations = @()
} | ConvertTo-Json -Depth 6
Set-Content -LiteralPath "reports\tasks\$Task.json" -Value $report -Encoding utf8

Write-Host "=== gate $Task PASS ==="
