@echo off
setlocal
title Local AI Coding Manager - Update
echo ============================================
echo   Local AI Coding Manager - update
echo ============================================
echo.
rem Updates the installed app (or the copy next to this file) to the newest
rem release on GitHub. Your projects, chats, models and settings are kept.
set "UPD_HERE=%~dp0"
set "UPD_SELF=%~f0"
powershell -NoProfile -ExecutionPolicy Bypass -Command "$s = [IO.File]::ReadAllText($env:UPD_SELF); $i = $s.IndexOf('#PS' + 'START'); iex $s.Substring($i)"
echo.
pause
exit /b

#PSSTART
$ErrorActionPreference = 'Stop'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$name = 'LocalAICodingManager.exe'
$installed = Join-Path $env:LOCALAPPDATA "Programs\LocalAICodingManager\$name"
$here = Join-Path $env:UPD_HERE $name
if (Test-Path $installed) { $target = $installed } elseif (Test-Path $here) { $target = $here } else { $target = $installed }
Write-Host "Updating: $target"
try {
  $rel = Invoke-RestMethod -UseBasicParsing -Headers @{ 'User-Agent' = 'LocalAICodingManager-updater' } 'https://api.github.com/repos/kefirman9000/llmanager/releases/latest'
  Write-Host "Newest version: $($rel.tag_name)"
  $base = "https://github.com/kefirman9000/llmanager/releases/download/$($rel.tag_name)"
  $tmp = Join-Path $env:TEMP "aicm-update.exe"
  Write-Host 'Downloading...'
  Invoke-WebRequest -UseBasicParsing "$base/$name" -OutFile $tmp
  $c = (Invoke-WebRequest -UseBasicParsing "$base/$name.sha256").Content
  if ($c -is [byte[]]) { $c = [Text.Encoding]::ASCII.GetString($c) }
  $want = ($c.Trim() -split '\s+')[0].ToLower()
  $got = (Get-FileHash $tmp -Algorithm SHA256).Hash.ToLower()
  if ($want -and $got -ne $want) { throw 'The download was damaged (checksum mismatch). Please try again.' }
  Write-Host 'Download checked OK.'
  Write-Host 'Closing the app if it is running...'
  Get-Process -Name 'LocalAICodingManager' -ErrorAction SilentlyContinue | Stop-Process -Force
  Start-Sleep -Seconds 2
  New-Item -ItemType Directory -Force -Path (Split-Path $target) | Out-Null
  if (Test-Path $target) { Move-Item -Force $target "$target.old" }
  Move-Item -Force $tmp $target
  Write-Host "Updated to $($rel.tag_name). Starting it..." -ForegroundColor Green
  Start-Process -FilePath $target -WorkingDirectory (Split-Path $target)
} catch {
  Write-Host ''
  Write-Host "Update failed: $($_.Exception.Message)" -ForegroundColor Red
  if ((Test-Path "$target.old") -and -not (Test-Path $target)) { Move-Item "$target.old" $target }
}
