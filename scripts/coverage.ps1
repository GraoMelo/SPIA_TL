# Per-package coverage floor + ratchet. Scope is ./cmd/... ./internal/... never ./...
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
try {
    if (-not (Test-Path -LiteralPath reports)) { New-Item -ItemType Directory -Path reports | Out-Null }
    $covFile = "cover-$PID.out"
    go test -count=1 -covermode=count "-coverprofile=$covFile" ./cmd/... ./internal/...
    if ($LASTEXITCODE -ne 0) { exit 1 }
    go tool cover -func=$covFile
    if ($LASTEXITCODE -ne 0) { exit 1 }
    go run ./scripts/tools/coverfloor -profile $covFile -floor reports/coverage-floor.json -update
    if ($LASTEXITCODE -ne 0) { exit 1 }
    Move-Item -Force $covFile "reports\$covFile"
    Write-Host "coverage profile: reports\$covFile"
} finally { Pop-Location }
