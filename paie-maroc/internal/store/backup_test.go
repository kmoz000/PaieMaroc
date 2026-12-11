package store_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestBackupInspectRestore(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ctx := context.Background()
	livePath := filepath.Join(dir, "paie-maroc.db")
	live, err := store.Open(livePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := live.LoadDemoData(ctx, 10, []string{"2026-09", "2026-10"}); err != nil {
		t.Fatal(err)
	}
	backupPath := filepath.Join(dir, "sauvegarde.db")
	if err := live.Backup(ctx, backupPath); err != nil {
		t.Fatalf("Backup: %v", err)
	}
	info, err := store.InspectBackup(ctx, backupPath)
	if err != nil || info.Employees != 10 || info.Periods != 2 || info.LastMonth != "2026-10" {
		t.Fatalf("inspect = %+v / %v", info, err)
	}
	if err := live.Close(); err != nil {
		t.Fatal(err)
	}
	// Replace the live base by an empty one, then restore the backup.
	if err := os.Remove(livePath); err != nil {
		t.Fatal(err)
	}
	empty, err := store.Open(livePath)
	if err != nil {
		t.Fatal(err)
	}
	empty.Close()
	safety, err := store.RestoreFile(ctx, backupPath, livePath)
	if err != nil {
		t.Fatalf("RestoreFile: %v", err)
	}
	if _, err := os.Stat(safety); err != nil {
		t.Fatalf("safety copy missing: %v", err)
	}
	reopened, err := store.Open(livePath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	page, err := reopened.List(ctx, "", "", 50)
	if err != nil || len(page.Items) != 10 {
		t.Fatalf("restored employees = %d / %v", len(page.Items), err)
	}
	junk := filepath.Join(dir, "junk.db")
	_ = os.WriteFile(junk, []byte("not sqlite"), 0o600)
	if _, err := store.InspectBackup(ctx, junk); err == nil {
		t.Fatal("junk file accepted as backup")
	}
}
