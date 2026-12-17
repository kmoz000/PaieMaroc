package main

import (
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater"
)

func TestPackagedFromResult(t *testing.T) {
	for code, want := range map[uintptr]bool{
		errorSuccess:            true,
		errorInsufficientBuffer: true, // packaged, zero-length buffer
		appModelErrorNoPackage:  false,
		87:                      false, // ERROR_INVALID_PARAMETER
	} {
		if got := packagedFromResult(code); got != want {
			t.Errorf("packagedFromResult(%d) = %v, want %v", code, got, want)
		}
	}
}

func TestMSIXInstallationIsManagedByWindows(t *testing.T) {
	detected := 0
	detect := func() updater.Layout {
		detected++
		return updater.Layout{Mode: updater.ModeSwap, PlatformKey: updater.PlatformWindows, Kind: updater.KindExe, Target: `C:\PaieMaroc.exe`}
	}
	layout := resolveLayout(func() bool { return true }, updater.PlatformWindows, detect)
	if layout.Mode != updater.ModeManaged || layout.Target != "" || detected != 0 {
		t.Fatalf("packaged layout = %+v (detect called %d times)", layout, detected)
	}
	if layout := resolveLayout(func() bool { return false }, updater.PlatformWindows, detect); layout.Mode != updater.ModeSwap {
		t.Fatalf("unpackaged layout = %+v", layout)
	}

	// Under MSIX the service may check for a version (so the user can ask
	// App Installer to update) but never stages a swap, and explains that
	// Windows installs updates.
	svc := updater.NewService(updater.Config{
		Version: "1.2.3", Layout: updater.ManagedLayout(updater.PlatformWindows), StateDir: t.TempDir(),
		BaseURL: "http://127.0.0.1:1/", PublicKey: updater.PublicKey,
	})
	status := svc.Status()
	if !status.Enabled || status.Mode != updater.ModeManaged || status.Reason != updater.ManagedReason || status.CurrentVersion != "1.2.3" {
		t.Fatalf("managed status = %+v", status)
	}
	// Unreachable server: an error, never a download.
	if checked := svc.Check(t.Context()); checked.State != "error" || checked.Mode != updater.ModeManaged {
		t.Fatalf("managed check = %+v", checked)
	}
	if err := svc.RestartNow(); err == nil {
		t.Fatal("managed install must never swap")
	}
}

func TestStorePackageIsNeverPointedAtDirectDownload(t *testing.T) {
	for name, want := range map[string]bool{
		"radex.ma.RadexPaieRH_ge6at3h6g629r": true,
		"Radex.Ma.RadexPaieRH_x":             true,
		"Radex.PaieRH_abc123":                false, // direct-download MSIX
		"":                                   false,
		"radex.ma.RadexPaieRH":               false, // not a family name
	} {
		if got := isStorePackage(name); got != want {
			t.Errorf("isStorePackage(%q) = %v, want %v", name, got, want)
		}
	}
	svc := updater.NewService(updater.Config{
		Version: "1.2.3", Layout: updater.StoreLayout(updater.PlatformWindows), StateDir: t.TempDir(),
		BaseURL: "http://127.0.0.1:1/", PublicKey: updater.PublicKey,
	})
	if st := svc.Check(t.Context()); st.Enabled || !st.Store || st.Mode != updater.ModeManaged || st.Reason != updater.StoreReason {
		t.Fatalf("store status = %+v", st)
	}
}
