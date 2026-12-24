Add-Type -AssemblyName System.Windows.Forms

# Installed, faster-net.exe sits one folder up; in the source tree it is in dist\.
$root = Split-Path $PSScriptRoot -Parent
$distExe = @("$root\faster-net.exe", "$root\dist\faster-net.exe") | Where-Object { Test-Path $_ } | Select-Object -First 1
if (-not $distExe) {
    Write-Host "[!] faster-net.exe was not found in $root. Install or build FasterNet first." -ForegroundColor Red
    exit 1
}

Write-Host "====================================================================" -ForegroundColor Cyan
Write-Host "           FasterNet v3.0: download links you copy                  " -ForegroundColor Cyan
Write-Host "====================================================================" -ForegroundColor Cyan
Write-Host ""
Write-Host "[i] Monitoring Windows clipboard for download links..." -ForegroundColor Green
Write-Host "[i] No browser extension needed! Just 'Copy Link Address' in ANY browser." -ForegroundColor Gray
Write-Host "[i] Supported: .exe, .zip, .iso, .msi, .dmg, .7z, .rar, .bin, .tar.gz, .mp4, etc." -ForegroundColor Gray
Write-Host "[i] Press Ctrl+C in this window anytime to stop." -ForegroundColor Gray
Write-Host ""

$lastUrl = ""
$targetExtensions = @(
    '\.exe(\?|$)', '\.zip(\?|$)', '\.iso(\?|$)', '\.msi(\?|$)', '\.dmg(\?|$)',
    '\.7z(\?|$)', '\.rar(\?|$)', '\.tar\.gz(\?|$)', '\.bin(\?|$)', '\.mp4(\?|$)',
    '\.safetensors(\?|$)', '\.ckpt(\?|$)', '\.pt(\?|$)', '\.pth(\?|$)',
    '\.onnx(\?|$)', '\.gguf(\?|$)',
    'github\.com/.+/releases/download/',
    'huggingface\.co/.+/(resolve|raw)/',
    'civitai\.com/api/download/'
)

while ($true) {
    Start-Sleep -Milliseconds 500
    try {
        if ([System.Windows.Forms.Clipboard]::ContainsText()) {
            $text = [System.Windows.Forms.Clipboard]::GetText().Trim()
            if ($text -match '^https?://' -and $text -ne $lastUrl) {
                $isDownload = $false
                foreach ($pattern in $targetExtensions) {
                    if ($text -match $pattern) {
                        $isDownload = $true
                        break
                    }
                }

                if ($isDownload) {
                    $lastUrl = $text
                    Write-Host ""
                    Write-Host "⚡ [Captured Link]: $text" -ForegroundColor Yellow
                    Write-Host "Starting multi-WAN parallel download across Wi-Fi and Phone..." -ForegroundColor Cyan
                    
                    # Launch parallel download
                    & $distExe download "$text"
                    Write-Host "`nReady for next link..." -ForegroundColor Green
                }
            }
        }
    } catch {
        # Clipboard locked by another app, retry next tick
    }
}
