$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location -LiteralPath $root

function Fail([string]$Name) {
    Write-Host "FAIL: $Name"
    exit 1
}

Write-Host "=== clean-machine-test ==="
$tmp = Join-Path $env:TEMP "sepia-clean-$PID"
New-Item -ItemType Directory -Force -Path $tmp | Out-Null
$oldCGO = $env:CGO_ENABLED
try {
    $env:CGO_ENABLED = "0"
    Write-Host "--- build CGO_ENABLED=0 ---"
    go build -o (Join-Path $tmp "sepia-cli.exe") ./cmd/sepia-cli
    if ($LASTEXITCODE -ne 0) { Fail "build-cli" }
    go build -o (Join-Path $tmp "native.a") ./internal/index/native
    if ($LASTEXITCODE -ne 0) { Fail "build-native" }

    $clean = Join-Path $tmp "machine"
    New-Item -ItemType Directory -Force -Path $clean | Out-Null
    Copy-Item -LiteralPath (Join-Path $tmp "sepia-cli.exe") -Destination (Join-Path $clean "sepia-cli.exe")
    $caseDir = Join-Path $clean "case"
    New-Item -ItemType Directory -Force -Path $caseDir | Out-Null
    Set-Content -LiteralPath (Join-Path $caseDir "README.txt") -Value "stub case"

    Write-Host "--- run copied exe ---"
    & (Join-Path $clean "sepia-cli.exe") help
    if ($LASTEXITCODE -ne 0) { Fail "run-copied-exe" }
    Write-Host "=== clean-machine-test PASS ==="
} finally {
    $env:CGO_ENABLED = $oldCGO
    Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
}
