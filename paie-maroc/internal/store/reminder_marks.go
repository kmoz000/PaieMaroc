package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// Annual reminders (« Rappels annuels »): the « Fait » and « Reporter » marks
// of one occurrence (employee, kind, year of the due date). The reminders
// themselves are computed (payroll.DueReminders); only the marks are stored,
// synced (reminder_mark.save) and backed up.
//
// Conflict rule (same mark written on two installations): last-writer-wins on
// the origin UTC updated_at (paie_now() text, never re-stamped on apply), then
// the lower writer rank, then the smaller installation kid (SyncWriter.Beats).
// writer_kid = '' means the row was last written here (the caller passes its
// own identity as the default).

var reminderMarkSchemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS annual_reminder_marks (
		employee_id TEXT NOT NULL,
		kind TEXT NOT NULL,
		year INTEGER NOT NULL,
		due_date TEXT NOT NULL DEFAULT '',
		done_on TEXT NOT NULL DEFAULT '',
		snoozed_until TEXT NOT NULL DEFAULT '',
		updated_at TEXT NOT NULL DEFAULT paie_now(),
		writer_rank INTEGER NOT NULL DEFAULT 3,
		writer_kid TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (employee_id, kind, year)
	)`,
}

func validateReminderMark(mark payroll.ReminderMark) (payroll.ReminderMark, error) {
	mark.EmployeeID = strings.TrimSpace(mark.EmployeeID)
	mark.Kind = strings.TrimSpace(mark.Kind)
	mark.DueDate = strings.TrimSpace(mark.DueDate)
	mark.DoneOn = strings.TrimSpace(mark.DoneOn)
	mark.SnoozedUntil = strings.TrimSpace(mark.SnoozedUntil)
	if mark.EmployeeID == "" {
		return mark, errors.New("rappel sans salarié")
	}
	if !payroll.ValidReminderKind(mark.Kind) {
		return mark, fmt.Errorf("type de rappel inconnu: %s", mark.Kind)
	}
	if mark.Year < 1900 || mark.Year > 9999 {
		return mark, errors.New("année de rappel invalide")
	}
	for _, value := range []string{mark.DueDate, mark.DoneOn, mark.SnoozedUntil} {
		if value == "" {
			continue
		}
		if _, err := time.Parse("2006-01-02", value); err != nil {
			return mark, errors.New("date de rappel invalide (AAAA-MM-JJ)")
		}
	}
	return mark, nil
}

const reminderMarkColumns = `employee_id, kind, year, due_date, done_on, snoozed_until, updated_at`

func scanReminderMark(scan func(dest ...any) error) (payroll.ReminderMark, error) {
	var mark payroll.ReminderMark
	err := scan(&mark.EmployeeID, &mark.Kind, &mark.Year, &mark.DueDate, &mark.DoneOn, &mark.SnoozedUntil, &mark.UpdatedAt)
	return mark, err
}

// SaveReminderMark records a local « Fait » or « Reporter » (upsert on the
// occurrence, stamped now) and returns the stored mark.
func (store *Store) SaveReminderMark(ctx context.Context, mark payroll.ReminderMark) (payroll.ReminderMark, error) {
	mark, err := validateReminderMark(mark)
	if err != nil {
		return payroll.ReminderMark{}, err
	}
	if _, err := store.q().ExecContext(ctx, `INSERT INTO annual_reminder_marks
		(employee_id, kind, year, due_date, done_on, snoozed_until)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (employee_id, kind, year) DO UPDATE SET
			due_date = excluded.due_date, done_on = excluded.done_on, snoozed_until = excluded.snoozed_until,
			updated_at = paie_now(), writer_rank = 3, writer_kid = ''`,
		mark.EmployeeID, mark.Kind, mark.Year, mark.DueDate, mark.DoneOn, mark.SnoozedUntil); err != nil {
		return payroll.ReminderMark{}, fmt.Errorf("enregistrement du rappel: %w", err)
	}
	return store.GetReminderMark(ctx, mark.EmployeeID, mark.Kind, mark.Year)
}

// GetReminderMark returns one stored mark (sql.ErrNoRows when none).
func (store *Store) GetReminderMark(ctx context.Context, employeeID, kind string, year int) (payroll.ReminderMark, error) {
	mark, err := scanReminderMark(store.q().QueryRowContext(ctx, `SELECT `+reminderMarkColumns+`
		FROM annual_reminder_marks WHERE employee_id = ? AND kind = ? AND year = ?`,
		strings.TrimSpace(employeeID), strings.TrimSpace(kind), year).Scan)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return payroll.ReminderMark{}, err
		}
		return payroll.ReminderMark{}, fmt.Errorf("lecture du rappel: %w", err)
	}
	return mark, nil
}

// ListReminderMarks returns the marks of the years ≥ fromYear (0 = all).
func (store *Store) ListReminderMarks(ctx context.Context, fromYear int) ([]payroll.ReminderMark, error) {
	rows, err := store.q().QueryContext(ctx, `SELECT `+reminderMarkColumns+`
		FROM annual_reminder_marks WHERE year >= ? ORDER BY employee_id, kind, year`, fromYear)
	if err != nil {
		return nil, fmt.Errorf("lecture des rappels: %w", err)
	}
	defer rows.Close()
	var marks []payroll.ReminderMark
	for rows.Next() {
		mark, err := scanReminderMark(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("lecture des rappels: %w", err)
		}
		marks = append(marks, mark)
	}
	return marks, rows.Err()
}

// ApplyRemoteReminderMark applies a mark received from the relay (origin
// updatedAt kept as is). It reports whether the stored row changed.
func (store *Store) ApplyRemoteReminderMark(ctx context.Context, mark payroll.ReminderMark, writer, self SyncWriter) (bool, error) {
	mark, err := validateReminderMark(mark)
	if err != nil {
		return false, err
	}
	writer.At = SyncStamp(mark.UpdatedAt)
	if writer.At == "" {
		return false, errors.New("rappel sans horodatage d'origine")
	}
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("rappel synchronisé: %w", err)
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO annual_reminder_marks
		(employee_id, kind, year, due_date, done_on, snoozed_until, updated_at, writer_rank, writer_kid)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (employee_id, kind, year) DO NOTHING`,
		mark.EmployeeID, mark.Kind, mark.Year, mark.DueDate, mark.DoneOn, mark.SnoozedUntil, writer.At, writer.Rank, writer.Kid)
	if err != nil {
		return false, fmt.Errorf("rappel synchronisé: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 1 {
		return true, tx.Commit()
	}
	stored := SyncWriter{Rank: self.Rank, Kid: self.Kid}
	var rank int
	var kid string
	if err := tx.QueryRowContext(ctx, `SELECT updated_at, writer_rank, writer_kid FROM annual_reminder_marks
		WHERE employee_id = ? AND kind = ? AND year = ? FOR UPDATE`, mark.EmployeeID, mark.Kind, mark.Year).
		Scan(&stored.At, &rank, &kid); err != nil {
		return false, fmt.Errorf("rappel synchronisé: %w", err)
	}
	if kid != "" {
		stored.Rank, stored.Kid = rank, kid
	}
	if !writer.Beats(stored) {
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE annual_reminder_marks SET due_date = ?, done_on = ?, snoozed_until = ?,
		updated_at = ?, writer_rank = ?, writer_kid = ? WHERE employee_id = ? AND kind = ? AND year = ?`,
		mark.DueDate, mark.DoneOn, mark.SnoozedUntil, writer.At, writer.Rank, writer.Kid,
		mark.EmployeeID, mark.Kind, mark.Year); err != nil {
		return false, fmt.Errorf("rappel synchronisé: %w", err)
	}
	return true, tx.Commit()
}

// ReminderEmployees returns the employees with a hire date (id, names, site,
// hire date, exit date, last medical visit), optionally limited to sites.
func (store *Store) ReminderEmployees(ctx context.Context, allowed func(site string) bool) ([]payroll.Employee, error) {
	rows, err := store.q().QueryContext(ctx, `SELECT id, first_name, last_name, hire_date, site_id, profile_json
		FROM employees WHERE hire_date <> '' ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("lecture des rappels: %w", err)
	}
	defer rows.Close()
	var employees []payroll.Employee
	for rows.Next() {
		var employee payroll.Employee
		var profile string
		if err := rows.Scan(&employee.ID, &employee.FirstName, &employee.LastName, &employee.HireDate, &employee.SiteID, &profile); err != nil {
			return nil, fmt.Errorf("lecture des rappels: %w", err)
		}
		if allowed != nil && !allowed(employee.SiteID) {
			continue
		}
		var fields struct {
			ExitDate         string `json:"exitDate"`
			LastMedicalVisit string `json:"lastMedicalVisit"`
		}
		if json.Unmarshal([]byte(profile), &fields) == nil {
			employee.ExitDate, employee.LastMedicalVisit = fields.ExitDate, fields.LastMedicalVisit
		}
		employees = append(employees, employee)
	}
	return employees, rows.Err()
}

// SetLastMedicalVisit sets « Dernière visite médicale » on the fiche (one
// profile key: draft months and every other field stay untouched) and
// journals the change like a fiche save.
func (store *Store) SetLastMedicalVisit(ctx context.Context, employeeID, day string) error {
	employeeID, day = strings.TrimSpace(employeeID), strings.TrimSpace(day)
	if _, err := time.Parse("2006-01-02", day); err != nil {
		return errors.New("date de visite médicale invalide (AAAA-MM-JJ)")
	}
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("visite médicale: %w", err)
	}
	defer tx.Rollback()
	before, existed, err := masterInTx(ctx, tx, employeeID)
	if err != nil {
		return err
	}
	if !existed {
		return errors.New("salarié introuvable")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE employees
		SET profile_json = jsonb_set(paie_profile(profile_json), '{lastMedicalVisit}', to_jsonb(?::text))::text
		WHERE id = ?`, day, employeeID); err != nil {
		return fmt.Errorf("visite médicale: %w", err)
	}
	if err := journalEmployeeSave(ctx, tx, before, true, employeeID); err != nil {
		return err
	}
	return tx.Commit()
}
