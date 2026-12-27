package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"strings"
)

// Closed payroll lines stand on their own: each holds the frozen employee it
// was paid to (snapshot_json), so a line of a closed month is kept, shown and
// printed even when its employee is no longer held here (moved to a site this
// poste does not cover). payroll_entries therefore has no link to employees;
// the « bulletins enregistrés » guard of a user delete is explicit
// (employeeHasPayslips). Reads of a month use periodEmployeeFrom: a line
// counts when its employee is here, or when it is a frozen (closed) line.
var payrollEntryLinkStatements = []string{
	// Idempotent; drops only the constraint (no row changes).
	`DO $$
	DECLARE c text;
	BEGIN
		FOR c IN SELECT conname FROM pg_constraint
			WHERE conrelid = 'payroll_entries'::regclass AND contype = 'f' AND confrelid = 'employees'::regclass
		LOOP
			EXECUTE format('ALTER TABLE payroll_entries DROP CONSTRAINT %I', c);
		END LOOP;
	END $$`,
}

// periodEmployeeColumns are the payroll.Employee columns of a month line,
// from the employee when held here (a frozen line decodes from its snapshot).
const periodEmployeeColumns = `pe.employee_id, COALESCE(e.first_name, ''), COALESCE(e.last_name, ''), COALESCE(e.cin, ''),
		COALESCE(e.cnss, ''), COALESCE(e.rib, ''),
		pe.days_worked, pe.dependants, pe.gross_centimes, pe.exempt_centimes, pe.advance_centimes,
		COALESCE(e.hire_date, ''), COALESCE(e.job_title, ''), ` + periodEmployeeSite + `, COALESCE(e.profile_json, '{}'), pe.variables_json, pe.snapshot_json`

// periodEmployeeSite is the site of a month line: the employee's, else the
// frozen line's.
const periodEmployeeSite = `CASE WHEN e.id IS NOT NULL THEN e.site_id WHEN pe.snapshot_json <> '' THEN COALESCE(pe.snapshot_json::jsonb->>'siteId', '') ELSE '' END`

// periodEmployeeFrom joins a month's lines to their employees: a line counts
// when its employee is held here or when it is frozen (closed month).
//
// A closed line keeps the matricule it was issued with; after « Réordonner
// les matricules » it reaches its person through employee_matricule_aliases
// (periodLineOwner), never the person who holds that matricule now.
const periodEmployeeFrom = `payroll_entries pe ` + periodAliasJoin + ` LEFT JOIN employees e ON e.id = ` + periodLineOwner

// periodAliasJoin and periodLineOwner: the person a month line belongs to
// (empty for a frozen line whose matricule was given to someone else).
const periodAliasJoin = `LEFT JOIN employee_matricule_aliases ema ON ema.period = pe.period AND ema.issued_id = pe.employee_id`
const periodLineOwner = `COALESCE(ema.current_id, pe.employee_id)`
const periodEmployeeHeld = `(e.id IS NOT NULL OR pe.snapshot_json <> '')`

type payslipQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// employeeHasPayslips: payroll lines of this person are recorded. A frozen
// line of another person who held the same matricule earlier (kept after a
// move) does not count: it never blocks the current record.
func employeeHasPayslips(ctx context.Context, q payslipQuerier, id string) (bool, error) {
	var profileJSON string
	if err := q.QueryRowContext(ctx, `SELECT profile_json FROM employees WHERE id = ?`, id).Scan(&profileJSON); err != nil {
		if err == sql.ErrNoRows {
			return false, nil
		}
		return false, fmt.Errorf("suppression salarié: %w", err)
	}
	var profile struct {
		PersonUID string `json:"personUid"`
	}
	_ = json.Unmarshal([]byte(profileJSON), &profile)
	// Lines issued under an earlier matricule follow the person; a line
	// of this matricule linked to someone else does not count.
	rows, err := q.QueryContext(ctx, `SELECT pe.snapshot_json FROM payroll_entries pe `+periodAliasJoin+`
		WHERE `+periodLineOwner+` = ?`, id)
	if err != nil {
		return false, fmt.Errorf("suppression salarié: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var snapshot string
		if err := rows.Scan(&snapshot); err != nil {
			return false, err
		}
		if strings.TrimSpace(snapshot) == "" {
			return true, nil // a month in preparation
		}
		var frozen struct {
			PersonUID string `json:"personUid"`
		}
		if json.Unmarshal([]byte(snapshot), &frozen) != nil || frozen.PersonUID == "" || profile.PersonUID == "" ||
			frozen.PersonUID == profile.PersonUID {
			return true, nil
		}
	}
	return false, rows.Err()
}

// DropEmployeeOutOfScope removes an employee that moved to a site this poste
// does not hold, with its current data: the record, pays of open months,
// navette of open months, leaves, punches, reminder marks, journals,
// documents and photo. It is not a user delete (no payslip guard): the employee lives on in
// the group, on its new site (newSite). Closed months are frozen history of
// the site where they were earned: their lines stay, as on the main site,
// shown and printed from their snapshot.
func (store *Store) DropEmployeeOutOfScope(ctx context.Context, id, newSite string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("matricule vide")
	}
	return store.InTx(ctx, func(ctx context.Context) error {
		for _, statement := range []string{
			`DELETE FROM payroll_entries WHERE employee_id = ? AND period NOT IN (SELECT period FROM payroll_periods WHERE status = 'closed')`,
			`DELETE FROM attendance_punches WHERE employee_id = ?`,
			`DELETE FROM annual_reminder_marks WHERE employee_id = ?`,
			`DELETE FROM employee_changes WHERE employee_id = ?`,
			`DELETE FROM hr_document_log WHERE employee_id = ?`,
			`DELETE FROM employee_documents WHERE employee_id = ?`, // its documents: none left on the old branch
			// navette_entries, employee_leaves, attendance_employee_links: ON DELETE CASCADE.
			`DELETE FROM employees WHERE id = ?`,
		} {
			if _, err := store.q().ExecContext(ctx, statement, id); err != nil {
				return fmt.Errorf("retrait du salarié %s (changé de site): %w", id, err)
			}
		}
		log.Printf("relais: salarié %s passé sur %s : retiré de ce poste, mois clôturés conservés", id, normalizeSiteKey(newSite))
		return nil
	})
}
