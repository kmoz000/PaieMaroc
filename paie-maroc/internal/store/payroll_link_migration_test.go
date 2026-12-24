package store

import (
	"context"
	"errors"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
)

type migrationFacts struct {
	employees, entries, periods, navette, leaves int
	gross                                        int64
	links                                        int
}

func readMigrationFacts(t *testing.T, db *Store) migrationFacts {
	t.Helper()
	ctx := context.Background()
	var f migrationFacts
	if err := db.q().QueryRowContext(ctx, `SELECT (SELECT count(*) FROM employees), (SELECT count(*) FROM payroll_entries),
		(SELECT count(*) FROM payroll_periods), (SELECT count(*) FROM navette_entries), (SELECT count(*) FROM employee_leaves),
		(SELECT COALESCE(sum(gross_centimes), 0) FROM payroll_entries),
		(SELECT count(*) FROM pg_constraint WHERE conrelid = 'payroll_entries'::regclass AND contype = 'f' AND confrelid = 'employees'::regclass)`).
		Scan(&f.employees, &f.entries, &f.periods, &f.navette, &f.leaves, &f.gross, &f.links); err != nil {
		t.Fatal(err)
	}
	return f
}

// A database of the 0.5.32 schema (payroll_entries linked to employees, ON
// DELETE RESTRICT) with demo data: the migration drops only the link (no row
// changes), is idempotent, and the payslip guard of a delete still answers
// with the same message.
func TestPayrollEntryLinkMigrationFromV0532(t *testing.T) {
	ctx := context.Background()
	dsn := pgtest.DSN(t)
	db, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.LoadDemoData(ctx, 12, nil); err != nil {
		t.Fatal(err)
	}
	// Back to the 0.5.32 schema: the link, and the schema to be re-applied.
	for _, statement := range []string{
		`ALTER TABLE payroll_entries ADD CONSTRAINT payroll_entries_employee_id_fkey FOREIGN KEY(employee_id) REFERENCES employees(id) ON DELETE RESTRICT`,
		`DELETE FROM paie_schema`,
	} {
		if _, err := db.q().ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	before := readMigrationFacts(t, db)
	if before.links != 1 || before.entries == 0 || before.gross == 0 {
		t.Fatalf("0.5.32 database not set up: %+v", before)
	}
	_ = db.Close()
	for round := 0; round < 2; round++ { // migrated, then idempotent
		db, err = Open(dsn)
		if err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		after := readMigrationFacts(t, db)
		want := before
		want.links = 0
		if after != want {
			t.Fatalf("round %d: %+v, want %+v", round, after, want)
		}
		if round == 0 {
			_ = db.Close()
		}
	}
	defer db.Close()
	if _, err := db.q().ExecContext(ctx, `DELETE FROM paie_schema`); err != nil {
		t.Fatal(err)
	}
	var id string
	if err := db.q().QueryRowContext(ctx, `SELECT employee_id FROM payroll_entries LIMIT 1`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(ctx, id); !errors.Is(err, ErrEmployeeHasPayroll) {
		t.Fatalf("delete of an employee with payslips: %v", err)
	}
}

// After a move the old branch keeps the closed lines of the previous holder
// of a matricule: a different person later given that matricule there can be
// deleted (the old lines are not his), and the lines stay.
func TestPayslipGuardIgnoresAnotherPersonsClosedLines(t *testing.T) {
	ctx := context.Background()
	db, err := Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.LoadDemoData(ctx, 12, nil); err != nil {
		t.Fatal(err)
	}
	var id string
	if err := db.q().QueryRowContext(ctx, `SELECT pe.employee_id FROM payroll_entries pe JOIN payroll_periods p ON p.period = pe.period
		WHERE p.status = 'closed' LIMIT 1`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	moved, err := db.GetEmployee(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	var lines int
	_ = db.q().QueryRowContext(ctx, `SELECT count(*) FROM payroll_entries pe JOIN payroll_periods p ON p.period = pe.period
		WHERE p.status = 'closed' AND pe.employee_id = ?`, id).Scan(&lines)
	if err := db.DropEmployeeOutOfScope(ctx, id, "SITE-09"); err != nil {
		t.Fatal(err)
	}
	newcomer := moved
	newcomer.PersonUID, newcomer.FirstName, newcomer.CIN, newcomer.CNSS, newcomer.RIB = "", "Autre", "ZZ998877", "", ""
	if err := db.Upsert(ctx, newcomer); err != nil {
		t.Fatalf("new person on the matricule: %v", err)
	}
	if err := db.Delete(ctx, id); err != nil {
		t.Fatalf("delete of the new person blocked by the previous holder's lines: %v", err)
	}
	var kept int
	_ = db.q().QueryRowContext(ctx, `SELECT count(*) FROM payroll_entries WHERE employee_id = ?`, id).Scan(&kept)
	if kept != lines || lines == 0 {
		t.Fatalf("closed lines kept %d, want %d", kept, lines)
	}
}
