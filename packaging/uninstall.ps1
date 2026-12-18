param([string]$Destination = (Join-Path $env:LOCALAPPDATA 'Programs\MuMax3'))
$ErrorActionPreference = 'Stop'
$target = Join-Path $Destination 'mumax3-server-gmag.exe'
if (Test-Path -LiteralPath $target) {
  $item = Get-Item -LiteralPath $target
  if ($item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw "Refusing non-regular file: $target" }
  Remove-Item -LiteralPath $target
}
Write-Host "Removed GMAG executable only: $target"
