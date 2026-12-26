# Windows side of the Mac <-> Windows sync rig (e2e/cross, see e2e/README.md).
# Copied over SSH by e2e/lib/windows.mjs and run as
#   powershell -NoProfile -ExecutionPolicy Bypass -File radex-cross\cross.ps1 -Action <action> [...]
#
# Everything lives in ONE dev profile, never touching a real installation:
#   %LOCALAPPDATA%\RadexPaieRH-dev\
#     app\RadexPaieRH-dev.exe, app\postgres\postgres-windows-x86_64.txz
#     data\      RADEXPAIERH_DATA_DIR (database cluster included)
#     webview\   WEBVIEW2_USER_DATA_FOLDER
#     inbox\     images picked through the real file dialog
#     winctl\    winctl.exe + its token file
#     launch.cmd / winctl.cmd (started through a scheduled task in the desktop session)
# Processes are stopped by exact path under that folder only (a real
# RadexPaieRH.exe or postgres.exe elsewhere is never matched).
param(
  [Parameter(Mandatory = $true)][ValidateSet('probe', 'clock', 'wipe', 'install', 'launch', 'stop', 'status', 'winctl-start', 'winctl-stop')]
  [string]$Action,
  [string]$RelayUrl = '',
  [int]$CdpPort = 9222,
  [int]$PgPort = 55491
)
$ErrorActionPreference = 'Stop'
$root = Join-Path $env:LOCALAPPDATA 'RadexPaieRH-dev'
$exe = Join-Path $root 'app\RadexPaieRH-dev.exe'
$stage = Join-Path $HOME 'radex-cross'          # scp drop folder
$taskApp = 'RadexPaieRH-dev-cross'
$taskCtl = 'RadexPaieRH-dev-winctl'
# WebView2's default profile for this exe name (used only if the env override were ignored).
$defaultWebview = Join-Path $env:APPDATA 'RadexPaieRH-dev.exe'

function Under($path) { $path -and $path.StartsWith($root + '\', [StringComparison]::OrdinalIgnoreCase) }

function Stop-Dev([switch]$KeepWinctl) {
  # App first, then its PostgreSQL (pg_ctl / postgres.exe extracted under data\).
  $procs = Get-CimInstance Win32_Process | Where-Object { Under $_.ExecutablePath }
  if ($KeepWinctl) { $procs = $procs | Where-Object { $_.Name -ne 'winctl.exe' } }
  foreach ($name in @('RadexPaieRH-dev.exe', 'pg_ctl.exe', 'postgres.exe', 'winctl.exe')) {
    foreach ($p in ($procs | Where-Object { $_.Name -eq $name })) {
      Stop-Process -Id $p.ProcessId -Force -ErrorAction SilentlyContinue
    }
    Start-Sleep -Milliseconds 500
  }
  $deadline = (Get-Date).AddSeconds(20)
  while ((Get-Date) -lt $deadline) {
    $left = Get-CimInstance Win32_Process | Where-Object { (Under $_.ExecutablePath) -and -not ($KeepWinctl -and $_.Name -eq 'winctl.exe') }
    if (-not $left) { return }
    Start-Sleep -Milliseconds 500
  }
  throw "processus du profil dev encore actifs"
}

function Task($name, $cmd) {
  # /IT: runs in the signed-in user's desktop session (a process started from
  # SSH would be invisible to the screen and to winctl).
  schtasks /Create /F /TN $name /SC ONCE /ST 23:59 /IT /RL LIMITED /TR "`"$cmd`"" | Out-Null
  schtasks /Run /TN $name | Out-Null
}

function Interactive {
  $u = (Get-CimInstance Win32_ComputerSystem).UserName
  if (-not $u) { return '' }
  return $u
}

switch ($Action) {
  'probe' {
    # Can this PC reach the relay on the Mac? Any HTTP answer (404 included) counts.
    $ok = $false; $detail = ''
    try { $r = Invoke-WebRequest -UseBasicParsing -TimeoutSec 6 -Uri "$RelayUrl/"; $ok = $true; $detail = [string]$r.StatusCode }
    catch { if ($_.Exception.Response) { $ok = $true; $detail = [string][int]$_.Exception.Response.StatusCode } else { $detail = $_.Exception.Message } }
    "PROBE relay=$ok detail=$detail"
    "PROBE desktopUser=$(Interactive)"
    $wv = Get-ItemProperty 'HKLM:\SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}', 'HKCU:\Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}' -ErrorAction SilentlyContinue | Select-Object -First 1
    "PROBE webview2=$(if ($wv) { $wv.pv } else { 'absent' })"
    "PROBE realInstall=$(Test-Path (Join-Path $env:LOCALAPPDATA 'Programs\RadexPaieRH\RadexPaieRH.exe'))"
  }
  'clock' { "CLOCK " + [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds() }
  'wipe' {
    Stop-Dev
    foreach ($t in @($taskApp, $taskCtl)) { schtasks /Delete /F /TN $t 2>$null | Out-Null }
    foreach ($dir in @($root, $defaultWebview)) { if (Test-Path $dir) { Remove-Item -Recurse -Force $dir } }
    "WIPED $root"
  }
  'install' {
    # Files dropped by scp in ~\radex-cross: exe, archive, winctl.exe, images.
    New-Item -ItemType Directory -Force (Join-Path $root 'app\postgres'), (Join-Path $root 'data'), (Join-Path $root 'webview'), (Join-Path $root 'inbox'), (Join-Path $root 'winctl') | Out-Null
    Copy-Item (Join-Path $stage 'RadexPaieRH-dev.exe') $exe -Force
    Copy-Item (Join-Path $stage 'postgres-windows-x86_64.txz') (Join-Path $root 'app\postgres\') -Force
    if (Test-Path (Join-Path $stage 'winctl.exe')) { Copy-Item (Join-Path $stage 'winctl.exe') (Join-Path $root 'winctl\') -Force }
    Get-ChildItem $stage -Include *.png, *.jpg -Recurse -ErrorAction SilentlyContinue | Copy-Item -Destination (Join-Path $root 'inbox\') -Force
    $tok = Join-Path $stage 'winctl-token'
    if (Test-Path $tok) { Move-Item $tok (Join-Path $root 'winctl\token') -Force }
    # The relay URL comes with the join token; nothing else points at a relay.
    $launch = @"
@echo off
set RADEXPAIERH_DATA_DIR=%~dp0data
set PAIEMAROC_E2E_SHOW_WINDOW=1
rem Real Windows file dialogs for App.PickFiles (driven by winctl), not the e2e answers.
set PAIEMAROC_E2E_NATIVE_DIALOGS=1
set PAIEMAROC_E2E_PG_PORT=$PgPort
set RADEXPAIERH_TELEMETRY_URL=http://127.0.0.1:9/
set WEBVIEW2_USER_DATA_FOLDER=%~dp0webview
set WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=--remote-debugging-port=$CdpPort
start "" "%~dp0app\RadexPaieRH-dev.exe"
"@
    Set-Content -Encoding ASCII (Join-Path $root 'launch.cmd') $launch
    $ctl = @"
@echo off
set /p WINCTL_TOKEN=<"%~dp0winctl\token"
start "" "%~dp0winctl\winctl.exe" -addr 127.0.0.1:47801
"@
    Set-Content -Encoding ASCII (Join-Path $root 'winctl.cmd') $ctl
    Remove-Item -Recurse -Force $stage -ErrorAction SilentlyContinue
    "INSTALLED $root"
  }
  'launch' {
    if (-not (Interactive)) { throw "aucune session de bureau ouverte : connectez-vous sur le PC (l'application a besoin du bureau)" }
    Task $taskApp (Join-Path $root 'launch.cmd')
    "LAUNCHED"
  }
  'stop' { Stop-Dev -KeepWinctl; "STOPPED" }
  'status' {
    $p = Get-CimInstance Win32_Process | Where-Object { Under $_.ExecutablePath } | ForEach-Object { $_.Name }
    "STATUS running=" + (($p | Sort-Object -Unique) -join ',')
  }
  'winctl-start' {
    if (-not (Interactive)) { throw "aucune session de bureau ouverte : winctl doit tourner dans le bureau" }
    if (-not (Test-Path (Join-Path $root 'winctl\winctl.exe'))) { throw "winctl.exe absent (install d'abord)" }
    Task $taskCtl (Join-Path $root 'winctl.cmd')
    "WINCTL started"
  }
  'winctl-stop' {
    Get-CimInstance Win32_Process | Where-Object { (Under $_.ExecutablePath) -and $_.Name -eq 'winctl.exe' } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force }
    "WINCTL stopped"
  }
}
