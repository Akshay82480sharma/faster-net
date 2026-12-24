@echo off
setlocal
cd /d "%~dp0"
title FasterNet Turbo - Parallel Multi-WAN Downloader

echo ====================================================================
echo        FasterNet v3.0: Dynamic Multi-WAN Turbo Downloader
echo ====================================================================
echo.

set /p DL_URL="Enter or paste download URL: "
if "%DL_URL%"=="" (
    echo [!] No URL entered.
    pause
    exit /b
)

set /p DL_DIR="Save folder (press Enter for default Downloads): "

echo.
if exist "dist\faster-net.exe" (
    if "%DL_DIR%"=="" (
        dist\faster-net.exe download "%DL_URL%"
    ) else (
        dist\faster-net.exe download "%DL_URL%" "%DL_DIR%"
    )
) else (
    if "%DL_DIR%"=="" (
        faster-net.exe download "%DL_URL%"
    ) else (
        faster-net.exe download "%DL_URL%" "%DL_DIR%"
    )
)

echo.
pause
