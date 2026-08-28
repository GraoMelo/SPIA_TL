$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location -LiteralPath (Join-Path $root "deploy\qdrant")
docker compose up -d
docker compose ps
Write-Host "qdrant loopback: http://127.0.0.1:6333"
