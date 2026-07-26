[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
if (-not $env:SEPIA_E2E_BUNDLE) { throw 'SEPIA_E2E_BUNDLE is required' }
$bundle = (Resolve-Path -LiteralPath $env:SEPIA_E2E_BUNDLE).Path
if (-not $bundle.ToLowerInvariant().EndsWith('.tar.zst')) { throw 'SEPIA_E2E_BUNDLE must end in .tar.zst' }
$tmp = Join-Path $root '.tmp-e2e'
if (Test-Path -LiteralPath $tmp) { throw "$tmp already exists; inspect or remove it before E2E" }
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
    if (-not $env:SEPIA_E2E_TRUST_DIR) {
        $env:SEPIA_E2E_TRUST_DIR = Join-Path $tmp 'trust'
    }
    $env:SEPIA_E2E_BUNDLE = $bundle
    $arguments = @('run', './cmd/sepia-cli', 'validate', '--bundle', $bundle, '--trust-dir', $env:SEPIA_E2E_TRUST_DIR, '--json')
    if ($env:SEPIA_E2E_SHA256) { $arguments += @('--sha256', $env:SEPIA_E2E_SHA256) }
    Push-Location $root
    try { & go @arguments } finally { Pop-Location }
} finally {
    Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
}
