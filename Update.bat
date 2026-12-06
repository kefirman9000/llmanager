@echo off
rem Updates Local AI Coding Manager to the newest version from GitHub.
rem The app does the update itself (download, checksum check, swap, restart).
rem Your projects, chats, models and settings are kept.
cd /d "%~dp0"
if exist "LocalAICodingManager.exe" (
    start "" "LocalAICodingManager.exe" --update
) else if exist "%LOCALAPPDATA%\Programs\LocalAICodingManager\LocalAICodingManager.exe" (
    start "" "%LOCALAPPDATA%\Programs\LocalAICodingManager\LocalAICodingManager.exe" --update
) else (
    echo Couldn't find LocalAICodingManager.exe. Put this file next to it and try again.
    pause
)
