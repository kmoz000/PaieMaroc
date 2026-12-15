package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater"
)

// A version change not seen by our updater (MSIX, reinstall) backs the
// database up once, before the store opens it, and leaves a one-time notice.
func TestVersionChangeTakesOnePreUpgradeBackup(t *testing.T) {
	dir := t.TempDir()
	calls := 0
	backup := func(_ context.Context, _ string, path string) (bool, error) {
		calls++
		return true, os.WriteFile(path, []byte("dump"), 0o600)
	}
	now := func() time.Time { return time.Date(2026, 12, 12, 9, 0, calls, 0, time.UTC) }
	ctx := context.Background()
	readNotice := func() *UpgradeBackupNotice {
		t.Setenv("PAIEMAROC_DATA_DIR", dir)
		notice, _ := (&App{appCore: &appCore{}}).GetUpgradeBackupNotice()
		return notice
	}

	if err := versionUpgradeBackup(ctx, dir, updater.DevVersion, "dsn", backup, now); err != nil || calls != 0 {
		t.Fatalf("dev build backed up: %d %v", calls, err)
	}
	if err := versionUpgradeBackup(ctx, dir, "1.4.0", "dsn", backup, now); err != nil || calls != 1 {
		t.Fatalf("first run of a version: %d %v", calls, err)
	}
	notice := readNotice()
	if notice == nil || notice.Version != "1.4.0" {
		t.Fatalf("notice %+v", notice)
	}
	if _, err := os.Stat(notice.Path); err != nil {
		t.Fatal(err)
	}
	if err := (&App{appCore: &appCore{}}).DismissUpgradeBackupNotice(); err != nil || readNotice() != nil {
		t.Fatalf("notice not dismissed: %v", err)
	}
	// Same version again: nothing.
	if err := versionUpgradeBackup(ctx, dir, "1.4.0", "dsn", backup, now); err != nil || calls != 1 {
		t.Fatalf("second start of the same version: %d %v", calls, err)
	}
	// MSIX update to 1.5.0: one backup, notice names the previous version.
	if err := versionUpgradeBackup(ctx, dir, "1.5.0", "dsn", backup, now); err != nil || calls != 2 {
		t.Fatalf("version change: %d %v", calls, err)
	}
	if notice := readNotice(); notice == nil || notice.FromVersion != "1.4.0" {
		t.Fatalf("notice %+v", notice)
	}
	// Our updater already backed up 1.6.0: no second backup, marker updated.
	state := updater.State{Applied: &updater.Applied{Version: "1.6.0", FromVersion: "1.5.0", BackupDone: true, BackupPath: "x"}}
	if err := updater.SaveState(filepath.Join(dir, "updates"), state); err != nil {
		t.Fatal(err)
	}
	if err := versionUpgradeBackup(ctx, dir, "1.6.0", "dsn", backup, now); err != nil || calls != 2 {
		t.Fatalf("double backup after the updater: %d %v", calls, err)
	}
	// Updater install pending its backup: taken once, recorded in its journal.
	state = updater.State{Applied: &updater.Applied{Version: "1.7.0", FromVersion: "1.6.0"}}
	if err := updater.SaveState(filepath.Join(dir, "updates"), state); err != nil {
		t.Fatal(err)
	}
	if err := versionUpgradeBackup(ctx, dir, "1.7.0", "dsn", backup, now); err != nil || calls != 3 {
		t.Fatalf("updater backup: %d %v", calls, err)
	}
	if err := versionUpgradeBackup(ctx, dir, "1.7.0", "dsn", backup, now); err != nil || calls != 3 {
		t.Fatalf("updater backup repeated: %d %v", calls, err)
	}
	// A failed backup leaves the marker alone, so the next start retries.
	failing := func(context.Context, string, string) (bool, error) { calls++; return false, os.ErrPermission }
	if err := versionUpgradeBackup(ctx, dir, "1.8.0", "dsn", failing, now); err == nil {
		t.Fatal("failure not reported")
	}
	if err := versionUpgradeBackup(ctx, dir, "1.8.0", "dsn", backup, now); err != nil || calls != 5 {
		t.Fatalf("retry after failure: %d %v", calls, err)
	}
}
