package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func writeSmallLegacyBase(t *testing.T, path string, extra ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	statements := append([]string{
		// The SQLite releases ran every base in WAL mode.
		`PRAGMA journal_mode = WAL`,
		`CREATE TABLE employees (id TEXT PRIMARY KEY, first_name TEXT NOT NULL, last_name TEXT NOT NULL,
			search_last_name TEXT NOT NULL, cin TEXT NOT NULL, cnss TEXT NOT NULL, rib TEXT NOT NULL,
			days_worked INTEGER NOT NULL, dependants INTEGER NOT NULL, gross_centimes INTEGER NOT NULL,
			exempt_centimes INTEGER NOT NULL, advance_centimes INTEGER NOT NULL) STRICT`,
		`CREATE TABLE payroll_periods (period TEXT PRIMARY KEY, status TEXT NOT NULL DEFAULT 'draft') STRICT`,
		`CREATE TABLE payroll_entries (period TEXT NOT NULL, employee_id TEXT NOT NULL, days_worked INTEGER NOT NULL,
			dependants INTEGER NOT NULL, gross_centimes INTEGER NOT NULL, exempt_centimes INTEGER NOT NULL,
			advance_centimes INTEGER NOT NULL, PRIMARY KEY(period, employee_id)) STRICT`,
		`INSERT INTO employees VALUES ('EMP-001', 'Amine', 'Alaoui', 'ALAOUI', 'AB123456', '168764720',
			'011780000012345678901296', 26, 1, 812345, 0, 0)`,
		`INSERT INTO payroll_periods (period) VALUES ('2026-10')`,
		`INSERT INTO payroll_entries VALUES ('2026-10', 'EMP-001', 26, 1, 812345, 0, 0)`,
	}, extra...)
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStartupMigratesLegacySQLiteOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	appDir := t.TempDir()
	legacy := filepath.Join(appDir, legacyDatabaseName)
	writeSmallLegacyBase(t, legacy)
	database, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	app := &App{appCore: &appCore{ctx: ctx, store: database}}
	if err := app.migrateLegacyDatabase(ctx, database, appDir); err != nil {
		t.Fatalf("migration: %v", err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("legacy file still in place after migration: %v", err)
	}
	if _, err := os.Stat(legacy + ".migrated"); err != nil {
		t.Fatalf("migrated file missing: %v", err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(legacy + suffix); err == nil {
			t.Fatalf("read-only import left %s behind", legacyDatabaseName+suffix)
		}
	}
	copies, _ := filepath.Glob(legacy + ".pre-postgres-*")
	if len(copies) != 1 {
		t.Fatalf("pre-migration copies = %v", copies)
	}
	page, err := database.ListPeriodEmployees(ctx, "2026-10", "", "", 10)
	if err != nil || len(page.Items) != 1 || page.Items[0].GrossCentimes != 812345 {
		t.Fatalf("migrated payroll = %+v / %v", page.Items, err)
	}
	status, err := (&App{appCore: &appCore{ctx: ctx, store: database, migrationInfoPath: app.migrationInfoPath}}).databaseStatus()
	if err != nil || status.Migration == nil || status.Migration.Rows != 3 {
		t.Fatalf("status = %+v / %v", status, err)
	}

	// A SQLite file reappearing later is never imported over live data.
	writeSmallLegacyBase(t, legacy)
	second := &App{appCore: &appCore{ctx: ctx, store: database}}
	if err := second.migrateLegacyDatabase(ctx, database, appDir); err != nil {
		t.Fatal(err)
	}
	if second.legacyDatabasePath != legacy {
		t.Fatalf("leftover legacy file not reported: %q", second.legacyDatabasePath)
	}
	if _, err := os.Stat(legacy); err != nil {
		t.Fatalf("leftover legacy file touched: %v", err)
	}
}

func TestStartupMigrationFailureLeavesSQLiteUntouched(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	appDir := t.TempDir()
	legacy := filepath.Join(appDir, legacyDatabaseName)
	// An entry for an unknown employee violates PostgreSQL's foreign key.
	writeSmallLegacyBase(t, legacy, `INSERT INTO payroll_entries VALUES ('2026-10', 'FANTOME', 26, 0, 1, 0, 0)`)
	before, err := os.ReadFile(legacy)
	if err != nil {
		t.Fatal(err)
	}
	database, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	app := &App{appCore: &appCore{ctx: ctx, store: database}}
	err = app.migrateLegacyDatabase(ctx, database, appDir)
	if err == nil || !strings.Contains(err.Error(), "n'a pas été modifié") {
		t.Fatalf("migration error = %v", err)
	}
	after, err := os.ReadFile(legacy)
	if err != nil || string(after) != string(before) {
		t.Fatalf("legacy file changed by a failed migration (%v)", err)
	}
	if has, err := database.HasData(ctx); err != nil || has {
		t.Fatalf("failed migration left data: %v / %v", has, err)
	}
}
