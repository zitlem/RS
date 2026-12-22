# RSD for Windows: downloads the program from this project's latest release and runs it.
#   irm https://github.com/zitlem/RSD/releases/latest/download/rsd.ps1 | iex
# Keep this file plain ASCII.

# Pasted as a link there are no parameters, so RSD_MINUTES sets the length instead.
param([int]$Minutes = $(if ($env:RSD_MINUTES) { $env:RSD_MINUTES } else { 60 }))

$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

# Run from a file, keep everything beside it. Pasted as a link there is no file.
$here = if ($PSCommandPath) { Split-Path -Parent $PSCommandPath } else { Join-Path $env:LOCALAPPDATA 'RSD' }
New-Item -ItemType Directory -Force -Path $here | Out-Null

$arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64' -or $env:PROCESSOR_ARCHITEW6432 -eq 'ARM64') { 'arm64' } else { 'amd64' }
$name = "rsd-windows-$arch.exe"
$base = 'https://github.com/zitlem/RSD/releases/latest/download'
$exe = Join-Path $here 'rsd.exe'

Write-Host 'Downloading RSD...'
Invoke-WebRequest -UseBasicParsing -Uri "$base/$name" -OutFile "$exe.part"
Invoke-WebRequest -UseBasicParsing -Uri "$base/checksums.txt" -OutFile (Join-Path $here 'checksums.txt')
$want = Get-Content (Join-Path $here 'checksums.txt') |
    ForEach-Object { $hash, $file = $_ -split '\s+', 2; if ($file -eq $name) { $hash } }
if (-not $want -or (Get-FileHash -Algorithm SHA256 "$exe.part").Hash -ne $want) {
    throw 'The download is damaged. Try again.'
}
Move-Item -Force "$exe.part" $exe
& $exe -minutes $Minutes -dir $here
