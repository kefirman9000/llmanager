@echo off
rem Builds LocalAICodingManager.exe (requires Go from https://go.dev/dl/)
cd /d "%~dp0"
set CGO_ENABLED=0
go build -trimpath -ldflags "-H windowsgui -s -w" -o LocalAICodingManager.exe .
if errorlevel 1 (echo Build failed & pause & exit /b 1)
echo Built LocalAICodingManager.exe
