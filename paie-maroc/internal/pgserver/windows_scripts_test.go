package pgserver

import (
	"strings"
	"testing"
)

func TestServiceScriptLocksFolderAndRegistersOnce(t *testing.T) {
	script := ServiceScript(ServiceName, `C:\ProgramData\RadexPaieRH\postgres\postgres-17.12.0\bin\pg_ctl.exe`, `C:\ProgramData\RadexPaieRH\postgres`, `C:\ProgramData\RadexPaieRH\postgres\pgdata`, "S-1-5-21-1004336348-1177238915-682003330-1001", false)
	for _, want := range []string{"/inheritance:r", "*S-1-5-20:(OI)(CI)M", "register -N RadexPaieRHDB", "NT AUTHORITY\\NetworkService", "-S auto", "Start-Service -Name RadexPaieRHDB"} {
		if !strings.Contains(script, want) {
			t.Errorf("script lacks %q:\n%s", want, script)
		}
	}
	if again := ServiceScript(ServiceName, "pg_ctl.exe", `C:\x`, `C:\x\pgdata`, "", true); strings.Contains(again, "register") {
		t.Errorf("existing service registered twice:\n%s", again)
	}
	if quoted := ServiceScript(ServiceName, "pg_ctl.exe", `C:\O'Brien`, `C:\O'Brien\pgdata`, "S-1-5-21-1-2-3-1001'; whoami #", false); !strings.Contains(quoted, `'C:\O''Brien'`) {
		t.Errorf("single quote not escaped:\n%s", quoted)
	}
	// The user is granted by SID (names such as WORKGROUP\argon do not always
	// resolve: "No mapping between account names and security IDs").
	if !strings.Contains(script, "$user = 'S-1-5-21-1004336348-1177238915-682003330-1001'") || !strings.Contains(script, `"*${user}:(OI)(CI)F"`) ||
		strings.Contains(script, "USERNAME") || strings.Contains(script, "USERDOMAIN") {
		t.Errorf("user not granted by SID:\n%s", script)
	}
	if again := ServiceScript(ServiceName, "pg_ctl.exe", `C:\x`, `C:\x\pgdata`, "", true); !strings.Contains(again, "WindowsIdentity]::GetCurrent().User.Value") {
		t.Errorf("no SID fallback:\n%s", again)
	}
	if quoted := ServiceScript(ServiceName, "pg_ctl.exe", `C:\x`, `C:\x\pgdata`, "S-1-5-21-1-2-3-1001'; whoami #", false); strings.Contains(quoted, "whoami") {
		t.Errorf("invalid SID embedded in the script:\n%s", quoted)
	}
	if command := ElevatedCommand("exit 0"); !strings.Contains(command, "-Verb RunAs") || !strings.Contains(command, "exit $p.ExitCode") {
		t.Errorf("elevated command = %s", command)
	}
}
