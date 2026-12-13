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
		"pg-credentials.json":             `{"user":"paiemaroc","password":"p","port":54329}`,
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

// windowsRunner answers sc.exe queries (no service) and records every call:
// a normal start must never run an elevated PowerShell.
func windowsRunner(calls *[]string) func(ctx context.Context, name string, args ...string) (string, error) {
	return func(_ context.Context, name string, args ...string) (string, error) {
		*calls = append(*calls, name+" "+strings.Join(args, " "))
		if name == "sc.exe" {
			return "", errors.New("exit status 1060")
		}
		return "", nil
	}
}

// The pre-rename machine-wide cluster moves into this account's profile
// (%LOCALAPPDATA%), without any UAC prompt; the old folder is renamed only
// once the copy has opened.
func TestWindowsClusterMovesIntoProfileWithoutElevation(t *testing.T) {
	base := t.TempDir()
	programData, localAppData := filepath.Join(base, "ProgramData"), filepath.Join(base, "Local")
	old := legacyWindowsCluster(t, programData)
	var calls []string
	place := windowsClusterPlace(context.Background(), localAppData, programData, false, windowsRunner(&calls), func(int) bool { return false })
	want := filepath.Join(localAppData, "RadexPaieRH", "postgres")
	if place.Root != want || place.InPlace || place.Fallback == nil || place.Fallback.Root != old || place.Notice == nil {
		t.Fatalf("place = %+v", place)
	}
	if place.Fallback.Notice == nil || place.Fallback.Notice.Kind != pgserver.NoticeFailed {
		t.Fatalf("fallback notice = %+v", place.Fallback.Notice)
	}
	for _, call := range calls {
		if strings.HasPrefix(call, "powershell") {
			t.Fatalf("elevated call during a normal start: %s", call)
		}
	}
	if !appdataClusterExists(old) {
		t.Fatal("source moved before the copy opened")
	}
	if err := place.finalize(); err != nil {
		t.Fatal(err)
	}
	if appdataClusterExists(old) {
		t.Fatal("source not retired after the copy opened")
	}
	if matches, _ := filepath.Glob(old + ".migre-*"); len(matches) != 1 {
		t.Fatalf("renamed source = %v", matches)
	}
}

func TestWindowsFreshInstallUsesProfile(t *testing.T) {
	base := t.TempDir()
	var calls []string
	place := windowsClusterPlace(context.Background(), filepath.Join(base, "Local"), filepath.Join(base, "ProgramData"), false, windowsRunner(&calls), func(int) bool { return false })
	if place.Root != filepath.Join(base, "Local", "RadexPaieRH", "postgres") || place.InPlace || place.Notice != nil {
		t.Fatalf("place = %+v", place)
	}
}

// Development builds never move real data.
func TestWindowsDevBuildUsesMachineClusterInPlace(t *testing.T) {
	base := t.TempDir()
	programData := filepath.Join(base, "ProgramData")
	old := legacyWindowsCluster(t, programData)
	var calls []string
	place := windowsClusterPlace(context.Background(), filepath.Join(base, "Local"), programData, true, windowsRunner(&calls), func(int) bool { return false })
	if place.Root != old || !place.InPlace {
		t.Fatalf("place = %+v", place)
	}
}

func appdataClusterExists(root string) bool {
	_, err := os.Stat(filepath.Join(root, "pgdata", "PG_VERSION"))
	return err == nil
}
