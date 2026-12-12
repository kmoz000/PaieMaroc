package updater

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDetectLayout(t *testing.T) {
	root := t.TempDir()
	apps := filepath.Join(root, "Applications")
	bundleExe := filepath.Join(apps, "PaieMaroc.app", "Contents", "MacOS", "PaieMaroc")
	os.MkdirAll(filepath.Dir(bundleExe), 0o755)
	readOnly := filepath.Join(root, "ro")
	roExe := filepath.Join(readOnly, "PaieMaroc.app", "Contents", "MacOS", "PaieMaroc")
	os.MkdirAll(filepath.Dir(roExe), 0o755)
	os.Chmod(readOnly, 0o555)
	t.Cleanup(func() { os.Chmod(readOnly, 0o755) })
	winDir := filepath.Join(root, "Programs", "PaieMaroc")
	os.MkdirAll(winDir, 0o755)

	cases := []struct {
		name, exe, goos, goarch string
		mode                    Mode
		target                  string
	}{
		{"mac writable", bundleExe, "darwin", "arm64", ModeSwap, filepath.Join(apps, "PaieMaroc.app")},
		{"mac translocated", "/private/var/folders/x/AppTranslocation/ABC/d/PaieMaroc.app/Contents/MacOS/PaieMaroc", "darwin", "arm64", ModeNotice, ""},
		{"mac dmg", "/Volumes/PaieMaroc/PaieMaroc.app/Contents/MacOS/PaieMaroc", "darwin", "amd64", ModeNotice, ""},
		{"mac bare binary", filepath.Join(root, "paie-maroc"), "darwin", "arm64", ModeNotice, ""},
		{"windows per-user", filepath.Join(winDir, "PaieMaroc.exe"), "windows", "amd64", ModeSwap, filepath.Join(winDir, "PaieMaroc.exe")},
		{"windows arm64", filepath.Join(winDir, "PaieMaroc.exe"), "windows", "arm64", ModeDisabled, ""},
		{"linux deb", "/usr/bin/paie-maroc", "linux", "amd64", ModeNotice, ""},
	}
	// Directory permission bits are not enforced on Windows.
	if os.Geteuid() != 0 && runtime.GOOS != "windows" {
		cases = append(cases, struct {
			name, exe, goos, goarch string
			mode                    Mode
			target                  string
		}{"mac read-only parent", roExe, "darwin", "arm64", ModeNotice, ""})
	}
	for _, c := range cases {
		layout := DetectLayout(c.exe, c.goos, c.goarch)
		if layout.Mode != c.mode {
			t.Errorf("%s: mode %s (%s), want %s", c.name, layout.Mode, layout.Reason, c.mode)
		}
		if c.mode == ModeSwap && layout.Target != c.target {
			t.Errorf("%s: target %s, want %s", c.name, layout.Target, c.target)
		}
		if c.mode == ModeNotice && layout.Reason == "" {
			t.Errorf("%s: notice without a reason", c.name)
		}
	}
}

// A user who renamed the bundle still receives updates: archives always use
// the canonical root name.
func TestRenamedBundleUpdates(t *testing.T) {
	apps := t.TempDir()
	app := filepath.Join(apps, "PaieMaroc 2.app")
	writeBundle(t, app, "1.0.0")
	var oldTar, newTar bytes.Buffer
	WriteTree(app, BundleRootName, &oldTar)
	nextApp := filepath.Join(t.TempDir(), "PaieMaroc.app")
	writeBundle(t, nextApp, "1.1.0")
	WriteTree(nextApp, BundleRootName, &newTar)

	h := newHarness(t, Layout{Mode: ModeSwap, PlatformKey: PlatformMac, Kind: KindAppTar, Target: app})
	h.publish("1.1.0", PlatformMac, KindAppTar, newTar.Bytes(), oldTar.Bytes())
	if st := h.service("1.0.0").Check(context.Background()); st.State != "ready" {
		t.Fatalf("%+v", st)
	}
	if exit, err := h.swapper("1.0.0").Bootstrap(); !exit || err != nil {
		t.Fatalf("swap: %v %v", exit, err)
	}
	if got, _ := HashTree(app, BundleRootName); got != hexSum(newTar.Bytes()) {
		t.Fatal("renamed bundle not updated")
	}
}

func TestBackgroundChecksStopRetryingABrokenRelease(t *testing.T) {
	install := t.TempDir()
	exe := filepath.Join(install, "PaieMaroc.exe")
	os.WriteFile(exe, fakeExe("1.0.0"), 0o755)
	h := newHarness(t, Layout{Mode: ModeSwap, PlatformKey: PlatformWindows, Kind: KindExe, Target: exe})
	h.publish("1.1.0", PlatformWindows, KindExe, fakeExe("1.1.0"))
	h.server.files["releases/1.1.0/windows-amd64/full.xz"] = []byte("corrompu")
	svc := h.service("1.0.0")
	downloads := func() int {
		n := 0
		for _, r := range h.server.requests {
			if filepath.Base(r.URL.Path) == "full.xz" {
				n++
			}
		}
		return n
	}
	for range MaxBackgroundFailures + 2 {
		if st := svc.checkNow(context.Background(), false); st.State != "error" {
			t.Fatalf("%+v", st)
		}
	}
	if got := downloads(); got != MaxBackgroundFailures {
		t.Fatalf("%d background downloads, want %d", got, MaxBackgroundFailures)
	}
	svc.Check(context.Background()) // manual: tries again
	if got := downloads(); got != MaxBackgroundFailures+1 {
		t.Fatalf("manual check did not retry (%d)", got)
	}
}

func TestDismissRollbackIsPersistent(t *testing.T) {
	h := newHarness(t, Layout{Mode: ModeSwap, PlatformKey: PlatformWindows, Kind: KindExe, Target: filepath.Join(t.TempDir(), "PaieMaroc.exe")})
	SaveState(h.stateDir, State{RolledBack: &RolledBack{From: "1.1.0", To: "1.0.0", BackupPath: "/tmp/b.paiebak"}, SkipVersion: "1.1.0"})
	svc := h.service("1.0.0")
	if svc.Status().RolledBackFrom != "1.1.0" {
		t.Fatal("rollback not reported")
	}
	if err := svc.DismissRollback(); err != nil {
		t.Fatal(err)
	}
	if st := h.service("1.0.0").Status(); st.RolledBackFrom != "" {
		t.Fatalf("notice came back: %+v", st)
	}
	if state, _ := LoadState(h.stateDir); state.SkipVersion != "1.1.0" {
		t.Fatal("skip version lost")
	}
}
