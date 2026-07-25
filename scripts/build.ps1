[CmdletBinding()]
param([ValidateSet('check','windows','linux','fyne')] [string]$Target = 'check')
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
try {
    if ($Target -eq 'check') { go build ./...; exit 0 }
    if ($Target -eq 'fyne') {
        New-Item -ItemType Directory -Path dist -Force | Out-Null
        $output = if ($IsWindows) { 'dist/sepia-gui.exe' } else { 'dist/sepia-gui' }
        $oldCGO, $oldCC, $oldPath = $env:CGO_ENABLED, $env:CC, $env:PATH
        try {
            if ($IsWindows -and (Test-Path 'C:\msys64\mingw64\bin\gcc.exe')) {
                $env:CGO_ENABLED = '1'; $env:CC = 'gcc'; $env:PATH = "C:\msys64\mingw64\bin;$env:PATH"
            }
            if ($IsWindows) {
                go build -tags fyne -ldflags '-s -w -H=windowsgui' -o $output ./cmd/sepia
            } else {
                go build -tags fyne -ldflags '-s -w' -o $output ./cmd/sepia
            }
        } finally { $env:CGO_ENABLED, $env:CC, $env:PATH = $oldCGO, $oldCC, $oldPath }
        exit 0
    }
    New-Item -ItemType Directory -Path dist -Force | Out-Null
    $oldOS, $oldArch, $oldCGO = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED
    try {
        $env:GOOS = $Target; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
        $output = if ($Target -eq 'windows') { 'dist/sepia-windows-amd64.exe' } else { 'dist/sepia-linux-amd64' }
        go build -trimpath -o $output ./cmd/sepia-cli
    } finally { $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $oldOS, $oldArch, $oldCGO }
} finally { Pop-Location }
