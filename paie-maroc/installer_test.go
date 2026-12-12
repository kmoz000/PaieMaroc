package main

import (
	"os"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/osperm"
)

func TestWindowsUserInstallerUsesPerUserStorage(t *testing.T) {
	t.Parallel()

	project, err := os.ReadFile("build/windows/installer/project.nsi")
	if err != nil {
		t.Fatal(err)
	}
	installer := string(project)
	for _, expected := range []string{
		`!if "${WAILS_INSTALL_SCOPE}" == "user"`,
		`InstallDir "$LOCALAPPDATA\Programs\RadexPaieRH"`,
		`!define UNINST_KEY_NAME "RadexPaieRH"`,
		`!define PRODUCT_EXECUTABLE "RadexPaieRH.exe"`,
		// Same rule name as the application's permission check.
		`!define FIREWALL_RULE "` + osperm.FirewallRuleName + `"`,
		`!define LEGACY_FIREWALL_RULE "` + osperm.LegacyFirewallRuleName + `"`,
		// The pre-rename installation is removed, its data kept.
		`!define LEGACY_UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\PaieMarocPaieMaroc"`,
		`Call RemoveLegacyInstall`,
		`Name "${INFO_PRODUCTNAME}" "Radex Paie && RH"`,
	} {
		if !strings.Contains(installer, expected) {
			t.Fatalf("project.nsi does not contain %q", expected)
		}
	}

	tools, err := os.ReadFile("build/windows/installer/wails_tools.nsh")
	if err != nil {
		t.Fatal(err)
	}
	registry := string(tools)
	for _, expected := range []string{
		`WriteRegStr HKCU "${UNINST_KEY}" "DisplayName"`,
		`WriteRegDWORD HKCU "${UNINST_KEY}" "EstimatedSize"`,
		`DeleteRegKey HKCU "${UNINST_KEY}"`,
	} {
		if !strings.Contains(registry, expected) {
			t.Fatalf("wails_tools.nsh does not contain %q", expected)
		}
	}
}
