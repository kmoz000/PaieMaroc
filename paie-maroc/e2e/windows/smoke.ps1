# Radex Paie & RH — Windows install / self-healing test matrix (standard user, no admin).
# Run by run.sh over SSH, or locally / in CI:
#   powershell -File smoke.ps1 -Phase matrix [-Exe C:\path\RadexPaieRH.exe] [-Scenario name,name]
# Prints one "RESULT <scenario> PASS|FAIL|SKIP <detail>" line per scenario.
#
# Phases: install (published installer), matrix (fault injection, sandboxed),
# profile (real profile: installed app), gui (watchdog, instances), update.
#
# Sandboxing: most scenarios point LOCALAPPDATA / APPDATA / ProgramData at a
# folder under %TEMP%\radex-matrix, so the account's real database and the
# machine's ProgramData are never touched. Each scenario: inject a fault,
# start, assert (database ready via the hidden --selfcheck, data intact via a
# marker row written by the first scenario), clean up its processes.
param(
  [string]$Phase = 'matrix',
  [string]$Exe = '',
  [string[]]$Scenario = @(),
  [int]$StartTimeout = 300,
  [switch]$KeepSandbox,
  # -Reuse: keep the fresh-first-run baseline in %TEMP%\radex-e2e-cache\<exe hash>
  # and reuse it on later runs of the same build (skips the ~2 min first run).
  [switch]$Reuse
)
$ErrorActionPreference = 'Continue'
$Scenario = @($Scenario | ForEach-Object { $_ -split ',' } | Where-Object { $_ })
$base = 'https://paie-dl.radex.ma/latest/'
$inst = Join-Path $env:LOCALAPPDATA 'Programs\RadexPaieRH'
$installedExe = Join-Path $inst 'RadexPaieRH.exe'
$realLocal = $env:LOCALAPPDATA; $realRoaming = $env:APPDATA; $realProgramData = $env:ProgramData
$work = Join-Path $env:TEMP 'radex-matrix'
New-Item -ItemType Directory -Force $work | Out-Null
$archiveName = 'postgres-windows-x86_64.txz'

function Result($name, $ok, $detail) {
  $verdict = if ($ok -eq $null) { 'SKIP' } elseif ($ok) { 'PASS' } else { 'FAIL' }
  "RESULT $name $verdict $detail"
}
function Wanted($name) { $Scenario.Count -eq 0 -or $Scenario -contains $name }

# ---- application under test: a staged copy with its PostgreSQL archive ----
function Stage-App {
  $src = (Resolve-Path $(if ($Exe) { $Exe } else { $installedExe })).Path
  # -Reuse keeps the staged copy outside the per-run work folder (no re-copy, no re-scan).
  $dir = if ($Reuse) { Join-Path $env:TEMP 'radex-e2e-cache\app' } else { Join-Path $work 'app' }
  New-Item -ItemType Directory -Force (Join-Path $dir 'postgres') | Out-Null
  $dst = Join-Path $dir 'RadexPaieRH.exe'
  if (-not ((Test-Path $dst) -and (Get-FileHash $dst).Hash -eq (Get-FileHash $src).Hash)) { Copy-Item $src $dst -Force }
  $archive = Get-ChildItem -Path (Split-Path $src), $inst -Recurse -Filter $archiveName -ErrorAction SilentlyContinue | Select-Object -First 1
  if (-not $archive) { throw "archive $archiveName introuvable (installez l'application ou placez-la à côté de -Exe)" }
  if (-not (Test-Path (Join-Path $dir "postgres\$archiveName"))) { Copy-Item $archive.FullName (Join-Path $dir "postgres\$archiveName") }
  return (Join-Path $dir 'RadexPaieRH.exe')
}

# ---- sandbox environment ----
function Use-Sandbox($root) {
  foreach ($d in 'Local', 'Roaming', 'ProgramData') { New-Item -ItemType Directory -Force (Join-Path $root $d) | Out-Null }
  $env:LOCALAPPDATA = Join-Path $root 'Local'; $env:APPDATA = Join-Path $root 'Roaming'; $env:ProgramData = Join-Path $root 'ProgramData'
}
function Use-Real { $env:LOCALAPPDATA = $realLocal; $env:APPDATA = $realRoaming; $env:ProgramData = $realProgramData }
function PgRoot { Join-Path $env:LOCALAPPDATA 'RadexPaieRH\postgres' }
function Creds { $j = Join-Path (PgRoot) 'pg-credentials.json'; try { Get-Content $j -Raw -ErrorAction Stop | ConvertFrom-Json } catch { $null } }
function PgProcs($under) { Get-Process postgres, pg_ctl -ErrorAction SilentlyContinue | Where-Object { try { $_.Path -like "$under*" } catch { $false } } }
function Stop-Under($under) {
  Get-Process RadexPaieRH -ErrorAction SilentlyContinue | Where-Object { try { $_.Path -like "$work*" -or $_.Path -like "$inst*" } catch { $false } } | Stop-Process -Force -ErrorAction SilentlyContinue
  PgProcs $under | Stop-Process -Force -ErrorAction SilentlyContinue
  $sw = [Diagnostics.Stopwatch]::StartNew(); while ((PgProcs $under) -and $sw.Elapsed.TotalSeconds -lt 15) { Start-Sleep -Milliseconds 300 }
}
# Ports listened on by PostgreSQL processes running from a folder (netstat: no WMI for standard users).
function OwnPorts($under) {
  $ports = @()
  foreach ($line in (netstat -ano -p TCP | Select-String 'LISTENING')) {
    $f = ($line.ToString() -split '\s+') | Where-Object { $_ }
    $p = Get-Process -Id ([int]$f[-1]) -ErrorAction SilentlyContinue
    if ($p -and $p.Name -eq 'postgres') { $path = try { $p.Path } catch { '' }; if ($path -like "$under*") { $ports += [int](($f[1] -split ':')[-1]) } }
  }
  $ports | Sort-Object -Unique
}
function WaitOwn($under, $seconds) { $sw = [Diagnostics.Stopwatch]::StartNew(); while ($sw.Elapsed.TotalSeconds -lt $seconds) { $p = OwnPorts $under; if ($p) { return [math]::Round($sw.Elapsed.TotalSeconds) }; Start-Sleep -Milliseconds 500 }; -1 }
function WaitOwnGone($under, $seconds) { $sw = [Diagnostics.Stopwatch]::StartNew(); while ((OwnPorts $under) -and $sw.Elapsed.TotalSeconds -lt $seconds) { Start-Sleep -Milliseconds 200 } }
function PortUp($port) { if (-not $port) { return $false }; $c = New-Object Net.Sockets.TcpClient; try { $c.ConnectAsync('127.0.0.1', [int]$port).Wait(400) -and $c.Connected } catch { $false } finally { $c.Dispose() } }

# Hidden headless start: database start + marker write/read; returns the JSON object (+ exit, seconds).
function Selfcheck($exe, [string]$marker = 'check', [string]$expect = '', [int]$timeout = $StartTimeout) {
  $out = Join-Path $work ("sc-" + [guid]::NewGuid().ToString('N') + '.json')
  $argList = @('--selfcheck', "--selfcheck-out=`"$out`"", "--selfcheck-marker=$marker", "--selfcheck-timeout=$timeout")
  if ($expect) { $argList += "--selfcheck-expect=$expect" }
  $p = Start-Process -FilePath $exe -ArgumentList $argList -PassThru -WindowStyle Hidden
  if (-not $p.WaitForExit(($timeout + 30) * 1000)) { $p | Stop-Process -Force -ErrorAction SilentlyContinue; return [pscustomobject]@{ ok = $false; error = 'selfcheck timeout'; exit = -1 } }
  $r = $null; try { $r = Get-Content $out -Raw -ErrorAction Stop | ConvertFrom-Json } catch { $r = [pscustomobject]@{ ok = $false; error = 'no JSON output' } }
  Remove-Item $out -ErrorAction SilentlyContinue
  $r | Add-Member -NotePropertyName exit -NotePropertyValue $p.ExitCode -Force
  return $r
}
function Brief($r) {
  $s = "ok=$($r.ok) t=$([math]::Round([double]$r.seconds,1))s port=$($r.port) markers=$($r.markers)"
  if ($r.expectFound -ne $null) { $s += " kept=$($r.expectFound)" }
  if ($r.code) { $s += " code=$($r.code)" }
  if ($r.error) { $s += " err=" + ($r.error -replace '\s+', ' ').Substring(0, [math]::Min(160, $r.error.Length)) }
  if ($r.recoveries) { $s += " fix=[" + (($r.recoveries | ForEach-Object { ($_ -replace '^\S+ ', '').Substring(0, [math]::Min(60, ($_ -replace '^\S+ ', '').Length)) }) -join ' | ') + "]" }
  $s
}
function WaitPort($port, $seconds) { $sw = [Diagnostics.Stopwatch]::StartNew(); while ($sw.Elapsed.TotalSeconds -lt $seconds) { if (PortUp $port) { return [math]::Round($sw.Elapsed.TotalSeconds) }; Start-Sleep -Milliseconds 500 }; -1 }

# A sandbox with a cluster holding the "baseline" marker, copied per scenario (fast, independent).
function New-Sandbox($name) { $s = Join-Path $work $name; if (Test-Path $s) { Stop-Under $s; Remove-Item -Recurse -Force $s -ErrorAction SilentlyContinue }; Use-Sandbox $s; $s }
function From-Baseline($name) {
  $s = New-Sandbox $name
  Copy-Item -Recurse (Join-Path $script:baseline 'Local\*') (Join-Path $s 'Local') -Force
  Copy-Item -Recurse (Join-Path $script:baseline 'Roaming\*') (Join-Path $s 'Roaming') -Force -ErrorAction SilentlyContinue
  $s
}
function Finish($s) {
  Stop-Under $s
  $left = OwnPorts $work
  if ($left) { "LEAK after $(Split-Path $s -Leaf): postgres still listening on $($left -join ',')"; PgProcs $work | Stop-Process -Force -ErrorAction SilentlyContinue }
  Use-Real; if (-not $KeepSandbox) { Remove-Item -Recurse -Force $s -ErrorAction SilentlyContinue } }

# ======================================================================
if ($Phase -eq 'install') {
  $setup = Join-Path $work 'Setup.exe'
  Invoke-WebRequest -UseBasicParsing ($base + 'RadexPaieRH-Windows-x64-Setup.exe') -OutFile $setup
  $sums = (Invoke-WebRequest -UseBasicParsing ($base + 'SHA256SUMS.txt')).Content
  Result 'download-checksum' ($sums -match (Get-FileHash $setup).Hash.ToLower()) ''
  $p = Start-Process $setup -ArgumentList '/S' -Wait -PassThru
  Result 'silent-install' ($p.ExitCode -eq 0 -and (Test-Path $installedExe)) ("exit=" + $p.ExitCode)
}

if ($Phase -eq 'matrix') {
  $app = Stage-App
  # -- fresh first run (also builds the baseline used by the other scenarios)
  $cache = Join-Path $env:TEMP ('radex-e2e-cache\' + (Get-FileHash $app).Hash.Substring(0, 12))
  if ($Reuse -and (Test-Path (Join-Path $cache 'Local\RadexPaieRH\postgres\pg-credentials.json'))) {
    $script:baseline = $cache
    Use-Sandbox $cache; $baselinePort = (Creds).port; Use-Real
    Result 'fresh-first-run' $null "cached baseline $(Split-Path $cache -Leaf)"
  } else {
  $script:baseline = New-Sandbox 'baseline'
  $r = Selfcheck $app 'baseline'
  $acl = (& icacls.exe (PgRoot)) -join ' '
  $private = ($acl -notmatch 'BUILTIN\\Users|Everyone|Authenticated Users') -and ($acl -match [regex]::Escape($env:USERNAME))
  Result 'fresh-first-run' ($r.ok -and $private -and -not (Test-Path (Join-Path (PgRoot) 'postgres-partial-*'))) ((Brief $r) + " aclPrivate=$private")
  $baselinePort = (Creds).port
  Stop-Under $script:baseline; Use-Real
  if (-not $r.ok) { Result 'matrix' $false 'baseline failed: remaining scenarios skipped'; return }
  if ($Reuse) {
    Remove-Item -Recurse -Force $cache -ErrorAction SilentlyContinue
    New-Item -ItemType Directory -Force $cache | Out-Null
    Copy-Item -Recurse (Join-Path $script:baseline '*') $cache -Force
    # The baseline's server was killed, not shut down: drop its pid file so each
    # scenario starts from a plain stopped cluster (faults are injected explicitly).
    Remove-Item (Join-Path $cache 'Local\RadexPaieRH\postgres\pgdata\postmaster.pid') -Force -ErrorAction SilentlyContinue
    $script:baseline = $cache
  }
  }

  if (Wanted 'interrupted-extraction') {
    $s = New-Sandbox 'partial'; $root = PgRoot; New-Item -ItemType Directory -Force (Join-Path $root 'postgres-partial-4242\bin') | Out-Null
    Set-Content (Join-Path $root 'postgres-partial-4242\bin\postgres.exe') 'trunc'
    $r = Selfcheck $app 'x'
    Result 'interrupted-extraction' ($r.ok -and -not (Test-Path (Join-Path $root 'postgres-partial-*'))) (Brief $r); Finish $s }

  if (Wanted 'binaries-quarantined') {
    $s = From-Baseline 'quarantine'; Remove-Item (Join-Path (PgRoot) 'postgres-17.12.0\bin\postgres.exe') -Force
    $r = Selfcheck $app 'x' 'baseline'
    Result 'binaries-quarantined' ($r.ok -and (Test-Path (Join-Path (PgRoot) 'postgres-17.12.0\bin\postgres.exe'))) (Brief $r); Finish $s }

  if (Wanted 'binaries-access-denied') {
    $s = From-Baseline 'denied'; $pgexe = Join-Path (PgRoot) 'postgres-17.12.0\bin\postgres.exe'
    & icacls.exe $pgexe /deny "${env:USERNAME}:(R)" | Out-Null
    $r = Selfcheck $app 'x' 'baseline'
    $clear = $r.ok -or ($r.code -eq 'PG_BINARIES_BLOCKED')
    Result 'binaries-access-denied' $clear (Brief $r)
    Get-ChildItem (PgRoot) -Recurse -Filter postgres.exe -ErrorAction SilentlyContinue | ForEach-Object { & icacls.exe $_.FullName /remove:d $env:USERNAME | Out-Null }
    Finish $s }

  if (Wanted 'initdb-interrupted-no-version') {
    $s = New-Sandbox 'initdb1'; $d = Join-Path (PgRoot) 'pgdata\base\1'; New-Item -ItemType Directory -Force $d | Out-Null; Set-Content (Join-Path $d 'x') 'x'
    $r = Selfcheck $app 'x'
    Result 'initdb-interrupted-no-version' $r.ok (Brief $r); Finish $s }

  if (Wanted 'initdb-interrupted-with-version') {
    $s = New-Sandbox 'initdb2'; $d = Join-Path (PgRoot) 'pgdata'; New-Item -ItemType Directory -Force (Join-Path $d 'global') | Out-Null; Set-Content (Join-Path $d 'PG_VERSION') '17'
    $r = Selfcheck $app 'x'
    Result 'initdb-interrupted-with-version' $r.ok (Brief $r); Finish $s }

  if (Wanted 'credentials-deleted') {
    $s = From-Baseline 'credsdel'; Remove-Item (Join-Path (PgRoot) 'pg-credentials.json') -Force
    $r = Selfcheck $app 'x' 'baseline'
    Result 'credentials-deleted' ($r.ok -and $r.expectFound) (Brief $r); Finish $s }

  if (Wanted 'credentials-corrupted') {
    $s = From-Baseline 'credsbad'; Set-Content (Join-Path (PgRoot) 'pg-credentials.json') '{"user":"paiemaroc","passw'
    $r = Selfcheck $app 'x' 'baseline'
    Result 'credentials-corrupted' ($r.ok -and $r.expectFound) (Brief $r); Finish $s }

  if (Wanted 'wrong-password') {
    $s = From-Baseline 'wrongpw'
    # Server running with the real password, credentials file says otherwise.
    $r0 = Selfcheck $app 'x' 'baseline'
    $c = Creds; $c.password = 'deadbeef'; $c | ConvertTo-Json | Set-Content (Join-Path (PgRoot) 'pg-credentials.json')
    $r = Selfcheck $app 'x' 'baseline'
    Result 'wrong-password' ($r0.ok -and $r.ok -and $r.expectFound) (Brief $r); Finish $s }

  if (Wanted 'credentials-without-cluster') {
    $s = From-Baseline 'nocluster'; Remove-Item -Recurse -Force (Join-Path (PgRoot) 'pgdata')
    $r = Selfcheck $app 'x'
    Result 'credentials-without-cluster' $r.ok (Brief $r); Finish $s }

  if (Wanted 'port-taken') {
    $s = From-Baseline 'port'; $port = (Creds).port
    $listener = New-Object Net.Sockets.TcpListener([Net.IPAddress]::Loopback, [int]$port); $listener.Start()
    $r = Selfcheck $app 'x' 'baseline'
    $listener.Stop()
    Result 'port-taken' ($r.ok -and $r.expectFound -and $r.port -ne $port) ((Brief $r) + " was=$port"); Finish $s }

  if (Wanted 'stale-pid-dead') {
    $s = From-Baseline 'piddead'; $pidf = Join-Path (PgRoot) 'pgdata\postmaster.pid'
    "999999`r`n$(Join-Path (PgRoot) 'pgdata')`r`n0`r`n$baselinePort`r`n`r`nlocalhost`r`n0 0`r`nready   " | Set-Content $pidf
    $r = Selfcheck $app 'x' 'baseline'
    Result 'stale-pid-dead' ($r.ok -and $r.seconds -lt 60) (Brief $r); Finish $s }

  if (Wanted 'stale-pid-reused') {
    $s = From-Baseline 'pidreuse'; $pidf = Join-Path (PgRoot) 'pgdata\postmaster.pid'
    "$PID`r`n$(Join-Path (PgRoot) 'pgdata')`r`n0`r`n$((Creds).port)`r`n`r`nlocalhost`r`n0 0`r`nready   " | Set-Content $pidf
    $r = Selfcheck $app 'x' 'baseline'
    Result 'stale-pid-reused' ($r.ok -and $r.seconds -lt 60) (Brief $r); Finish $s }

  if (Wanted 'postmaster-killed') {
    $s = From-Baseline 'pmkill'; $r0 = Selfcheck $app 'x'
    $pm = [int](Get-Content (Join-Path (PgRoot) 'pgdata\postmaster.pid') -First 1); Stop-Process -Id $pm -Force
    $r = Selfcheck $app 'x' 'baseline'
    Result 'postmaster-killed-children-alive' ($r0.ok -and $r.ok -and $r.expectFound) (Brief $r); Finish $s }

  if (Wanted 'all-killed') {
    $s = From-Baseline 'allkill'; $r0 = Selfcheck $app 'x'; PgProcs $s | Stop-Process -Force
    $r = Selfcheck $app 'x' 'baseline'
    Result 'all-postgres-killed' ($r0.ok -and $r.ok -and $r.expectFound) (Brief $r); Finish $s }

  if (Wanted 'hba-left-by-repair') {
    $s = From-Baseline 'hba'; $d = Join-Path (PgRoot) 'pgdata'
    Copy-Item (Join-Path $d 'pg_hba.conf') (Join-Path $d 'pg_hba.conf.radexpaierh-sauvegarde'); Set-Content (Join-Path $d 'pg_hba.conf') 'host all paiemaroc 127.0.0.1/32 trust'
    $r = Selfcheck $app 'x' 'baseline'
    $restored = -not (Select-String -Path (Join-Path $d 'pg_hba.conf') -Pattern '^\s*host\s+all\s+paiemaroc\s+127\.0\.0\.1/32\s+trust' -Quiet)
    Result 'hba-left-by-interrupted-repair' ($r.ok -and $restored) ((Brief $r) + " restored=$restored"); Finish $s }

  if (Wanted 'concurrent-starts') {
    $s = From-Baseline 'concurrent'
    $o1 = Join-Path $work 'c1.json'; $o2 = Join-Path $work 'c2.json'
    $p1 = Start-Process $app -ArgumentList '--selfcheck', "--selfcheck-out=`"$o1`"", '--selfcheck-expect=baseline' -PassThru -WindowStyle Hidden
    $p2 = Start-Process $app -ArgumentList '--selfcheck', "--selfcheck-out=`"$o2`"", '--selfcheck-expect=baseline' -PassThru -WindowStyle Hidden
    $null = $p1.WaitForExit(300000); $null = $p2.WaitForExit(300000)
    $a = Get-Content $o1 -Raw | ConvertFrom-Json; $b = Get-Content $o2 -Raw | ConvertFrom-Json; Remove-Item $o1, $o2 -ErrorAction SilentlyContinue
    Result 'concurrent-starts-same-user' ($a.ok -and $b.ok) ("a: " + (Brief $a) + " / b: " + (Brief $b)); Finish $s }

  if (Wanted 'unicode-path') {
    $s = New-Sandbox 'Zoë Benali ü'; $r = Selfcheck $app 'u'
    $r2 = Selfcheck $app 'x' 'u'
    Result 'unicode-space-profile-path' ($r.ok -and $r2.ok -and $r2.expectFound) (Brief $r2); Finish $s }

  if (Wanted 'long-path') {
    $s = New-Sandbox ('long-' + ('abcdefghij' * 13)); $r = Selfcheck $app 'x'
    Result 'long-profile-path' $r.ok ((Brief $r) + " len=$($env:LOCALAPPDATA.Length)"); Finish $s }

  if (Wanted 'read-only-profile') {
    $s = New-Sandbox 'readonly'; & icacls.exe $env:LOCALAPPDATA /deny "${env:USERNAME}:(OI)(CI)(W,D,AD,WD)" | Out-Null
    $r = Selfcheck $app 'x' '' 60
    & icacls.exe $env:LOCALAPPDATA /remove:d $env:USERNAME | Out-Null
    Result 'read-only-profile' ((-not $r.ok) -and $r.code -eq 'PG_DATA_READONLY' -and $r.seconds -lt 30) (Brief $r); Finish $s }

  if (Wanted 'legacy-0.4-programdata') {
    $s = New-Sandbox 'legacy04'; $src = Join-Path $s 'ProgramData\PaieMaroc\postgres'; New-Item -ItemType Directory -Force $src | Out-Null
    Copy-Item -Recurse (Join-Path $script:baseline 'Local\RadexPaieRH\postgres\*') $src
    $r = Selfcheck $app 'x' 'baseline'
    $moved = (Test-Path (Join-Path $s 'Local\RadexPaieRH\postgres\pgdata\PG_VERSION')) -and ((Get-ChildItem (Join-Path $s 'ProgramData\PaieMaroc') -Filter 'postgres.migre-*').Count -ge 1)
    Result 'upgrade-from-0.4-programdata' ($r.ok -and $r.expectFound -and $moved) ((Brief $r) + " moved=$moved"); Finish $s }

  if (Wanted 'legacy-0.5-programdata') {
    $s = New-Sandbox 'legacy05'; $src = Join-Path $s 'ProgramData\RadexPaieRH\postgres'; New-Item -ItemType Directory -Force $src | Out-Null
    Copy-Item -Recurse (Join-Path $script:baseline 'Local\RadexPaieRH\postgres\*') $src
    $r = Selfcheck $app 'x' 'baseline'
    Result 'upgrade-from-0.5.1-programdata' ($r.ok -and $r.expectFound) (Brief $r); Finish $s }

  if (Wanted 'legacy-other-account') {
    # The machine's real ProgramData cluster (another account's, unreadable here): never written to.
    $s = New-Sandbox 'foreign'; $env:ProgramData = $realProgramData
    $r = Selfcheck $app 'x'
    $notice = Get-Content (Join-Path $env:APPDATA 'RadexPaieRH\database-notice.json') -Raw -ErrorAction SilentlyContinue
    Result 'programdata-of-other-account' ($r.ok) ((Brief $r) + " notice=" + [bool]$notice); Finish $s }

  if (Wanted 'gui') {
    # ---- runtime with the real window process (watchdog, instances) ----
    $s = From-Baseline 'gui'
    $g = Start-Process $app -PassThru
    $t = WaitOwn $s 180; Start-Sleep 3
    PgProcs $s | Stop-Process -Force; WaitOwnGone $s 10
    $back = WaitOwn $s 60
    Result 'watchdog-all-killed' ($t -ge 0 -and $back -ge 0 -and -not $g.HasExited) "start=$t back=$back ports=$(OwnPorts $s)"
    Start-Sleep 4
    $pm = [int](Get-Content (Join-Path (PgRoot) 'pgdata\postmaster.pid') -First 1 -ErrorAction SilentlyContinue)
    if ($pm) { Stop-Process -Id $pm -Force -ErrorAction SilentlyContinue }
    WaitOwnGone $s 10; $back = WaitOwn $s 60
    Result 'watchdog-postmaster-killed' ($pm -gt 0 -and $back -ge 0 -and -not $g.HasExited) "pid=$pm back=$back"
    Start-Sleep 4
    $pm2 = [int](Get-Content (Join-Path (PgRoot) 'pgdata\postmaster.pid') -First 1 -ErrorAction SilentlyContinue)
    $killed = PgProcs $s | Where-Object { $_.Id -ne $pm2 } | Select-Object -First 2
    $killed | Stop-Process -Force -ErrorAction SilentlyContinue
    Start-Sleep 5; $back = WaitOwn $s 60
    $r = Selfcheck $app 'x' 'baseline'
    Result 'watchdog-children-killed' ($killed.Count -gt 0 -and $back -ge 0 -and $r.ok -and -not $g.HasExited) "killed=$($killed.Count) back=$back $(Brief $r)"
    # second instance: exits, first stays
    $g2 = Start-Process $app -PassThru; $exited = $g2.WaitForExit(20000)
    Result 'second-instance' ($exited -and -not $g.HasExited) ("secondExited=$exited firstAlive=" + (-not $g.HasExited))
    if (-not $exited) { $g2 | Stop-Process -Force -ErrorAction SilentlyContinue }
    # app killed mid-session, then a start: data intact
    $g | Stop-Process -Force; Start-Sleep 1
    $r = Selfcheck $app 'x' 'baseline'
    Result 'app-killed-then-restart' ($r.ok -and $r.expectFound) (Brief $r)
    Stop-Under $s
    # killed during the start (port open, recovery not finished)
    $g = Start-Process $app -PassThru
    $sw = [Diagnostics.Stopwatch]::StartNew(); while (-not (OwnPorts $s) -and $sw.Elapsed.TotalSeconds -lt 180) { Start-Sleep -Milliseconds 100 }
    PgProcs $s | Stop-Process -Force; WaitOwnGone $s 10
    $back = WaitOwn $s 120; Start-Sleep 2
    Result 'killed-during-startup' ($back -ge 0 -and -not $g.HasExited) "back=$back"
    # Close that window first: otherwise the next start is a second instance,
    # which exits by design (one window per account).
    $g | Stop-Process -Force -ErrorAction SilentlyContinue; Start-Sleep 1
    Stop-Under $s
    # crash loop: pg_ctl made unusable while the app runs -> the watchdog gives up and journals it
    $g = Start-Process $app -PassThru; $t = WaitOwn $s 180; Start-Sleep 3
    # A broken setting makes every restart fail (missing programs would just be
    # re-extracted by the self-repair, so they no longer cause a crash loop).
    $autoConf = Join-Path (PgRoot) 'pgdata\postgresql.auto.conf'; $autoBefore = Get-Content $autoConf -Raw
    Add-Content $autoConf "radex_matrix_broken_setting = 'x'"
    PgProcs $s | Stop-Process -Force
    $journal = Join-Path $env:APPDATA 'RadexPaieRH\updates\journal.json'
    $sw = [Diagnostics.Stopwatch]::StartNew(); $gaveUp = $false
    while ($sw.Elapsed.TotalSeconds -lt 240 -and -not $gaveUp) { Start-Sleep 5; $gaveUp = [bool](Select-String -Path $journal -Pattern 'abandonn' -Quiet -ErrorAction SilentlyContinue) }
    Set-Content $autoConf $autoBefore -NoNewline
    Result 'crash-loop-stops' ($t -ge 0 -and $gaveUp -and -not $g.HasExited) ("start=$t gaveUpAfter=" + [math]::Round($sw.Elapsed.TotalSeconds) + "s appAlive=" + (-not $g.HasExited))
    $g | Stop-Process -Force -ErrorAction SilentlyContinue
    $r = Selfcheck $app 'x' 'baseline'
    Result 'repair-after-crash-loop' ($r.ok -and $r.expectFound) (Brief $r)
    Finish $s
  }
  Use-Real
  if (-not $KeepSandbox) { Stop-Under $work; Remove-Item -Recurse -Force (Join-Path $work 'baseline'), (Join-Path $work 'app') -ErrorAction SilentlyContinue }
}

if ($Phase -eq 'profile') {
  # The installed application on the real profile (the account's own database, never reset).
  Use-Real; $root = PgRoot
  Stop-Under $root
  $r = Selfcheck $installedExe 'profile'
  Result 'real-profile-start' $r.ok (Brief $r)
  if ($r.ok) {
    Stop-Under $root
    $pidf = Join-Path $root 'pgdata\postmaster.pid'
    "$PID`r`n$(Join-Path $root 'pgdata')`r`n0`r`n$((Creds).port)`r`n`r`nlocalhost`r`n0 0`r`nready   " | Set-Content $pidf
    $r = Selfcheck $installedExe 'profile' 'profile'
    Result 'real-profile-stale-pid' ($r.ok -and $r.expectFound -and $r.seconds -lt 60) (Brief $r)
  }
  Result 'no-partial-dirs' (-not (Test-Path (Join-Path $root 'postgres-partial-*'))) ''
  Stop-Under $root
}

if ($Phase -eq 'reinstall') {
  # Published installer over a running app, uninstall (data kept), reinstall: the data is picked up again.
  # -Exe (an unreleased build with --selfcheck) is copied over the installed exe after each install.
  Use-Real; $root = PgRoot
  $test = if ($Exe) { (Resolve-Path $Exe).Path } else { $installedExe }
  $stage = Join-Path $work 'test.exe'; Copy-Item $test $stage -Force
  $setup = Join-Path $work 'Setup.exe'
  Invoke-WebRequest -UseBasicParsing ($base + 'RadexPaieRH-Windows-x64-Setup.exe') -OutFile $setup
  $g = Start-Process $installedExe -PassThru; $null = WaitPort ((Creds).port) 120; Start-Sleep 3
  $p = Start-Process $setup -ArgumentList '/S' -PassThru; $done = $p.WaitForExit(300000)
  Result 'installer-over-running-app' ($done -and $p.ExitCode -eq 0 -and (Test-Path $installedExe)) ("exit=$($p.ExitCode) appStillRunning=" + (-not $g.HasExited))
  Stop-Under $root
  $un = Join-Path $inst 'uninstall.exe'
  $p = Start-Process $un -ArgumentList '/S' -PassThru; $null = $p.WaitForExit(300000); Start-Sleep 5
  $kept = (Test-Path (Join-Path $root 'pgdata\PG_VERSION')) -and (Test-Path (Join-Path $root 'pg-credentials.json'))
  Result 'uninstall-keeps-data' ($kept -and -not (Test-Path $installedExe)) "dataKept=$kept"
  $p = Start-Process $setup -ArgumentList '/S' -PassThru; $null = $p.WaitForExit(300000)
  Stop-Under $root; Copy-Item $stage $installedExe -Force
  $r = Selfcheck $installedExe 'reinstall' 'profile'
  Result 'reinstall-picks-data-up' ($r.ok -and $r.expectFound) (Brief $r)
  Stop-Under $root
}

if ($Phase -eq 'update') {
  # Expects an older version installed; launches it, waits for the update to be staged, relaunches to apply.
  Use-Real; Stop-Under (PgRoot)
  $app = Start-Process $installedExe -PassThru
  $staged = $false; $sw = [Diagnostics.Stopwatch]::StartNew()
  while ($sw.Elapsed.TotalSeconds -lt 600) { if (Test-Path "$installedExe.new") { $staged = $true; break }; Start-Sleep 5 }
  Result 'update-staged' $staged ("seconds=" + [math]::Round($sw.Elapsed.TotalSeconds))
  Stop-Under (PgRoot); Start-Sleep 2
  $app = Start-Process $installedExe -PassThru; Start-Sleep 20
  Result 'update-applied' (-not (Test-Path "$installedExe.new")) ''
  Stop-Under (PgRoot)
}
