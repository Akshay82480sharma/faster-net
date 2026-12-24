@echo off
setlocal
cd /d "%~dp0"
title FasterNet v3.0 - Multi-Phone Tethering ^& WAN Aggregator

echo ====================================================================
echo        FasterNet v3.0: use all your connections together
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
echo [i] Syncing updated engine binaries to system...
if exist "C:\Program Files\FasterNet" (
    taskkill /F /IM faster-net-tray.exe /IM faster-net.exe >nul 2>&1
    copy /Y "%~dp0dist\faster-net.exe" "C:\Program Files\FasterNet\faster-net.exe" >nul 2>&1
    copy /Y "%~dp0dist\faster-net-tray.exe" "C:\Program Files\FasterNet\faster-net-tray.exe" >nul 2>&1
    copy /Y "%~dp0faster-net.exe" "C:\Program Files\FasterNet\faster-net.exe" >nul 2>&1
    copy /Y "%~dp0faster-net-tray.exe" "C:\Program Files\FasterNet\faster-net-tray.exe" >nul 2>&1
)
echo [i] Anchoring Mobile Hotspot to FasterNet...
start /b "" "%~dp0dist\faster-net.exe" hotspot bond >nul 2>&1
echo [i] Detecting phone USB tethers, Wi-Fi, and Ethernet adapters...
echo.

if exist "dist\faster-net.exe" (
    cd dist
)

faster-net.exe run -mode aggregate

if %errorLevel% neq 0 (
    echo.
    echo [!] FasterNet exited with code %errorLevel%.
    pause
)
