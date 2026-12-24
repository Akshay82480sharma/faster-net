# Builds everything into dist\: the two exes, wintun.dll, the installer, and a portable zip.
#   scripts\build.ps1 -Version 0.1.0
# Needs Go and Inno Setup 6 (ISCC.exe on PATH, in a default install dir, or in $env:ISCC).
param(
    [string]$Version = '3.0.0',
    [string]$RepoUrl = '',
    [switch]$NoInstaller   # only the exes and the portable zip; doesn't need Inno Setup
)
$ErrorActionPreference = 'Stop'
Set-Location (Split-Path $PSScriptRoot -Parent)

function Invoke-Native {
    param([string]$What, [scriptblock]$Cmd)
    & $Cmd
    if ($LASTEXITCODE -ne 0) { throw "$What failed (exit $LASTEXITCODE)" }
}

if ($Version -notmatch '^\d+\.\d+\.\d+$') { throw "Version must look like 1.2.3, got '$Version'" }

# Only copies started from dist hold its files; an installed one may go on running.
Get-Process -Name 'faster-net', 'faster-net-tray' -ErrorAction SilentlyContinue |
    Where-Object { $_.Path -like "$(Get-Location)\dist\faster-net*" } | Stop-Process -Force -ErrorAction SilentlyContinue

if (-not (Test-Path dist)) {
    New-Item -ItemType Directory dist | Out-Null
}

Invoke-Native 'go vet'  { go vet ./cmd/... ./internal/... }
Invoke-Native 'go test' { go test ./internal/... }

# Version info, icon and manifest for each exe: antivirus ML models flag bare unsigned Go exes
# (Microsoft's Trojan:Win32/Wacatac.B!ml).
function New-Resources([string]$Exe, [string]$Description) {
    Invoke-Native "resources $Exe" { go run github.com/tc-hib/go-winres@v0.3.3 simply --arch amd64 --out cmd\faster-net\rsrc --icon packaging\icons\hicolor\256x256\apps\faster-net.png --manifest cli --product-name 'FasterNet v3.0' --file-description $Description --original-filename $Exe --product-version $Version --file-version $Version --copyright 'Akshay Sharma' }
}

# One source, two exes: a console CLI, and a windowless build that defaults to the tray.
New-Resources 'faster-net.exe' 'FasterNet v3.0'
Invoke-Native 'build cli'  { go build -trimpath -ldflags "-s -w -X main.version=v$Version" -o dist\faster-net.exe .\cmd\faster-net }
New-Resources 'faster-net-tray.exe' 'FasterNet v3.0 Tray'
Invoke-Native 'build tray' { go build -trimpath -ldflags "-s -w -H=windowsgui -X main.defaultCmd=tray -X main.version=v$Version" -o dist\faster-net-tray.exe .\cmd\faster-net }
Remove-Item cmd\faster-net\rsrc_windows_amd64.syso -ErrorAction SilentlyContinue

& "$PSScriptRoot\fetch-wintun.ps1" -OutDir dist

if (-not $NoInstaller) {
$iscc = $env:ISCC
if (-not $iscc) { $iscc = (Get-Command ISCC.exe -ErrorAction SilentlyContinue).Source }
if (-not $iscc) {
    $iscc = Get-ChildItem "$env:LOCALAPPDATA\Programs\Inno Setup 6\ISCC.exe", 'C:\Program Files (x86)\Inno Setup 6\ISCC.exe', 'C:\Program Files\Inno Setup 6\ISCC.exe' -ErrorAction SilentlyContinue | Select-Object -First 1 -ExpandProperty FullName
}
if (-not $iscc) { throw 'ISCC.exe not found. Install Inno Setup 6 or set $env:ISCC.' }

$isccArgs = @("/DVersion=$Version")
if ($RepoUrl) { $isccArgs += "/DRepoUrl=$RepoUrl" }
Invoke-Native 'inno setup' { & $iscc @isccArgs installer\faster-net.iss }
}

$portable = "dist\faster-net-$Version-portable.zip"
Compress-Archive -Force -Path dist\faster-net.exe, dist\faster-net-tray.exe, dist\wintun.dll, dist\wintun-LICENSE.txt, LICENSE, NOTICE, THIRD-PARTY-LICENSES.txt, THIRD-PARTY-NOTICES.md, README.md, Run-FasterNet.bat, Run-FasterNet-Cloudflare.bat, FasterNet-App.bat, Turbo-Download.bat, Clipboard-Turbo-Downloader.bat -DestinationPath $portable
$made = @($portable)
if (-not $NoInstaller) {
    $installer = "dist\FasterNet-Setup-v$Version.exe"
    Copy-Item $installer ".\FasterNet-Installer.exe" -Force
    $made += $installer, ".\FasterNet-Installer.exe"
}
Get-ChildItem $made | ForEach-Object { '{0}  {1:N1} MB' -f $_.Name, ($_.Length / 1MB) }
