[CmdletBinding()]
param([switch]$E2EOnly)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
try {
    if (-not $E2EOnly) {
        go test ./...
        go vet ./...
        Get-ChildItem -LiteralPath schemas -Filter '*.json' | ForEach-Object {
            $schema = Get-Content -LiteralPath $_.FullName -Raw | ConvertFrom-Json
            if ($schema.'$schema' -ne 'https://json-schema.org/draft/2020-12/schema' -or -not $schema.'$id') {
                throw "$($_.Name) is not an identified Draft 2020-12 schema"
            }
        }
        Get-ChildItem -LiteralPath testdata/examples -Filter '*.json' | ForEach-Object {
            $null = Get-Content -LiteralPath $_.FullName -Raw | ConvertFrom-Json
        }
    }
    if ($env:SEPIA_E2E_BUNDLE) { & "$PSScriptRoot/e2e.ps1" } elseif ($E2EOnly) { throw 'SEPIA_E2E_BUNDLE is required for E2EOnly' }
} finally { Pop-Location }
