package pgserver

// Windows PowerShell scripts. They live in a file without build constraints
// so that their text is tested on every platform.

import (
	"encoding/base64"
	"strings"
	"unicode/utf16"
)

// ServiceScript is the elevated PowerShell script. It locks the folder down to
// the user (by SID: account names do not resolve on every workgroup machine,
// and the elevated identity may be another administrator), SYSTEM,
// Administrators and NetworkService (the folder holds the database password),
// registers the service when missing, then starts it. userSID "" falls back to
// the identity running the script.
func ServiceScript(name, pgCtl, root, data, userSID string, exists bool) string {
	q := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "''") + "'" }
	sid := "[Security.Principal.WindowsIdentity]::GetCurrent().User.Value"
	if ValidSID(userSID) {
		sid = q(userSID)
	}
	lines := []string{
		"$ErrorActionPreference = 'Stop'",
		"$root = " + q(root),
		"$user = " + sid,
		"& icacls.exe $root /inheritance:r /grant:r \"*${user}:(OI)(CI)F\" '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' '*S-1-5-20:(OI)(CI)M' /T /Q | Out-Null",
		"if ($LASTEXITCODE -ne 0) { exit 10 }",
	}
	if !exists {
		lines = append(lines,
			"& "+q(pgCtl)+" register -N "+name+" -U 'NT AUTHORITY\\NetworkService' -D "+q(data)+" -S auto -w",
			"if ($LASTEXITCODE -ne 0) { exit 11 }",
			"& sc.exe failure "+name+" reset= 86400 actions= restart/5000/restart/5000/restart/30000 | Out-Null",
		)
	}
	lines = append(lines,
		"Start-Service -Name "+name,
		"(Get-Service -Name "+name+").WaitForStatus('Running', '00:01:00')",
	)
	return strings.Join(lines, "\n")
}

// ElevatedCommand wraps script in a UAC-elevated, hidden PowerShell and
// propagates its exit code.
func ElevatedCommand(script string) string {
	encoded := encodePowerShell(script)
	return "$p = Start-Process -FilePath powershell.exe -Verb RunAs -Wait -PassThru -WindowStyle Hidden " +
		"-ArgumentList '-NoProfile','-NonInteractive','-EncodedCommand','" + encoded + "'; exit $p.ExitCode"
}

func encodePowerShell(script string) string {
	units := utf16.Encode([]rune(script))
	raw := make([]byte, len(units)*2)
	for i, unit := range units {
		raw[2*i], raw[2*i+1] = byte(unit), byte(unit>>8)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

// MigrationPlan describes the move of a Windows cluster from its pre-rename
// root (%ProgramData%\PaieMaroc\postgres, service PaieMarocDB) to the current
// one (%ProgramData%\RadexPaieRH\postgres, service RadexPaieRHDB).
type MigrationPlan struct {
	OldRoot, NewRoot       string
	OldService, NewService string
	// BinRel is the binaries folder relative to the root
	// (postgres-<version>\bin), the same before and after the move.
	BinRel string
}

// Exit codes of MigrationScript. 0 means migrated; anything else means the
// old service and folder were left (or put back) as they were.
const (
	MigrateOK           = 0
	MigrateAlreadyDone  = 30
	MigrateNoSource     = 31
	MigrateNewSvcExists = 32
	MigrateStopFailed   = 20
	MigrateMoveFailed   = 21
	MigrateRegisterFail = 23
	MigrateStartFailed  = 24
)

// MigrationScript is the single elevated script (one UAC prompt) that stops
// the old service, moves the cluster, registers and starts the new service
// and only then deletes the old one. Every failure before the last step rolls
// back: the new service is removed, the folder moved back and the old service
// restarted if it was running.
func MigrationScript(plan MigrationPlan) string {
	q := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "''") + "'" }
	join := func(root, rel string) string { return strings.TrimRight(root, `\`) + `\` + strings.TrimLeft(rel, `\`) }
	lines := []string{
		"$ErrorActionPreference = 'Stop'",
		"$old = " + q(plan.OldRoot),
		"$new = " + q(plan.NewRoot),
		"$oldSvc = " + q(plan.OldService),
		"$newSvc = " + q(plan.NewService),
		"$oldPgCtl = " + q(join(plan.OldRoot, join(plan.BinRel, "pg_ctl.exe"))),
		"$newPgCtl = " + q(join(plan.NewRoot, join(plan.BinRel, "pg_ctl.exe"))),
		"$oldData = Join-Path $old 'pgdata'",
		"$newData = Join-Path $new 'pgdata'",
		"function Svc($n) { Get-Service -Name $n -ErrorAction SilentlyContinue }",
		"if (Test-Path -LiteralPath (Join-Path $newData 'PG_VERSION')) { exit 30 }",
		"if (-not (Test-Path -LiteralPath (Join-Path $oldData 'PG_VERSION'))) { exit 31 }",
		"if (Svc $newSvc) { exit 32 }",
		"$oldExists = [bool](Svc $oldSvc)",
		"$oldWasRunning = $oldExists -and ((Svc $oldSvc).Status -eq 'Running')",
		"$registered = $false",
		"$moved = $false",
		"function Restore($code) {",
		"  if ($registered) {",
		"    Stop-Service -Name $newSvc -Force -ErrorAction SilentlyContinue",
		"    & sc.exe delete $newSvc | Out-Null",
		"    Start-Sleep -Seconds 2",
		"  }",
		"  if ($moved) { Move-Item -LiteralPath $new -Destination $old -ErrorAction SilentlyContinue }",
		"  if ($oldWasRunning) { Start-Service -Name $oldSvc -ErrorAction SilentlyContinue }",
		"  exit $code",
		"}",
		"try {",
		"  if ($oldExists -and (Svc $oldSvc).Status -ne 'Stopped') { Stop-Service -Name $oldSvc -Force; (Get-Service -Name $oldSvc).WaitForStatus('Stopped', '00:01:00') }",
		"  if (Test-Path -LiteralPath (Join-Path $oldData 'postmaster.pid')) { & $oldPgCtl stop -D $oldData -m fast -w -t 60 2>&1 | Out-Null }",
		"} catch { Restore 20 }",
		"try {",
		"  New-Item -ItemType Directory -Force -Path (Split-Path -Parent $new) | Out-Null",
		"  Move-Item -LiteralPath $old -Destination $new",
		"  $moved = $true",
		"} catch { Restore 21 }",
		"& $newPgCtl register -N $newSvc -U 'NT AUTHORITY\\NetworkService' -D $newData -S auto -w",
		"if ($LASTEXITCODE -ne 0) { Restore 23 }",
		"$registered = $true",
		"& sc.exe failure $newSvc reset= 86400 actions= restart/5000/restart/5000/restart/30000 | Out-Null",
		"try {",
		"  Start-Service -Name $newSvc",
		"  (Get-Service -Name $newSvc).WaitForStatus('Running', '00:01:00')",
		"} catch { Restore 24 }",
		"if ($oldExists) {",
		"  & sc.exe config $oldSvc start= disabled | Out-Null",
		"  & sc.exe delete $oldSvc | Out-Null",
		"}",
		"$oldParent = Split-Path -Parent $old",
		"if ((Test-Path -LiteralPath $oldParent) -and -not (Get-ChildItem -Force -LiteralPath $oldParent)) { Remove-Item -LiteralPath $oldParent -ErrorAction SilentlyContinue }",
		"exit 0",
	}
	return strings.Join(lines, "\n")
}
