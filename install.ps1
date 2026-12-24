# Installs faster-net on Windows. In PowerShell:
#
#   irm https://raw.githubusercontent.com/Akshay82480sharma/faster-net/main/install.ps1 | iex
#
# Downloads the newest installer into your Downloads folder and runs it with its progress window
# showing; it asks for admin rights itself. Then starts the tray. Set $env:FASTER_NET_NO_START = '1'
# first to leave the tray off. It does what you would do by hand, in plain sight: antivirus such as
# Kaspersky stops scripts that drop a program in Temp, run it hidden and elevated, then delete it.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'   # the progress bar makes downloads very slow in Windows PowerShell

$url = 'https://github.com/Akshay82480sharma/faster-net/releases/latest/download/faster-net-setup.exe'
$setup = Join-Path $env:USERPROFILE 'Downloads\faster-net-setup.exe'
Write-Host "==> Downloading faster-net to $setup"
New-Item -ItemType Directory -Force (Split-Path $setup) | Out-Null
Invoke-WebRequest $url -OutFile $setup -UseBasicParsing
Write-Host '==> Installing (approve the admin prompt)'
$p = Start-Process $setup -ArgumentList '/SILENT', '/NORESTART' -Wait -PassThru
if ($p.ExitCode -ne 0) { throw "the installer failed (exit code $($p.ExitCode))" }

# The installer records where it put the app: an upgrade keeps the folder of the earlier install.
$key = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\{1185D250-1698-4FD8-BBDD-761C6C3C0C1F}_is1'
$dir = (Get-ItemProperty $key -ErrorAction SilentlyContinue).InstallLocation
if (-not $dir) { $dir = Join-Path $env:ProgramFiles 'FasterNet' }
Write-Host "==> Installed $(& (Join-Path $dir 'faster-net.exe') version)"
if ($env:FASTER_NET_NO_START -eq '1') {
    Write-Host '==> Start it from the Start menu: faster-net'
} else {
    Start-Process (Join-Path $dir 'faster-net-tray.exe')
    Write-Host '==> Started: the icon is in the tray (maybe behind the ^ arrow next to the clock)'
}
