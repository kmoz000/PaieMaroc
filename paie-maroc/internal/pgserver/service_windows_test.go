//go:build windows

package pgserver

import (
	"strings"
	"testing"
)

func TestServiceScriptLocksFolderAndRegistersOnce(t *testing.T) {
	script := ServiceScript(`C:\ProgramData\PaieMaroc\postgres\postgres-17.12.0\bin\pg_ctl.exe`, `C:\ProgramData\PaieMaroc\postgres`, `C:\ProgramData\PaieMaroc\postgres\pgdata`, false)
	for _, want := range []string{"/inheritance:r", "*S-1-5-20:(OI)(CI)M", "register -N PaieMarocDB", "NT AUTHORITY\\NetworkService", "-S auto", "Start-Service -Name PaieMarocDB"} {
		if !strings.Contains(script, want) {
			t.Errorf("script lacks %q:\n%s", want, script)
		}
	}
	if again := ServiceScript("pg_ctl.exe", `C:\x`, `C:\x\pgdata`, true); strings.Contains(again, "register") {
		t.Errorf("existing service registered twice:\n%s", again)
	}
	if quoted := ServiceScript("pg_ctl.exe", `C:\O'Brien`, `C:\O'Brien\pgdata`, false); !strings.Contains(quoted, `'C:\O''Brien'`) {
		t.Errorf("single quote not escaped:\n%s", quoted)
	}
	if command := ElevatedCommand("exit 0"); !strings.Contains(command, "-Verb RunAs") || !strings.Contains(command, "exit $p.ExitCode") {
		t.Errorf("elevated command = %s", command)
	}
}
