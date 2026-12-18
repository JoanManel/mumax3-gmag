param([string]$Destination = (Join-Path $env:LOCALAPPDATA 'Programs\MuMax3'))
$ErrorActionPreference = 'Stop'
$binaries = @(('mumax3-server-gmag.exe','mumax3-admin.exe') | Where-Object { Test-Path -LiteralPath (Join-Path $PSScriptRoot $_) -PathType Leaf })
if ($binaries.Count -ne 1) { throw 'Expected exactly one packaged executable' }
$target = Join-Path $Destination $binaries[0]
if (Test-Path -LiteralPath $target) {
  $item = Get-Item -LiteralPath $target
  if ($item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw "Refusing non-regular file: $target" }
  Remove-Item -LiteralPath $target
}
Write-Host "Removed executable only: $target"
