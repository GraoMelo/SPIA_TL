[CmdletBinding()]
param([ValidateSet('windows','linux')] [string]$Target = 'windows')
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
& "$PSScriptRoot/test.ps1"
& "$PSScriptRoot/build.ps1" -Target $Target
if ($Target -eq 'windows') { & "$PSScriptRoot/build.ps1" -Target fyne }
$binary = if ($Target -eq 'windows') { 'sepia-windows-amd64.exe' } else { 'sepia-linux-amd64' }
$stage = Join-Path $root 'dist/package'
if (Test-Path -LiteralPath $stage) { Remove-Item -LiteralPath $stage -Recurse -Force }
New-Item -ItemType Directory -Path $stage | Out-Null
Copy-Item -LiteralPath (Join-Path $root "dist/$binary") -Destination $stage
if ($Target -eq 'windows') { Copy-Item -LiteralPath (Join-Path $root 'dist/sepia-gui.exe') -Destination $stage }
$sbom = Join-Path $stage 'SBOM.txt'
go version -m (Join-Path $root "dist/$binary") | Set-Content -LiteralPath $sbom -Encoding utf8
Copy-Item -LiteralPath (Join-Path $root 'README.md') -Destination $stage
foreach ($dir in @('docs','schemas','rules')) { Copy-Item -LiteralPath (Join-Path $root $dir) -Destination $stage -Recurse }
$archive = Join-Path $root "dist/sepia-$Target-amd64.zip"
if (Test-Path -LiteralPath $archive) { Remove-Item -LiteralPath $archive -Force }
Compress-Archive -Path "$stage/*" -DestinationPath $archive
Remove-Item -LiteralPath $stage -Recurse -Force
$checksum = (Get-FileHash -Algorithm SHA256 -LiteralPath $archive).Hash.ToLowerInvariant()
"$checksum  $(Split-Path -Leaf $archive)" | Set-Content -LiteralPath (Join-Path $root "dist/sepia-$Target-amd64.zip.sha256") -Encoding ascii
