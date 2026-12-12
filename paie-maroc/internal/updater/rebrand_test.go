package updater

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// writeRadexBundle is the renamed application: new executable name, same
// payload root (BundleRootName) so pre-rename clients accept it.
func writeRadexBundle(t *testing.T, app, content string) {
	t.Helper()
	writeBundle(t, app, content)
	macos := filepath.Join(app, "Contents", "MacOS")
	if err := os.Rename(filepath.Join(macos, "PaieMaroc"), filepath.Join(macos, "RadexPaieRH")); err != nil {
		t.Fatal(err)
	}
}

func TestPreRenameMacInstallReceivesRenamedAppThenRenamesBundle(t *testing.T) {
	apps := t.TempDir()
	app := filepath.Join(apps, "PaieMaroc.app")
	writeBundle(t, app, "0.4.3")
	var oldTar bytes.Buffer
	if err := WriteTree(app, BundleRootName, &oldTar); err != nil {
		t.Fatal(err)
	}
	next := filepath.Join(t.TempDir(), "Radex Paie & RH.app")
	writeRadexBundle(t, next, "0.5.0")
	var newTar bytes.Buffer
	if err := WriteTree(next, BundleRootName, &newTar); err != nil {
		t.Fatal(err)
	}

	// The 0.4.3 client (layout at PaieMaroc.app) downloads and swaps.
	h := newHarness(t, Layout{Mode: ModeSwap, PlatformKey: PlatformMac, Kind: KindAppTar, Target: app})
	h.publish("0.5.0", PlatformMac, KindAppTar, newTar.Bytes(), oldTar.Bytes())
	if st := h.service("0.4.3").Check(context.Background()); st.State != "ready" {
		t.Fatalf("%+v", st)
	}
	if err := h.service("0.4.3").RestartNow(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(app, "Contents", "MacOS", "RadexPaieRH")); err != nil {
		t.Fatal("renamed application not swapped in at the old path")
	}

	// 0.5.0 starts from PaieMaroc.app: no rename until it is healthy.
	swapper := h.swapper("0.5.0")
	if launched, err := swapper.Bootstrap(); err != nil || launched {
		t.Fatalf("bootstrap = %v, %v", launched, err)
	}
	if err := swapper.RenameLegacyBundle(); !errors.Is(err, ErrNoRename) {
		t.Fatalf("renamed before healthy: %v", err)
	}
	if err := MarkHealthy(h.stateDir, "0.5.0"); err != nil {
		t.Fatal(err)
	}
	h.launched = nil
	if err := swapper.RenameLegacyBundle(); err != nil {
		t.Fatal(err)
	}
	renamed := filepath.Join(apps, "Radex Paie & RH.app")
	if got, _ := HashTree(renamed, BundleRootName); got != hexSum(newTar.Bytes()) {
		t.Fatal("renamed bundle differs")
	}
	if old, _ := HashTree(renamed+".old", BundleRootName); old != hexSum(oldTar.Bytes()) {
		t.Fatal("previous version must follow the rename")
	}
	if _, err := os.Lstat(app); !os.IsNotExist(err) {
		t.Fatal("legacy bundle still present")
	}
	if len(h.launched) != 1 || h.launched[0] != renamed {
		t.Fatalf("launched %v", h.launched)
	}

	// The renamed install keeps updating with payloads rooted at PaieMaroc.app.
	next2 := filepath.Join(t.TempDir(), "Radex Paie & RH.app")
	writeRadexBundle(t, next2, "0.5.1")
	var tar2 bytes.Buffer
	WriteTree(next2, BundleRootName, &tar2)
	h2 := newHarness(t, Layout{Mode: ModeSwap, PlatformKey: PlatformMac, Kind: KindAppTar, Target: renamed})
	h2.publish("0.5.1", PlatformMac, KindAppTar, tar2.Bytes(), newTar.Bytes())
	if st := h2.service("0.5.0").Check(context.Background()); st.State != "ready" {
		t.Fatalf("%+v", st)
	}
	if err := h2.service("0.5.0").RestartNow(); err != nil {
		t.Fatal(err)
	}
	if got, _ := HashTree(renamed, BundleRootName); got != hexSum(tar2.Bytes()) {
		t.Fatal("renamed bundle not updated")
	}
}

func TestBundleRenameSkipsOrRestores(t *testing.T) {
	setup := func(t *testing.T) (*harness, string) {
		apps := t.TempDir()
		app := filepath.Join(apps, "PaieMaroc.app")
		writeRadexBundle(t, app, "0.5.0")
		return newHarness(t, Layout{Mode: ModeSwap, PlatformKey: PlatformMac, Kind: KindAppTar, Target: app}), app
	}
	t.Run("destination taken", func(t *testing.T) {
		h, app := setup(t)
		writeBundle(t, filepath.Join(filepath.Dir(app), "Radex Paie & RH.app"), "fresh")
		if err := h.swapper("0.5.0").RenameLegacyBundle(); !errors.Is(err, ErrNoRename) {
			t.Fatal(err)
		}
	})
	t.Run("update staged", func(t *testing.T) {
		h, app := setup(t)
		os.MkdirAll(app+".new", 0o755)
		if err := h.swapper("0.5.0").RenameLegacyBundle(); !errors.Is(err, ErrNoRename) {
			t.Fatal(err)
		}
	})
	t.Run("not a legacy name", func(t *testing.T) {
		h, _ := setup(t)
		h.layout.Target = filepath.Join(t.TempDir(), "Radex Paie & RH.app")
		if err := h.swapper("0.5.0").RenameLegacyBundle(); !errors.Is(err, ErrNoRename) {
			t.Fatal(err)
		}
	})
	t.Run("launch fails", func(t *testing.T) {
		h, app := setup(t)
		swapper := h.swapper("0.5.0")
		swapper.System.Launch = func(string) error { return errors.New("open a échoué") }
		if err := swapper.RenameLegacyBundle(); err == nil {
			t.Fatal("error expected")
		}
		if _, err := os.Stat(app); err != nil {
			t.Fatal("legacy bundle must be restored after a failed launch")
		}
	})
}
