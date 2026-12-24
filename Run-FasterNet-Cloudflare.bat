@echo off
setlocal
cd /d "%~dp0"
title FasterNet v3.0 - with Cloudflare WARP

echo ====================================================================
echo   FasterNet v3.0: with Cloudflare WARP
echo ====================================================================
echo.

:: Check for administrative rights
net session >nul 2>&1
if %errorLevel% neq 0 (
    echo [i] Administrator privileges required for virtual adapter routing.
    echo [i] Requesting elevation...
    powershell -NoProfile -Command "Start-Process -FilePath '%~f0' -Verb RunAs"
    exit /b
)

echo [OK] Administrator privileges confirmed.
echo [i] Starting with Cloudflare WARP. The WARP app must be installed.
echo.

if exist "dist\faster-net.exe" (
    cd dist
)

faster-net.exe run -warp -mode aggregate

if %errorLevel% neq 0 (
    echo.
    echo [!] FasterNet exited with code %errorLevel%.
    pause
)
