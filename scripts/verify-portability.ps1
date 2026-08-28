$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location -LiteralPath $root

function Fail([string]$Name) {
    Write-Host "FAIL: $Name"
    exit 1
}

Write-Host "=== verify-portability ==="
$url = $env:SEPIA_ENCODERFILE_URL
if ([string]::IsNullOrEmpty($url)) { $url = "http://127.0.0.1:8080/health" }
Write-Host "encoderfile url: $url"

$tmp = Join-Path $env:TEMP "sepia-port-$PID"
New-Item -ItemType Directory -Force -Path $tmp | Out-Null
$oldOS, $oldArch, $oldCGO = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED
try {
    Write-Host "--- build-windows ---"
    $env:CGO_ENABLED = "0"
    $env:GOOS = "windows"
    $env:GOARCH = "amd64"
    go build -o (Join-Path $tmp "sepia-windows-amd64.exe") ./cmd/sepia-cli
    if ($LASTEXITCODE -ne 0) { Fail "build-windows" }
    go build -o (Join-Path $tmp "platform-windows.a") ./internal/platform
    if ($LASTEXITCODE -ne 0) { Fail "build-windows" }

    Write-Host "--- build-linux ---"
    $env:GOOS = "linux"
    go build -o (Join-Path $tmp "sepia-linux-amd64") ./cmd/sepia-cli
    if ($LASTEXITCODE -ne 0) { Fail "build-linux" }
    go build -o (Join-Path $tmp "platform-linux.a") ./internal/platform
    if ($LASTEXITCODE -ne 0) { Fail "build-linux" }
} finally {
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $oldOS, $oldArch, $oldCGO
    Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
}

Write-Host "--- parity ---"
go test -count=1 -run TestIngestParityHash ./internal/platform
if ($LASTEXITCODE -ne 0) { Fail "parity" }

Write-Host "--- encoderfile-health ---"
$healthOk = $false
try {
    $resp = Invoke-WebRequest -Uri $url -TimeoutSec 2 -UseBasicParsing
    if ($resp.StatusCode -ge 200 -and $resp.StatusCode -lt 300) { $healthOk = $true }
} catch { $healthOk = $false }
if ($healthOk) {
    Write-Host "encoderfile-health OK ($url)"
} elseif ($env:SEPIA_ENCODERFILE_REQUIRED -eq "1") {
    Fail "encoderfile-health"
} else {
    Write-Host "SKIP encoderfile-health: no sidecar at $url"
}

Write-Host "--- arm-c-clean ---"
if ($env:SEPIA_ARM_C_REQUIRED -eq "1") {
    go test -count=1 ./internal/index/native
    if ($LASTEXITCODE -ne 0) { Fail "arm-c-clean" }
} else {
    Write-Host "SKIP arm-c-clean: native arm not implemented (T09)"
}

Write-Host "=== verify-portability PASS ==="
