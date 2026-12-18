param([string]$Destination = (Join-Path $env:LOCALAPPDATA 'Programs\MuMax3'))
$ErrorActionPreference = 'Stop'
$source = Join-Path $PSScriptRoot 'mumax3-server-gmag.exe'
$expected = (Get-Content (Join-Path $PSScriptRoot 'SHA256SUMS') | Where-Object { $_ -match '^[0-9a-fA-F]{64}  mumax3-server-gmag\.exe$' }) -split '  '
if ($expected.Count -ne 2 -or (Get-FileHash $source -Algorithm SHA256).Hash -ne $expected[0]) { throw 'Checksum mismatch' }
$target = Join-Path $Destination 'mumax3-server-gmag.exe'
if (Test-Path -LiteralPath $target) { throw "Already installed: $target. Remove the GMAG version explicitly before reinstalling." }
New-Item -ItemType Directory -Force -Path $Destination | Out-Null
[System.IO.File]::Copy($source, $target, $false)
Write-Host "Installed $target"
