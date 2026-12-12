package main

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/brand"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater"
)

// Installations made before the rename keep their files where they are: an
// update only replaces the program at its existing path (PaieMaroc.exe in
// %LOCALAPPDATA%\Programs\PaieMaroc, /Applications/PaieMaroc.app). Moving the
// Windows folder is impossible while the program runs from it, and the old
// uninstaller references those paths, so on Windows only what users see is
// renamed: the shortcuts and the "Applications installées" entry. On macOS the
// bundle itself is renamed (see updater.RenameLegacyBundle). Both wait until
// the new version is proven healthy: before that the updater may still roll
// back to the previous program at the same path.

const (
	legacyExeName           = "PaieMaroc.exe"
	legacyUninstallKey      = `Software\Microsoft\Windows\CurrentVersion\Uninstall\PaieMarocPaieMaroc`
	installRebrandedMarker  = "install-rebranded.json"
	legacyShortcutName      = "PaieMaroc.lnk"
	currentShortcutBaseName = brand.DisplayName + ".lnk"
)

// rebrandInstallAtLaunch runs in main() after the updater. It returns true
// when the renamed macOS bundle was launched and this process must exit.
func rebrandInstallAtLaunch() bool {
	if version == updater.DevVersion {
		return false
	}
	stateDir, err := updateStateDir()
	if err != nil {
		return false
	}
	switch goruntime.GOOS {
	case "darwin":
		swapper := updater.Swapper{Version: version, Layout: currentLayout(), StateDir: stateDir, System: updater.OSSystem()}
		err := swapper.RenameLegacyBundle()
		if err == nil {
			return true
		}
		if !errors.Is(err, updater.ErrNoRename) {
			log.Println("renommage de l'application:", err)
		}
	case "windows":
		if runningAsPackage() {
			return false
		}
		exe, err := os.Executable()
		if err != nil || !windowsInstallNeedsRebrand(exe, stateDir) {
			return false
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			if out, err := runCommand(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", windowsInstallRebrandScript(exe, version)); err != nil {
				log.Println("raccourcis et désinstallation:", err, strings.TrimSpace(out))
				return
			}
			_ = os.WriteFile(filepath.Join(stateDir, installRebrandedMarker), []byte(`{"version":"`+version+`"}`), 0o600)
		}()
	}
	return false
}

// windowsInstallNeedsRebrand: a pre-rename executable name, a healthy
// version, and not done yet.
func windowsInstallNeedsRebrand(exe, stateDir string) bool {
	if !strings.EqualFold(exe[strings.LastIndexAny(exe, `\/`)+1:], legacyExeName) {
		return false
	}
	if _, err := os.Stat(filepath.Join(stateDir, installRebrandedMarker)); err == nil {
		return false
	}
	state, err := updater.LoadState(stateDir)
	if err != nil || state.Pending != nil || (state.Applied != nil && !state.Applied.Healthy) {
		return false
	}
	return true
}

// windowsInstallRebrandScript renames the Start menu and desktop shortcuts
// that point at exe, and relabels the per-user uninstall entry whose icon is
// exe. Shortcuts or entries pointing elsewhere are left alone.
func windowsInstallRebrandScript(exe, version string) string {
	q := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "''") + "'" }
	return strings.Join([]string{
		"$ErrorActionPreference = 'Stop'",
		"$exe = " + q(exe),
		"$shell = New-Object -ComObject WScript.Shell",
		"foreach ($dir in @([Environment]::GetFolderPath('Programs'), [Environment]::GetFolderPath('Desktop'))) {",
		"  $old = Join-Path $dir " + q(legacyShortcutName),
		"  $new = Join-Path $dir " + q(currentShortcutBaseName),
		"  if ((Test-Path -LiteralPath $old) -and -not (Test-Path -LiteralPath $new) -and ($shell.CreateShortcut($old).TargetPath -ieq $exe)) {",
		"    $link = $shell.CreateShortcut($new)",
		"    $link.TargetPath = $exe",
		"    $link.WorkingDirectory = Split-Path -Parent $exe",
		"    $link.IconLocation = \"$exe,0\"",
		"    $link.Save()",
		"    Remove-Item -LiteralPath $old",
		"  }",
		"}",
		"$key = " + q(`HKCU:\`+legacyUninstallKey),
		"if ((Test-Path -LiteralPath $key) -and ((Get-ItemProperty -LiteralPath $key).DisplayIcon -ieq $exe)) {",
		"  Set-ItemProperty -LiteralPath $key -Name DisplayName -Value " + q(brand.DisplayName),
		"  Set-ItemProperty -LiteralPath $key -Name Publisher -Value " + q(brand.Publisher),
		"  Set-ItemProperty -LiteralPath $key -Name DisplayVersion -Value " + q(version),
		"}",
	}, "\n")
}
