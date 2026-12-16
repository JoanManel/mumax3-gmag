param([string]$Destination = (Join-Path $env:LOCALAPPDATA 'Programs\MuMax3'))
$ErrorActionPreference = 'Stop'
$binaries = @(('mumax3-server-gmag.exe','mumax3-admin.exe') | Where-Object { Test-Path -LiteralPath (Join-Path $PSScriptRoot $_) -PathType Leaf })
if ($binaries.Count -ne 1) { throw 'Expected exactly one packaged executable' }
$binary = $binaries[0]
$source = Join-Path $PSScriptRoot $binary
$pattern = '^[0-9a-fA-F]{64}  ' + [regex]::Escape($binary) + '$'
$matchesInManifest = @(Get-Content (Join-Path $PSScriptRoot 'SHA256SUMS') | Where-Object { $_ -match $pattern })
if ($matchesInManifest.Count -ne 1) { throw 'Missing or duplicate checksum' }
$expected = ($matchesInManifest[0] -split '  ')[0]
if ((Get-FileHash $source -Algorithm SHA256).Hash -ne $expected) { throw 'Checksum mismatch' }
$target = Join-Path $Destination $binary
if (Test-Path -LiteralPath $target) { throw "Already installed: $target. Stop and drain the existing service before updating." }
New-Item -ItemType Directory -Force -Path $Destination | Out-Null
[System.IO.File]::Copy($source, $target, $false)
Write-Host "Installed $target"
