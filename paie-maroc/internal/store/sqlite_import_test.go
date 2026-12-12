package store_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

const legacyPassword = "mot de passe robuste"

// writeLegacySQLite builds a base the way the SQLite releases did, with an
// older schema (no employees.profile_json/site_id, no users permissions, no
// device serial/transport) so the importer has to fill newer columns.
func writeLegacySQLite(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hash, err := auth.HashPassword(legacyPassword)
	if err != nil {
		t.Fatal(err)
	}
	statements := []string{
		// The SQLite releases ran every base in WAL mode.
		`PRAGMA journal_mode = WAL`,
		`CREATE TABLE employees (
			id TEXT PRIMARY KEY, first_name TEXT NOT NULL, last_name TEXT NOT NULL,
			search_last_name TEXT NOT NULL, cin TEXT NOT NULL, cnss TEXT NOT NULL, rib TEXT NOT NULL,
			days_worked INTEGER NOT NULL, dependants INTEGER NOT NULL, gross_centimes INTEGER NOT NULL,
			exempt_centimes INTEGER NOT NULL, advance_centimes INTEGER NOT NULL,
			hire_date TEXT NOT NULL DEFAULT '', job_title TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP) STRICT`,
		`CREATE TABLE users (
			id INTEGER PRIMARY KEY, username TEXT NOT NULL UNIQUE COLLATE NOCASE,
			display_name TEXT NOT NULL, role TEXT NOT NULL CHECK(role IN ('admin', 'manager')),
			password_hash TEXT NOT NULL, enabled INTEGER NOT NULL DEFAULT 1 CHECK(enabled IN (0, 1)),
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			last_login_at TEXT) STRICT`,
		`CREATE TABLE payroll_periods (
			period TEXT PRIMARY KEY, status TEXT NOT NULL DEFAULT 'draft' CHECK(status IN ('draft', 'closed')),
			copied_from TEXT, created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP, closed_at TEXT,
			FOREIGN KEY(copied_from) REFERENCES payroll_periods(period) ON DELETE SET NULL) STRICT`,
		`CREATE TABLE payroll_entries (
			period TEXT NOT NULL, employee_id TEXT NOT NULL, days_worked INTEGER NOT NULL,
			dependants INTEGER NOT NULL, gross_centimes INTEGER NOT NULL, exempt_centimes INTEGER NOT NULL,
			advance_centimes INTEGER NOT NULL, updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			variables_json TEXT NOT NULL DEFAULT '{}',
			PRIMARY KEY(period, employee_id)) STRICT`,
		`CREATE TABLE attendance_devices (
			id INTEGER PRIMARY KEY, name TEXT NOT NULL, model TEXT NOT NULL, protocol TEXT NOT NULL,
			host TEXT NOT NULL, port INTEGER NOT NULL, enabled INTEGER NOT NULL DEFAULT 1,
			last_status TEXT NOT NULL DEFAULT 'never', last_checked_at TEXT,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(host, port)) STRICT`,
		`CREATE TABLE employee_leaves (
			id INTEGER PRIMARY KEY AUTOINCREMENT, employee_id TEXT NOT NULL, leave_type TEXT NOT NULL,
			start_date TEXT NOT NULL, end_date TEXT NOT NULL, days REAL NOT NULL,
			status TEXT NOT NULL DEFAULT 'approved', note TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP) STRICT`,
		`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value_json TEXT NOT NULL,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP) STRICT`,
		`CREATE TABLE obsolete_scratch (x TEXT) STRICT`,
		`INSERT INTO employees (id, first_name, last_name, search_last_name, cin, cnss, rib, days_worked,
			dependants, gross_centimes, exempt_centimes, advance_centimes, hire_date, job_title) VALUES
			('EMP-001', 'Amine', 'Alaoui', 'ALAOUI', 'AB123456', '168764721', '011780000012345678901296', 26, 2, 912345, 0, 0, '2020-01-06', 'Comptable'),
			('EMP-002', 'Salma', 'Bennani', 'BENNANI', 'AB654321', '213456785', '022780000098765432109887', 26, 0, 650000, 0, 0, '', '')`,
		`INSERT INTO users (id, username, display_name, role, password_hash) VALUES (7, 'admin', 'Admin', 'admin', '` + hash + `')`,
		`INSERT INTO payroll_periods (period, status, closed_at) VALUES ('2026-09', 'closed', '2026-10-01 08:00:00')`,
		`INSERT INTO payroll_periods (period, status, copied_from) VALUES ('2026-10', 'draft', '2026-09')`,
		`INSERT INTO payroll_entries (period, employee_id, days_worked, dependants, gross_centimes, exempt_centimes, advance_centimes, variables_json) VALUES
			('2026-09', 'EMP-001', 26, 2, 912345, 0, 0, '{}'), ('2026-09', 'EMP-002', 26, 0, 650000, 0, 0, '{}'),
			('2026-10', 'EMP-001', 20, 2, 912345, 0, 15000, '{"overtimeHours25": 4}'), ('2026-10', 'EMP-002', 26, 0, 650000, 0, 0, '{}')`,
		`INSERT INTO attendance_devices (id, name, model, protocol, host, port) VALUES (5, 'Entrée', 'MB10-VL', 'adms', '10.0.0.5', 8088)`,
		`INSERT INTO employee_leaves (id, employee_id, leave_type, start_date, end_date, days) VALUES (3, 'EMP-001', 'conge_paye', '2026-08-03', '2026-08-07', 4.5)`,
		`INSERT INTO app_settings (key, value_json) VALUES ('company', '{"name":"Société Héritée SARL"}')`,
		`INSERT INTO obsolete_scratch VALUES ('ignored')`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("legacy SQLite: %v\n%s", err, statement)
		}
	}
}

// checkLegacyContent verifies a base loaded from writeLegacySQLite.
func checkLegacyContent(t *testing.T, database *store.Store) {
	t.Helper()
	ctx := context.Background()
	page, err := database.ListPeriodEmployees(ctx, "2026-10", "", "", 50)
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("period employees = %d / %v", len(page.Items), err)
	}
	first := page.Items[0]
	if first.ID != "EMP-001" || first.GrossCentimes != 912345 || first.DaysWorked != 20 || first.AdvanceCentimes != 15000 {
		t.Fatalf("payroll entry = %+v", first)
	}
	if first.SiteID != "SITE-01" {
		t.Fatalf("missing site_id column should default to SITE-01, got %q", first.SiteID)
	}
	period, err := database.GetPeriod(ctx, "2026-09")
	if err != nil || period.Status != "closed" {
		t.Fatalf("period 2026-09 = %+v / %v", period, err)
	}
	admin, err := database.Authenticate(ctx, "ADMIN", legacyPassword)
	if err != nil || admin.ID != 7 {
		t.Fatalf("legacy admin = %+v / %v", admin, err)
	}
	user, err := database.CreateUser(ctx, admin.ID, auth.CreateInput{
		Username: "gestion", DisplayName: "Gestion", Password: legacyPassword, Role: auth.RoleManager,
	})
	if err != nil || user.ID != 8 {
		t.Fatalf("new user after import = %+v / %v (sequence not reset?)", user, err)
	}
	leaves, err := database.ListLeaves(ctx, "EMP-001")
	if err != nil || len(leaves) != 1 || leaves[0].ID != 3 || leaves[0].Days != 4.5 {
		t.Fatalf("leaves = %+v / %v", leaves, err)
	}
	settings, err := database.GetCompanySettings(ctx)
	if err != nil || settings.Name != "Société Héritée SARL" {
		t.Fatalf("settings = %+v / %v", settings, err)
	}
	devices, err := database.ListAttendanceDevices(ctx)
	if err != nil || len(devices) != 1 || devices[0].ID != 5 || devices[0].Transport != "lan" {
		t.Fatalf("devices = %+v / %v", devices, err)
	}
}

func TestImportSQLiteCopiesLegacyBase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "paie-maroc.db")
	writeLegacySQLite(t, path)
	database := openStore(t)
	report, err := database.ImportSQLite(ctx, path)
	if err != nil {
		t.Fatalf("ImportSQLite: %v", err)
	}
	want := map[string]int64{"employees": 2, "users": 1, "payroll_periods": 2, "payroll_entries": 4,
		"attendance_devices": 1, "employee_leaves": 1, "app_settings": 1}
	for table, count := range want {
		if report.Tables[table] != count {
			t.Fatalf("report[%s] = %d, want %d (%+v)", table, report.Tables[table], count, report.Tables)
		}
	}
	if report.Rows != 12 {
		t.Fatalf("report rows = %d, want 12", report.Rows)
	}
	checkLegacyContent(t, database)

	// A second import never overwrites a base in use.
	if _, err := database.ImportSQLite(ctx, path); !errors.Is(err, store.ErrNotEmpty) {
		t.Fatalf("second import error = %v, want ErrNotEmpty", err)
	}
}

func TestImportSQLiteIsAllOrNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "paie-maroc.db")
	writeLegacySQLite(t, path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	// An orphan entry (the old base did not enforce this key) breaks the import.
	if _, err := db.Exec(`INSERT INTO payroll_entries (period, employee_id, days_worked, dependants, gross_centimes,
		exempt_centimes, advance_centimes) VALUES ('2026-10', 'FANTOME', 26, 0, 100, 0, 0)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	database := openStore(t)
	if _, err := database.ImportSQLite(ctx, path); err == nil {
		t.Fatal("import with an orphan row succeeded")
	}
	if has, err := database.HasData(ctx); err != nil || has {
		t.Fatalf("failed import left data behind: %v / %v", has, err)
	}
}
