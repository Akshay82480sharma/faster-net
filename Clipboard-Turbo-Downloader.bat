@echo off
setlocal
cd /d "%~dp0"
title FasterNet v3.0 - Native Clipboard Turbo Downloader

powershell -NoProfile -ExecutionPolicy Bypass -File "scripts\watch-clipboard.ps1"

pause
