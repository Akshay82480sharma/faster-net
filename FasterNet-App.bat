@echo off
setlocal
cd /d "%~dp0"
title FasterNet v3.0 - Unified Desktop Application

echo Starting FasterNet v3.0 Desktop Dashboard...
if exist "dist\faster-net-tray.exe" (
    start "" dist\faster-net-tray.exe app
) else (
    start "" faster-net-tray.exe app
)
