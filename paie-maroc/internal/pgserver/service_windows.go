//go:build windows

package pgserver

import (
	"context"
	"encoding/base64"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"unicode/utf16"
)

// ServiceName is the Windows service running PostgreSQL.
const ServiceName = "PaieMarocDB"

func hideWindow(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

// startService starts the PaieMarocDB service, registering it first with one
// UAC prompt. The service runs as NetworkService on the cluster in
// %ProgramData%\PaieMaroc\postgres, starts with Windows and is restricted to
// localhost. If the user declines UAC, Ensure falls back to pg_ctl.
func (server *Server) startService(ctx context.Context) (string, error) {
	out, err := server.run(ctx, "sc.exe", "query", ServiceName)
	if err == nil && strings.Contains(out, "RUNNING") {
		return "service Windows " + ServiceName, nil
	}
	script := ServiceScript(server.tool("pg_ctl"), server.cfg.Root, server.data, err == nil)
	if out, err := server.run(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", ElevatedCommand(script)); err != nil {
		return "", fmt.Errorf("enregistrement du service refusé ou impossible: %v %s", err, strings.TrimSpace(out))
	}
	return "service Windows " + ServiceName, nil
}

// ServiceScript is the elevated PowerShell script. It locks the folder down to
// the current user, SYSTEM, Administrators and NetworkService (the folder holds
// the database password), registers the service when missing, then starts it.
func ServiceScript(pgCtl, root, data string, exists bool) string {
	q := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "''") + "'" }
	lines := []string{
		"$ErrorActionPreference = 'Stop'",
		"$root = " + q(root),
		"& icacls.exe $root /inheritance:r /grant:r \"${env:USERDOMAIN}\\${env:USERNAME}:(OI)(CI)F\" '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' '*S-1-5-20:(OI)(CI)M' /T /Q | Out-Null",
		"if ($LASTEXITCODE -ne 0) { exit 10 }",
	}
	if !exists {
		lines = append(lines,
			"& "+q(pgCtl)+" register -N "+ServiceName+" -U 'NT AUTHORITY\\NetworkService' -D "+q(data)+" -S auto -w",
			"if ($LASTEXITCODE -ne 0) { exit 11 }",
			"& sc.exe failure "+ServiceName+" reset= 86400 actions= restart/5000/restart/5000/restart/30000 | Out-Null",
		)
	}
	lines = append(lines,
		"Start-Service -Name "+ServiceName,
		"(Get-Service -Name "+ServiceName+").WaitForStatus('Running', '00:01:00')",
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

// RemoveService stops and unregisters the service (elevated; uninstall).
func RemoveService(ctx context.Context) error {
	script := "Stop-Service -Name " + ServiceName + " -ErrorAction SilentlyContinue\n& sc.exe delete " + ServiceName + " | Out-Null"
	return exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", ElevatedCommand(script)).Run()
}
