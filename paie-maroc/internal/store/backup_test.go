package store_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestBackupInspectRestore(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ctx := context.Background()
	source := openStore(t)
	if _, err := source.LoadDemoData(ctx, 10, []string{"2026-09", "2026-10"}); err != nil {
		t.Fatal(err)
	}
	admin, err := source.CreateInitialAdmin(ctx, auth.CreateInput{
		Username: "admin", DisplayName: "Admin", Password: "mot de passe robuste",
	})
	if err != nil {
		t.Fatal(err)
	}
	backupPath := filepath.Join(dir, "sauvegarde"+store.BackupExtension)
	if err := source.Backup(ctx, backupPath); err != nil {
		t.Fatalf("Backup: %v", err)
	}
	info, err := store.InspectBackup(ctx, backupPath)
	if err != nil || info.Employees != 10 || info.Periods != 2 || info.LastMonth != "2026-10" {
		t.Fatalf("inspect = %+v / %v", info, err)
	}

	// Restore into another base that holds different data: it is replaced.
	target := openStore(t)
	if err := target.Upsert(ctx, validEmployee("AUTRE-001", "168764720")); err != nil {
		t.Fatal(err)
	}
	safety, err := target.Restore(ctx, backupPath)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if safetyInfo, err := store.InspectBackup(ctx, safety); err != nil || safetyInfo.Employees != 1 {
		t.Fatalf("safety backup = %+v / %v", safetyInfo, err)
	}
	page, err := target.List(ctx, "", "", 50)
	if err != nil || len(page.Items) != 10 {
		t.Fatalf("restored employees = %d / %v", len(page.Items), err)
	}
	restoredAdmin, err := target.Authenticate(ctx, "admin", "mot de passe robuste")
	if err != nil || restoredAdmin.ID != admin.ID {
		t.Fatalf("restored admin = %+v / %v", restoredAdmin, err)
	}
	// Identity sequences continue after the restored ids.
	created, err := target.CreateUser(ctx, admin.ID, auth.CreateInput{
		Username: "gestion", DisplayName: "Gestion", Password: "mot de passe robuste", Role: auth.RoleManager,
	})
	if err != nil || created.ID <= admin.ID {
		t.Fatalf("user after restore = %+v / %v", created, err)
	}

	junk := filepath.Join(dir, "junk.db")
	_ = os.WriteFile(junk, []byte("not a backup"), 0o600)
	if _, err := store.InspectBackup(ctx, junk); err == nil {
		t.Fatal("junk file accepted as backup")
	}
	if _, err := target.Restore(ctx, junk); err == nil {
		t.Fatal("junk file restored")
	}
	if page, _ := target.List(ctx, "", "", 50); len(page.Items) != 10 {
		t.Fatalf("failed restore touched the data: %d employees", len(page.Items))
	}
}

func TestBackupDetectsTruncatedFile(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openStore(t)
	if _, err := database.LoadDemoData(ctx, 30, []string{"2026-10"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "s"+store.BackupExtension)
	if err := database.Backup(ctx, path); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	truncated := filepath.Join(t.TempDir(), "t"+store.BackupExtension)
	if err := os.WriteFile(truncated, raw[:len(raw)*2/3], 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.InspectBackup(ctx, truncated); err == nil {
		t.Fatal("truncated backup accepted")
	}
	if _, err := database.Restore(ctx, truncated); err == nil {
		t.Fatal("truncated backup restored")
	}
}

func TestRestoreOldSQLiteBackup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "PaieMaroc-sauvegarde.db")
	writeLegacySQLite(t, path)
	info, err := store.InspectBackup(ctx, path)
	if err != nil || info.Employees != 2 || info.Periods != 2 || info.LastMonth != "2026-10" {
		t.Fatalf("inspect old backup = %+v / %v", info, err)
	}
	database := openStore(t)
	if err := database.Upsert(ctx, validEmployee("A-1", "168764720")); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Restore(ctx, path); err != nil {
		t.Fatalf("Restore(old .db): %v", err)
	}
	checkLegacyContent(t, database)
}

// The verification pass (InspectBackup reads rows without decoding values)
// still rejects a damaged row inside an intact gzip stream, and counts as before.
func TestInspectBackupRejectsDamagedRowInValidGzip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openStore(t)
	if _, err := database.LoadDemoData(ctx, 30, []string{"2026-09", "2026-10"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "s"+store.BackupExtension)
	if err := database.Backup(ctx, path); err != nil {
		t.Fatal(err)
	}
	info, err := store.InspectBackup(ctx, path)
	if err != nil || info.Employees != 30 || info.Periods != 2 || info.LastMonth != "2026-10" {
		t.Fatalf("InspectBackup = %+v, %v", info, err)
	}
	compressed, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(plain, []byte("\n"))
	for name, damage := range map[string]func([]byte) []byte{
		"truncated row":  func(line []byte) []byte { return append(line[:len(line)/2:len(line)/2], '\n') },
		"missing column": func(line []byte) []byte { return []byte(`{"t":"employees","r":["E1"]}` + "\n") },
	} {
		var damaged bytes.Buffer
		zipped := gzip.NewWriter(&damaged)
		for i, line := range lines {
			if i == 3 { // a data row (line 0 is the header)
				line = damage(append([]byte{}, line...))
			}
			_, _ = zipped.Write(line)
		}
		_ = zipped.Close()
		target := filepath.Join(t.TempDir(), "d"+store.BackupExtension)
		if err := os.WriteFile(target, damaged.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := store.InspectBackup(ctx, target); err == nil {
			t.Fatalf("%s: damaged backup accepted", name)
		}
	}
}
