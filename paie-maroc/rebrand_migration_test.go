package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver"
)

func legacyWindowsCluster(t *testing.T, programData string) string {
	t.Helper()
	old := filepath.Join(programData, "PaieMaroc", "postgres")
	for name, content := range map[string]string{
		"pgdata/PG_VERSION":               "17\n",
		"pgdata/base/1/16384":             "payroll",
		"credentials.json":                `{"user":"paiemaroc"}`,
		"postgres-17.12.0/bin/pg_ctl.exe": "",
		"postgres-17.12.0/bin/pg_ctl":     "",
	} {
		path := filepath.Join(old, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return old
}

func TestWindowsClusterMigratesWithOneElevatedScript(t *testing.T) {
	programData := t.TempDir()
	old := legacyWindowsCluster(t, programData)
	current := filepath.Join(programData, "RadexPaieRH", "postgres")
	calls := 0
	place := windowsClusterPlace(context.Background(), programData, false, func(_ context.Context, script string) error {
		calls++
		for _, want := range []string{"$oldSvc = 'PaieMarocDB'", "$newSvc = 'RadexPaieRHDB'", "Move-Item"} {
			if !strings.Contains(script, want) {
				t.Errorf("script lacks %q", want)
			}
		}
		// What the elevated script does on success.
		if err := os.MkdirAll(filepath.Dir(current), 0o700); err != nil {
			return err
		}
		return os.Rename(old, current)
	})
	if calls != 1 || place.Root != current || place.Service != "" {
		t.Fatalf("place = %+v, calls = %d", place, calls)
	}
	// Next start: nothing to do.
	again := windowsClusterPlace(context.Background(), programData, false, func(context.Context, string) error {
		t.Fatal("no second elevation expected")
		return nil
	})
	if again.Root != current {
		t.Fatalf("again = %+v", again)
	}
}

func TestWindowsClusterKeepsLegacyWhenElevationDeclinedOrFailed(t *testing.T) {
	for name, elevate := range map[string]func(context.Context, string) error{
		"declined": func(context.Context, string) error {
			return errors.New("L'opération a été annulée par l'utilisateur")
		},
		"rolled back": func(context.Context, string) error { return nil }, // exit 0 but nothing moved
	} {
		t.Run(name, func(t *testing.T) {
			programData := t.TempDir()
			old := legacyWindowsCluster(t, programData)
			place := windowsClusterPlace(context.Background(), programData, false, elevate)
			if place.Root != old || place.Service != pgserver.LegacyServiceName || place.Note == "" {
				t.Fatalf("place = %+v", place)
			}
			if _, err := os.Stat(filepath.Join(programData, "RadexPaieRH", "postgres", "pgdata")); !os.IsNotExist(err) {
				t.Fatal("a new cluster folder must not appear next to the legacy one")
			}
		})
	}
}

func TestWindowsClusterWaitsForHealthyUpdate(t *testing.T) {
	programData := t.TempDir()
	old := legacyWindowsCluster(t, programData)
	place := windowsClusterPlace(context.Background(), programData, true, func(context.Context, string) error {
		t.Fatal("no elevation while the update can still roll back")
		return nil
	})
	if place.Root != old || place.Service != pgserver.LegacyServiceName {
		t.Fatalf("place = %+v", place)
	}
}

func TestWindowsFreshInstallUsesNewRoot(t *testing.T) {
	programData := t.TempDir()
	place := windowsClusterPlace(context.Background(), programData, false, func(context.Context, string) error {
		t.Fatal("nothing to migrate")
		return nil
	})
	if place.Root != filepath.Join(programData, "RadexPaieRH", "postgres") || place.Service != "" {
		t.Fatalf("place = %+v", place)
	}
}
