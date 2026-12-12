package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater"
)

func TestWindowsInstallRebrandWaitsForHealthyLegacyExe(t *testing.T) {
	stateDir := t.TempDir()
	exe := `C:\Users\a\AppData\Local\Programs\PaieMaroc\PaieMaroc.exe`
	if windowsInstallNeedsRebrand(`C:\Users\a\AppData\Local\Programs\RadexPaieRH\RadexPaieRH.exe`, stateDir) {
		t.Fatal("a fresh installation has nothing to rename")
	}
	if err := updater.SaveState(stateDir, updater.State{Applied: &updater.Applied{Version: "0.5.0"}}); err != nil {
		t.Fatal(err)
	}
	if windowsInstallNeedsRebrand(exe, stateDir) {
		t.Fatal("must wait until the update is healthy (rollback keeps the old shortcuts valid)")
	}
	if err := updater.MarkHealthy(stateDir, "0.5.0"); err != nil {
		t.Fatal(err)
	}
	if !windowsInstallNeedsRebrand(exe, stateDir) {
		t.Fatal("healthy legacy install must be relabelled")
	}
	os.WriteFile(filepath.Join(stateDir, installRebrandedMarker), []byte("{}"), 0o600)
	if windowsInstallNeedsRebrand(exe, stateDir) {
		t.Fatal("done once")
	}
}

func TestWindowsInstallRebrandScriptOnlyTouchesOwnShortcutsAndEntry(t *testing.T) {
	script := windowsInstallRebrandScript(`C:\Users\O'Neil\AppData\Local\Programs\PaieMaroc\PaieMaroc.exe`, "0.5.0")
	for _, want := range []string{
		`$exe = 'C:\Users\O''Neil\AppData\Local\Programs\PaieMaroc\PaieMaroc.exe'`,
		"'PaieMaroc.lnk'", "'Radex Paie & RH.lnk'",
		"TargetPath -ieq $exe", "DisplayIcon -ieq $exe",
		`HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\PaieMarocPaieMaroc`,
		"-Name Publisher -Value 'Radex'",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script lacks %q:\n%s", want, script)
		}
	}
	if strings.Contains(script, "Move-Item") || strings.Contains(script, "Remove-Item -LiteralPath $exe") {
		t.Error("program files must never move")
	}
}
