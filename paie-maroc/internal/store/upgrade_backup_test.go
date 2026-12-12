package store_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestBackupBeforeUpgradeSkipsEmptyDatabase(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "avant"+store.BackupExtension)
	written, err := store.BackupBeforeUpgrade(context.Background(), pgtest.DSN(t), path)
	if err != nil || written {
		t.Fatalf("empty database: written=%v err=%v", written, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("no file expected, stat err = %v", err)
	}
}

// An older schema lacks tables a newer release adds: the pre-upgrade backup
// must still succeed, without migrating anything, and restore cleanly.
func TestBackupBeforeUpgradeToleratesOlderSchema(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dsn := pgtest.DSN(t)
	source, err := store.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := source.LoadDemoData(ctx, 5, []string{"2026-10"}); err != nil {
		t.Fatal(err)
	}
	_ = source.Close()

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `DROP TABLE navette_entries`); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), "avant"+store.BackupExtension)
	written, err := store.BackupBeforeUpgrade(ctx, dsn, path)
	if err != nil || !written {
		t.Fatalf("written=%v err=%v", written, err)
	}
	var recreated bool
	if err := conn.QueryRow(ctx, `SELECT to_regclass('navette_entries') IS NOT NULL`).Scan(&recreated); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close(ctx)
	if recreated {
		t.Fatal("the backup must not migrate the schema")
	}
	info, err := store.InspectBackup(ctx, path)
	if err != nil || info.Employees != 5 || info.LastMonth != "2026-10" {
		t.Fatalf("inspect = %+v / %v", info, err)
	}
	target := openStore(t)
	if _, err := target.Restore(ctx, path); err != nil {
		t.Fatalf("restore: %v", err)
	}
}
