@echo off
powershell.exe -NoProfile -ExecutionPolicy RemoteSigned -File "%~dp0local.ps1" %*
exit /b %errorlevel
