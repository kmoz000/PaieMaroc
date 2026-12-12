package appdata

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater"
)

var fixedNow = func() time.Time { return time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC) }

// legacyInstall builds a pre-rename data folder with a cluster and the files
// the application keeps next to it.
func legacyInstall(t *testing.T, config string) string {
	t.Helper()
	legacy := filepath.Join(config, "PaieMaroc")
	files := map[string]string{
		"printing.json":                    `{"printer":"x"}`,
		"signature-templates.json":         `[{"id":1}]`,
		"relay/identity.json":              `{"kid":"abc"}`,
		"updates/state.json":               `{}`,
		"postgres/credentials.json":        `{"user":"paiemaroc","password":"s3cret"}`,
		"postgres/pgdata/PG_VERSION":       "17\n",
		"postgres/pgdata/base/1/16384":     strings.Repeat("payroll", 1000),
		"postgres/postgres-17.12.0/bin/pg": "binary",
	}
	for name, content := range files {
		path := filepath.Join(legacy, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return legacy
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestFreshInstallUsesNewFolder(t *testing.T) {
	config := t.TempDir()
	result, err := Resolve(Options{ConfigDir: config, Migrate: true})
	if err != nil || result.Dir != filepath.Join(config, "RadexPaieRH") || result.Legacy || result.Migrated {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if exists(result.Dir) {
		t.Fatal("Resolve must not create the folder")
	}
}

func TestMigrationRenamesLegacyFolderAfterStoppingCluster(t *testing.T) {
	config := t.TempDir()
	legacy := legacyInstall(t, config)
	var stopped string
	result, err := Resolve(Options{ConfigDir: config, Version: "0.5.0", Migrate: true, Now: fixedNow,
		StopCluster: func(root string) error {
			stopped = root
			if !exists(filepath.Join(root, "pgdata", "PG_VERSION")) {
				t.Error("cluster stopped after the move")
			}
			return nil
		}})
	if err != nil || !result.Migrated || result.Method != "rename" || result.Legacy {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if stopped != filepath.Join(legacy, "postgres") {
		t.Fatalf("stopped %q", stopped)
	}
	if exists(legacy) {
		t.Fatal("legacy folder still present after rename")
	}
	for _, name := range []string{"printing.json", "signature-templates.json", "relay/identity.json", "updates/state.json", "postgres/credentials.json", "postgres/pgdata/base/1/16384"} {
		if !exists(filepath.Join(result.Dir, filepath.FromSlash(name))) {
			t.Errorf("%s missing after migration", name)
		}
	}
	var marker Marker
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(result.Dir, MarkerName))), &marker); err != nil || marker.Method != "rename" || marker.From != legacy {
		t.Fatalf("marker %+v, %v", marker, err)
	}
	// Second start: nothing left to do.
	again, err := Resolve(Options{ConfigDir: config, Version: "0.5.0", Migrate: true, StopCluster: func(string) error {
		t.Error("cluster stopped again")
		return nil
	}})
	if err != nil || again.Migrated || again.Legacy || again.Dir != result.Dir {
		t.Fatalf("second resolve = %+v, %v", again, err)
	}
}

func TestMigrationFallsBackToVerifiedCopy(t *testing.T) {
	config := t.TempDir()
	legacy := legacyInstall(t, config)
	defer func(original func(string, string) error) { renameDir = original }(renameDir)
	renameDir = func(string, string) error { return errors.New("dossier utilisé") }

	result, err := Resolve(Options{ConfigDir: config, Migrate: true, Now: fixedNow})
	if err != nil || !result.Migrated || result.Method != "copy" {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if got := readFile(t, filepath.Join(result.Dir, "postgres", "pgdata", "base", "1", "16384")); got != strings.Repeat("payroll", 1000) {
		t.Fatal("cluster file differs after copy")
	}
	setAside := legacy + ".migre-20261212-100000"
	if !exists(filepath.Join(setAside, "postgres", "pgdata", "PG_VERSION")) {
		t.Fatal("legacy folder must be kept, set aside, after a copy")
	}
	if exists(legacy) || exists(result.Dir+".partial") {
		t.Fatal("legacy name or staging folder left behind")
	}
}

func TestCopyWhoseOriginalCannotBeSetAsideKeepsItAndUsesNewFolder(t *testing.T) {
	config := t.TempDir()
	legacy := legacyInstall(t, config)
	defer func(a, b func(string, string) error) { renameDir, renameAside = a, b }(renameDir, renameAside)
	renameDir = func(string, string) error { return errors.New("verrouillé") }
	renameAside = func(string, string) error { return errors.New("verrouillé") }

	result, err := Resolve(Options{ConfigDir: config, Migrate: true})
	if err != nil || !result.Migrated || result.Method != "copy" {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if !HasCluster(legacy) || !HasCluster(result.Dir) {
		t.Fatal("both copies must hold the cluster")
	}
	again, _ := Resolve(Options{ConfigDir: config, Migrate: true, StopCluster: func(string) error {
		t.Error("no second migration expected")
		return nil
	}})
	if again.Dir != result.Dir || again.Legacy {
		t.Fatalf("new folder must win once it holds the cluster: %+v", again)
	}
}

func TestFailedCopyKeepsLegacyFolderInPlace(t *testing.T) {
	config := t.TempDir()
	legacy := legacyInstall(t, config)
	defer func(a func(string, string) error, c func(string, string) error) { renameDir, copyTree = a, c }(renameDir, copyTree)
	renameDir = func(string, string) error { return errors.New("dossier utilisé") }
	copyTree = func(src, dst string) error {
		if err := CopyTree(src, dst); err != nil {
			return err
		}
		// Simulate a disk returning different bytes.
		return os.WriteFile(filepath.Join(dst, "postgres", "pgdata", "base", "1", "16384"), []byte("corrompu"), 0o600)
	}
	result, err := Resolve(Options{ConfigDir: config, Migrate: true})
	if err != nil || !result.Legacy || result.Dir != legacy || result.Migrated {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if !strings.Contains(result.Reason, "copie") {
		t.Fatalf("reason %q", result.Reason)
	}
	current := filepath.Join(config, "RadexPaieRH")
	if exists(current) || exists(current+".partial") {
		t.Fatal("a failed copy must leave no new folder behind")
	}
	if readFile(t, filepath.Join(legacy, "postgres", "pgdata", "base", "1", "16384")) != strings.Repeat("payroll", 1000) {
		t.Fatal("legacy data changed")
	}
}

func TestStopFailureKeepsLegacyFolderInPlace(t *testing.T) {
	config := t.TempDir()
	legacy := legacyInstall(t, config)
	result, err := Resolve(Options{ConfigDir: config, Migrate: true, StopCluster: func(string) error {
		return errors.New("postgres répond encore")
	}})
	if err != nil || !result.Legacy || result.Dir != legacy || !HasCluster(legacy) {
		t.Fatalf("result = %+v, %v", result, err)
	}
}

func TestUnhealthyUpdateKeepsLegacyFolderUntilProvenHealthy(t *testing.T) {
	config := t.TempDir()
	legacy := legacyInstall(t, config)
	state := updater.State{Applied: &updater.Applied{Version: "0.5.0", FromVersion: "0.4.3"}}
	if err := updater.SaveState(filepath.Join(legacy, "updates"), state); err != nil {
		t.Fatal(err)
	}
	result, _ := Resolve(Options{ConfigDir: config, Version: "0.5.0", Migrate: true})
	if !result.Legacy || result.Dir != legacy {
		t.Fatalf("must stay on the legacy folder while the update can roll back: %+v", result)
	}
	if err := updater.MarkHealthy(filepath.Join(legacy, "updates"), "0.5.0"); err != nil {
		t.Fatal(err)
	}
	result, _ = Resolve(Options{ConfigDir: config, Version: "0.5.0", Migrate: true})
	if !result.Migrated || result.Legacy {
		t.Fatalf("healthy update must migrate: %+v", result)
	}
	migrated, err := updater.LoadState(filepath.Join(result.Dir, "updates"))
	if err != nil || migrated.Applied == nil || !migrated.Applied.Healthy {
		t.Fatalf("update state must move with the folder: %+v, %v", migrated, err)
	}
}

func TestDevelopmentBuildNeverMigrates(t *testing.T) {
	config := t.TempDir()
	legacy := legacyInstall(t, config)
	result, _ := Resolve(Options{ConfigDir: config, Migrate: false})
	if !result.Legacy || result.Dir != legacy || exists(filepath.Join(config, "RadexPaieRH")) {
		t.Fatalf("result = %+v", result)
	}
}

func TestEmptyNewFolderNeverShadowsLegacyCluster(t *testing.T) {
	config := t.TempDir()
	legacy := legacyInstall(t, config)
	current := filepath.Join(config, "RadexPaieRH")
	if err := os.MkdirAll(filepath.Join(current, "updates"), 0o700); err != nil {
		t.Fatal(err)
	}
	// Read-only resolution: legacy in place.
	result, _ := Resolve(Options{ConfigDir: config})
	if !result.Legacy || result.Dir != legacy {
		t.Fatalf("read-only result = %+v", result)
	}
	result, _ = Resolve(Options{ConfigDir: config, Migrate: true, Now: fixedNow})
	if !result.Migrated || !HasCluster(result.Dir) {
		t.Fatalf("result = %+v", result)
	}
	if !exists(filepath.Join(current+".vide-20261212-100000", "updates")) {
		t.Fatal("the empty new folder must be set aside, not deleted")
	}
}

func TestBothFoldersWithoutClusterPreferNew(t *testing.T) {
	// Windows: the cluster lives in ProgramData, the user folders hold only settings.
	config := t.TempDir()
	for _, dir := range []string{"PaieMaroc", "RadexPaieRH"} {
		if err := os.MkdirAll(filepath.Join(config, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	result, _ := Resolve(Options{ConfigDir: config, Migrate: true})
	if result.Dir != filepath.Join(config, "RadexPaieRH") || result.Legacy || result.Migrated {
		t.Fatalf("result = %+v", result)
	}
}
