package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

const (
	PeriodDraft  = "draft"
	PeriodClosed = "closed"
)

var periodPattern = regexp.MustCompile(`^20[0-9]{2}-(0[1-9]|1[0-2])$`)

type Period struct {
	Period        string `json:"period"`
	Status        string `json:"status"`
	CopiedFrom    string `json:"copiedFrom"`
	EmployeeCount int64  `json:"employeeCount"`
	GrossCentimes int64  `json:"grossCentimes"`
	CreatedAt     string `json:"createdAt"`
	ClosedAt      string `json:"closedAt"`
}

type CreatePeriodInput struct {
	Period   string `json:"period"`
	CopyFrom string `json:"copyFrom"`
}

func (store *Store) ListPeriods(ctx context.Context) ([]Period, error) {
	// GrossCentimes is replaced below by the engine's masse brute: the count
	// alone reads from an index, without touching the wide entry rows.
	rows, err := store.q().QueryContext(ctx, `SELECT p.period, p.status, p.copied_from,
		COUNT(e.employee_id), 0::bigint, p.created_at, p.closed_at
		FROM payroll_periods p LEFT JOIN payroll_entries e ON e.period = p.period
		GROUP BY p.period ORDER BY p.period DESC`)
	if err != nil {
		return nil, fmt.Errorf("lecture des périodes: %w", err)
	}
	defer rows.Close()
	periods := []Period{}
	for rows.Next() {
		var period Period
		var copiedFrom, closedAt sql.NullString
		if err := rows.Scan(&period.Period, &period.Status, &copiedFrom, &period.EmployeeCount,
			&period.GrossCentimes, &period.CreatedAt, &closedAt); err != nil {
			return nil, fmt.Errorf("décodage période: %w", err)
		}
		period.CopiedFrom = copiedFrom.String
		period.ClosedAt = closedAt.String
		periods = append(periods, period)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	totals, err := store.periodGrossTotals(ctx, "")
	if err != nil {
		return nil, err
	}
	for i := range periods {
		periods[i].GrossCentimes = totals[periods[i].Period]
	}
	return periods, nil
}

// engineGross is the gross the payroll engine pays for one period entry. In the
// net → brut mode the gross solved at save (withComputedGross) is used.
func engineGross(employee payroll.Employee) int64 {
	if gross, ok := payroll.ComposedGross(employee); ok {
		return gross
	}
	return employee.GrossCentimes
}

// CreatePeriod snapshots the employee payroll inputs. CopyFrom carries the
// prior month's amounts; an empty CopyFrom starts from employee defaults.
func (store *Store) CreatePeriod(ctx context.Context, input CreatePeriodInput) (Period, error) {
	input.Period = strings.TrimSpace(input.Period)
	input.CopyFrom = strings.TrimSpace(input.CopyFrom)
	if !periodPattern.MatchString(input.Period) {
		return Period{}, errors.New("la période doit respecter AAAA-MM")
	}
	if input.CopyFrom != "" && !periodPattern.MatchString(input.CopyFrom) {
		return Period{}, errors.New("la période source doit respecter AAAA-MM")
	}
	if input.CopyFrom == input.Period {
		return Period{}, errors.New("une période ne peut pas se recopier elle-même")
	}
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return Period{}, fmt.Errorf("début création période: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO payroll_periods (period, copied_from) VALUES (?, NULLIF(?, ''))`, input.Period, input.CopyFrom); err != nil {
		if isUniqueViolation(err) {
			return Period{}, fmt.Errorf("la période %s existe déjà", input.Period)
		}
		if isForeignKeyViolation(err) {
			return Period{}, fmt.Errorf("la période source %s n'existe pas", input.CopyFrom)
		}
		return Period{}, fmt.Errorf("création période: %w", err)
	}
	if input.CopyFrom != "" {
		// Recurring amounts and pay items come from the source month; days worked
		// (half day and CNSS days included) and an hourly employee's hours
		// restart from the master default (absences are monthly), and overtime,
		// advances and the frozen pay terms are reset.
		result, err := tx.ExecContext(ctx, `INSERT INTO payroll_entries (
			period, employee_id, days_worked, dependants, gross_centimes, exempt_centimes, advance_centimes, variables_json
		) SELECT ?, e.id, e.days_worked, pe.dependants, pe.gross_centimes, pe.exempt_centimes, 0,
			(COALESCE(pe.variables_json::jsonb - ARRAY['overtimeHours25', 'overtimeHours50', 'overtimeHours100', 'pay', 'halfDay', 'hoursWorked', 'cnssDays'], '{}'::jsonb) || `+masterHoursSQL+`)::text
			FROM payroll_entries pe `+periodAliasJoin+` JOIN employees e ON e.id = `+periodLineOwner+` WHERE pe.period = ? AND `+notExitedBefore,
			input.Period, input.CopyFrom, input.Period)
		if err != nil {
			return Period{}, fmt.Errorf("recopie de la paie: %w", err)
		}
		if copied, _ := result.RowsAffected(); copied == 0 {
			// Every employee of the source month may have left since.
			var source int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM payroll_entries WHERE period = ?`, input.CopyFrom).Scan(&source); err != nil {
				return Period{}, fmt.Errorf("recopie de la paie: %w", err)
			}
			if source == 0 {
				return Period{}, errors.New("la période source est vide ou introuvable")
			}
		}
		// Employees created since the source month (new hires) start from
		// their defaults. Employees who left before this month stay out.
		if _, err := tx.ExecContext(ctx, `INSERT INTO payroll_entries (
			period, employee_id, days_worked, dependants, gross_centimes, exempt_centimes, advance_centimes, variables_json
		) SELECT ?, e.id, e.days_worked, e.dependants, e.gross_centimes, e.exempt_centimes, 0, `+masterHoursSQL+`::text FROM employees e
			WHERE e.id NOT IN (SELECT employee_id FROM payroll_entries WHERE period = ?) AND `+notExitedBefore,
			input.Period, input.CopyFrom, input.Period); err != nil {
			return Period{}, fmt.Errorf("ajout des nouveaux salariés: %w", err)
		}
	} else {
		if _, err := tx.ExecContext(ctx, `INSERT INTO payroll_entries (
			period, employee_id, days_worked, dependants, gross_centimes, exempt_centimes, advance_centimes, variables_json
		) SELECT ?, e.id, e.days_worked, e.dependants, e.gross_centimes, e.exempt_centimes, 0, `+masterHoursSQL+`::text FROM employees e
			WHERE `+notExitedBefore, input.Period, input.Period); err != nil {
			return Period{}, fmt.Errorf("initialisation de la paie: %w", err)
		}
	}
	if err := refreshPeriodEntries(ctx, tx, input.Period, true, true); err != nil {
		return Period{}, err
	}
	if err := tx.Commit(); err != nil {
		return Period{}, fmt.Errorf("validation période: %w", err)
	}
	return store.GetPeriod(ctx, input.Period)
}

func (store *Store) GetPeriod(ctx context.Context, value string) (Period, error) {
	var period Period
	var copiedFrom, closedAt sql.NullString
	err := store.q().QueryRowContext(ctx, `SELECT p.period, p.status, p.copied_from,
		COUNT(e.employee_id), 0::bigint, p.created_at, p.closed_at
		FROM payroll_periods p LEFT JOIN payroll_entries e ON e.period = p.period
		WHERE p.period = ? GROUP BY p.period`, value).Scan(
		&period.Period, &period.Status, &copiedFrom, &period.EmployeeCount,
		&period.GrossCentimes, &period.CreatedAt, &closedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Period{}, errors.New("période introuvable")
	}
	if err != nil {
		return Period{}, fmt.Errorf("lecture période: %w", err)
	}
	period.CopiedFrom = copiedFrom.String
	period.ClosedAt = closedAt.String
	totals, err := store.periodGrossTotals(ctx, period.Period)
	if err != nil {
		return Period{}, err
	}
	period.GrossCentimes = totals[period.Period]
	return period, nil
}

func (store *Store) ListPeriodEmployees(ctx context.Context, period, cursor, prefix string, limit int) (Page, error) {
	return store.ListPeriodEmployeesInSites(ctx, period, cursor, prefix, limit, nil)
}

// ListPeriodEmployeesInSites is ListPeriodEmployees restricted to the given sites (nil = all).
func (store *Store) ListPeriodEmployeesInSites(ctx context.Context, period, cursor, prefix string, limit int, sites []string) (Page, error) {
	if limit <= 0 || limit > maxPageSize {
		limit = 50
	}
	prefix = strings.ToUpper(strings.TrimSpace(prefix))
	query := `SELECT ` + periodEmployeeColumns + `
		FROM ` + periodEmployeeFrom + `
		WHERE pe.period = ? AND ` + periodEmployeeHeld + ` AND pe.employee_id > ?`
	args := []any{period, cursor}
	siteSQL, siteArgs := siteClause(periodEmployeeSite, sites)
	query += siteSQL
	args = append(args, siteArgs...)
	if prefix != "" {
		query += ` AND (pe.employee_id ILIKE ? ESCAPE '' OR COALESCE(e.search_last_name, '') ILIKE ? ESCAPE '' OR COALESCE(e.cnss, '') ILIKE ? ESCAPE '')`
		needle := prefix + "%"
		args = append(args, needle, needle, needle)
	}
	query += ` ORDER BY pe.employee_id LIMIT ?`
	args = append(args, limit+1)
	rows, err := store.q().QueryContext(ctx, query, args...)
	if err != nil {
		return Page{}, fmt.Errorf("lecture paie mensuelle: %w", err)
	}
	defer rows.Close()
	items := make([]payroll.Employee, 0, limit)
	for rows.Next() {
		var employee payroll.Employee
		var profileJSON, variablesJSON, snapshotJSON string
		if err := rows.Scan(&employee.ID, &employee.FirstName, &employee.LastName, &employee.CIN,
			&employee.CNSS, &employee.RIB, &employee.DaysWorked, &employee.Dependants,
			&employee.GrossCentimes, &employee.ExemptCentimes, &employee.AdvanceCentimes,
			&employee.HireDate, &employee.JobTitle, &employee.SiteID, &profileJSON, &variablesJSON, &snapshotJSON); err != nil {
			return Page{}, fmt.Errorf("décodage paie mensuelle: %w", err)
		}
		decodePeriodEmployee(&employee, period, profileJSON, variablesJSON, snapshotJSON)
		items = append(items, employee)
	}
	if err := rows.Err(); err != nil {
		return Page{}, err
	}
	var nextCursor string
	if len(items) > limit {
		nextCursor = items[limit-1].ID
		items = items[:limit]
	}
	var total int64
	if err := store.q().QueryRowContext(ctx, `SELECT COUNT(*) FROM `+periodEmployeeFrom+`
		WHERE pe.period = ? AND `+periodEmployeeHeld+siteSQL, append([]any{period}, siteArgs...)...).Scan(&total); err != nil {
		return Page{}, fmt.Errorf("comptage paie mensuelle: %w", err)
	}
	return Page{Items: items, NextCursor: nextCursor, Total: total}, nil
}

// WalkPeriodEmployees streams the exact employee inputs saved for one payroll
// period. The callback must not retain rows indefinitely so very large payrolls
// remain bounded by the database cursor rather than available memory.
func (store *Store) WalkPeriodEmployees(ctx context.Context, period string, yield func(payroll.Employee) error) error {
	var exists bool
	if err := store.q().QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM payroll_periods WHERE period = ?)`, period).Scan(&exists); err != nil {
		return fmt.Errorf("lecture période: %w", err)
	}
	if !exists {
		return errors.New("période introuvable")
	}
	rows, err := store.q().QueryContext(ctx, `SELECT `+periodEmployeeColumns+`
		FROM `+periodEmployeeFrom+`
		WHERE pe.period = ? AND `+periodEmployeeHeld+` ORDER BY pe.employee_id`, period)
	if err != nil {
		return fmt.Errorf("parcours de la période %s: %w", period, err)
	}
	defer rows.Close()
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var employee payroll.Employee
		var profileJSON, variablesJSON, snapshotJSON string
		if err := rows.Scan(
			&employee.ID, &employee.FirstName, &employee.LastName, &employee.CIN,
			&employee.CNSS, &employee.RIB, &employee.DaysWorked, &employee.Dependants,
			&employee.GrossCentimes, &employee.ExemptCentimes, &employee.AdvanceCentimes,
			&employee.HireDate, &employee.JobTitle, &employee.SiteID, &profileJSON, &variablesJSON, &snapshotJSON,
		); err != nil {
			return fmt.Errorf("décodage de la période %s: %w", period, err)
		}
		decodePeriodEmployee(&employee, period, profileJSON, variablesJSON, snapshotJSON)
		if err := yield(employee); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("parcours de la période %s: %w", period, err)
	}
	return nil
}

// SavePeriodEmployee updates the single employee master record and the
// selected draft month's payroll values in one transaction.
func (store *Store) SavePeriodEmployee(ctx context.Context, period string, employee payroll.Employee) error {
	if issues := payroll.Validate(employee); len(issues) > 0 {
		return fmt.Errorf("%s: %s", issues[0].Field, issues[0].Message)
	}
	employee.Period = period
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("début enregistrement salarié: %w", err)
	}
	defer tx.Rollback()
	// Gross computed with the prime d'ancienneté choice reconcileSeniority stores.
	if employee, err = withResolvedSeniority(ctx, tx, employee); err != nil {
		return err
	}
	employee = withComputedGross(employee)
	if err := requireDraftPeriod(ctx, tx, period); err != nil {
		return err
	}
	master, err := masterFromPeriodEmployee(ctx, tx, employee)
	if err != nil {
		return err
	}
	if err := checkUniqueIdentifiers(ctx, tx, master); err != nil {
		return err
	}
	before, existed, err := masterInTx(ctx, tx, master.ID)
	if err != nil {
		return err
	}
	master.PersonUID = resolvePersonUID(before.PersonUID, master.PersonUID)
	if _, err := tx.ExecContext(ctx, upsertSQL, employeeArgs(master)...); err != nil {
		return fmt.Errorf("enregistrement salarié: %w", err)
	}
	if _, err := tx.ExecContext(ctx, profileOverwriteSQL, encodeProfileJSON(master), strings.TrimSpace(master.ID)); err != nil {
		return fmt.Errorf("enregistrement fiche salarié: %w", err)
	}
	if _, err := reconcileSeniority(ctx, tx, strings.TrimSpace(master.ID)); err != nil {
		return err
	}
	if err := journalEmployeeSave(ctx, tx, before, existed, master.ID); err != nil {
		return err
	}
	var previous string
	storedDays := -1
	if err := tx.QueryRowContext(ctx, `SELECT variables_json, days_worked FROM payroll_entries WHERE period = ? AND employee_id = ?`,
		period, employee.ID).Scan(&previous, &storedDays); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("enregistrement paie mensuelle: %w", err)
	}
	variables := employee
	variables.Items = keepLegacySeniority(employee.Items, previous)
	if !lineAsSent(ctx) {
		variables.CNSSDays = keptCNSSDays(previous, storedDays, employee)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO payroll_entries (
		period, employee_id, days_worked, dependants, gross_centimes, exempt_centimes, advance_centimes, variables_json
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(period, employee_id) DO UPDATE SET
		days_worked=excluded.days_worked, dependants=excluded.dependants,
		gross_centimes=excluded.gross_centimes, exempt_centimes=excluded.exempt_centimes,
		advance_centimes=excluded.advance_centimes, variables_json=excluded.variables_json,
		snapshot_json='',
		updated_at=paie_now()`,
		period, employee.ID, employee.DaysWorked, employee.Dependants, employee.GrossCentimes,
		employee.ExemptCentimes, employee.AdvanceCentimes, encodeVariablesJSON(variables)); err != nil {
		return fmt.Errorf("enregistrement paie mensuelle: %w", err)
	}
	return tx.Commit()
}

type lineAsSentKey struct{}

// WithLineAsSent makes SavePeriodEmployee store the line's CNSS days as
// given (a relay apply: the sender already resolved them with
// keptCNSSDays against its own line; resolving them again here, against
// this poste's older line, would drop them and the postes would differ).
func WithLineAsSent(ctx context.Context) context.Context {
	return context.WithValue(ctx, lineAsSentKey{}, true)
}

func lineAsSent(ctx context.Context) bool {
	asSent, _ := ctx.Value(lineAsSentKey{}).(bool)
	return asSent
}

// keptCNSSDays keeps the navette's CNSS day count of the stored line only
// while its days are unchanged: days retyped by hand are declared from the
// days typed (payroll.CNSSWorkedDays), never from a stale navette count.
func keptCNSSDays(previous string, storedDays int, employee payroll.Employee) int {
	var stored periodVariables
	if strings.TrimSpace(previous) == "" || json.Unmarshal([]byte(previous), &stored) != nil {
		return 0
	}
	if storedDays != employee.DaysWorked || stored.HalfDay != employee.HalfDay {
		return 0
	}
	return stored.CNSSDays
}

// AddEmployeesToPeriod puts existing collaborateurs (master records) into a
// draft month with their default values (« Préparer la paie » picker). It never
// creates an employee: unknown ids are ignored, and collaborateurs already in
// the month keep their monthly values. It returns the ids actually added.
func (store *Store) AddEmployeesToPeriod(ctx context.Context, period string, employeeIDs []string) ([]string, error) {
	ids := make([]string, 0, len(employeeIDs))
	seen := map[string]bool{}
	for _, id := range employeeIDs {
		id = strings.TrimSpace(id)
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, errors.New("sélectionnez au moins un collaborateur")
	}
	if len(ids) > 5000 {
		return nil, errors.New("5 000 collaborateurs au plus par ajout")
	}
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("ajout à la paie: %w", err)
	}
	defer tx.Rollback()
	if err := requireDraftPeriod(ctx, tx, period); err != nil {
		return nil, err
	}
	args := []any{period}
	for _, id := range ids {
		args = append(args, id)
	}
	args = append(args, period)
	// Employees who left before this month are not put back.
	rows, err := tx.QueryContext(ctx, `INSERT INTO payroll_entries (
		period, employee_id, days_worked, dependants, gross_centimes, exempt_centimes, advance_centimes, variables_json
	) SELECT ?, e.id, e.days_worked, e.dependants, e.gross_centimes, e.exempt_centimes, 0, `+masterHoursSQL+`::text FROM employees e
		WHERE e.id IN (?`+strings.Repeat(",?", len(ids)-1)+`) AND `+notExitedBefore+`
		ON CONFLICT (period, employee_id) DO NOTHING
		RETURNING employee_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("ajout à la paie: %w", err)
	}
	added := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, fmt.Errorf("ajout à la paie: %w", err)
		}
		added = append(added, id)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("ajout à la paie: %w", err)
	}
	if len(added) > 0 {
		if err := refreshPeriodEntries(ctx, tx, period, true, true, added...); err != nil {
			return nil, err
		}
	}
	if err := journalRosterAdds(ctx, tx, added, period); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("ajout à la paie: %w", err)
	}
	return added, nil
}

// journalRosterAdds is journalRosterChange(…, removed=false) for many
// employees at once: one multi-row INSERT per batch, rows in the given order.
func journalRosterAdds(ctx context.Context, tx *Tx, employeeIDs []string, period string) error {
	raw, err := json.Marshal([]FieldChange{{Field: "payrollMonth", After: period}})
	if err != nil {
		return err
	}
	userID, label := actorFrom(ctx)
	for start := 0; start < len(employeeIDs); start += batchRows {
		chunk := employeeIDs[start:min(start+batchRows, len(employeeIDs))]
		values := make([]string, len(chunk))
		args := make([]any, 0, 4*len(chunk))
		for i, id := range chunk {
			values[i] = `(?, 'change', ?, ?, ?)`
			args = append(args, strings.TrimSpace(id), string(raw), userID, label)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO employee_changes (employee_id, kind, changes_json, changed_by, changed_by_label)
			VALUES `+strings.Join(values, ", "), args...); err != nil {
			return fmt.Errorf("journal des modifications: %w", err)
		}
	}
	return nil
}

// RemoveEmployeeFromPeriod takes an employee out of a draft month
// (« Retirer de ce mois »). The month's entry and its values are deleted (the
// master record is untouched); « Réintégrer » (AddEmployeesToPeriod) puts the
// employee back with the master defaults. It reports whether an entry was
// removed (false when the employee was not in the month: idempotent).
func (store *Store) RemoveEmployeeFromPeriod(ctx context.Context, period, employeeID string) (bool, error) {
	period, employeeID = strings.TrimSpace(period), strings.TrimSpace(employeeID)
	if employeeID == "" {
		return false, errors.New("matricule vide")
	}
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("retrait de la paie: %w", err)
	}
	defer tx.Rollback()
	if err := requireDraftPeriod(ctx, tx, period); err != nil {
		return false, err
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM payroll_entries WHERE period = ? AND employee_id = ?`, period, employeeID)
	if err != nil {
		return false, fmt.Errorf("retrait de la paie: %w", err)
	}
	removed, _ := result.RowsAffected()
	if removed > 0 {
		if err := journalRosterChange(ctx, tx, employeeID, period, true); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("retrait de la paie: %w", err)
	}
	return removed > 0, nil
}

func (store *Store) ClosePeriod(ctx context.Context, period string) error {
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("début clôture: %w", err)
	}
	defer tx.Rollback()
	if err := requireDraftPeriod(ctx, tx, period); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT e.id, e.first_name, e.last_name, e.cin, e.cnss, e.rib,
		pe.days_worked, pe.dependants, pe.gross_centimes, pe.exempt_centimes, pe.advance_centimes,
		e.hire_date, e.job_title, e.site_id, e.profile_json, pe.variables_json, pe.snapshot_json
		FROM payroll_entries pe JOIN employees e ON e.id = pe.employee_id WHERE pe.period = ?`, period)
	if err != nil {
		return fmt.Errorf("contrôle de clôture: %w", err)
	}
	count := 0
	type frozenEntry struct {
		id, snapshot string
		calc         entryCalc
	}
	var frozenEntries []frozenEntry
	for rows.Next() {
		var employee payroll.Employee
		var profileJSON, variablesJSON, snapshotJSON string
		if err := rows.Scan(&employee.ID, &employee.FirstName, &employee.LastName, &employee.CIN,
			&employee.CNSS, &employee.RIB, &employee.DaysWorked, &employee.Dependants,
			&employee.GrossCentimes, &employee.ExemptCentimes, &employee.AdvanceCentimes,
			&employee.HireDate, &employee.JobTitle, &employee.SiteID, &profileJSON, &variablesJSON, &snapshotJSON); err != nil {
			rows.Close()
			return fmt.Errorf("lecture de clôture: %w", err)
		}
		decodePeriodEmployee(&employee, period, profileJSON, variablesJSON, snapshotJSON)
		result, err := payroll.Calculate(employee)
		if err != nil {
			rows.Close()
			return fmt.Errorf("clôture impossible pour %s: %w", employee.ID, err)
		}
		// The CNSS days are frozen with the month (payroll.CNSSWorkedDays): a
		// later rule never changes what the closed month declares. 0 (no
		// day, no salary) is omitted and reads back the same way.
		employee.CNSSDays = payroll.CNSSWorkedDays(employee, result.TaxableGross)
		employee.CNSSLegacy = employee.CNSSDays == 0
		frozen, err := snapshotEmployeeJSON(employee)
		if err != nil {
			rows.Close()
			return fmt.Errorf("instantané de clôture %s: %w", employee.ID, err)
		}
		// The cache must describe what later readers decode from the snapshot.
		entry := frozenEntry{id: employee.ID, snapshot: frozen}
		if snapshotInUse(employee.ID, frozen) {
			var decoded payroll.Employee
			decoded.ID = employee.ID
			decodePeriodEmployee(&decoded, period, "", "", frozen)
			if reflect.DeepEqual(decoded, employee) {
				entry.calc = entryCalc{period: period, employeeID: employee.ID, key: calcKey(period, employee.ID, frozen),
					engineGross: engineGross(employee)}
				entry.calc.fill(result)
			} else {
				entry.calc = frozenCalc(decoded, period, frozen)
			}
		}
		frozenEntries = append(frozenEntries, entry)
		count++
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if count == 0 {
		return errors.New("une paie vide ne peut pas être clôturée")
	}
	for start := 0; start < len(frozenEntries); start += batchRows {
		chunk := frozenEntries[start:min(start+batchRows, len(frozenEntries))]
		values := make([]string, len(chunk))
		args := make([]any, 0, 13*len(chunk)+2)
		args = append(args, calcRev)
		for i, entry := range chunk {
			values[i] = `(?::text, ?::text, ?::boolean, ` + calcCacheValuePlaceholders + `)`
			args = append(args, entry.id, entry.snapshot, entry.calc.key != "")
			args = append(args, entry.calc.args()...)
		}
		args = append(args, period)
		// calc_* stay NULL (no cache) for an entry whose snapshot is not read back.
		if _, err := tx.ExecContext(ctx, `UPDATE payroll_entries AS pe SET snapshot_json = v.snap,
			calc_rev = CASE WHEN v.cached THEN ? END,
			calc_key = CASE WHEN v.cached THEN v.k END, calc_engine_gross = CASE WHEN v.cached THEN v.eg END,
			calc_ok = CASE WHEN v.cached THEN v.ok END, calc_gross = CASE WHEN v.cached THEN v.g END,
			calc_net = CASE WHEN v.cached THEN v.n END, calc_income_tax = CASE WHEN v.cached THEN v.it END,
			calc_employee_social = CASE WHEN v.cached THEN v.es END, calc_employer_cost = CASE WHEN v.cached THEN v.ec END,
			calc_overtime = CASE WHEN v.cached THEN v.ot END, calc_advance = CASE WHEN v.cached THEN v.adv END
			FROM (VALUES `+strings.Join(values, ", ")+`) AS v(id, snap, cached, `+calcCacheValueColumns+`)
			WHERE pe.period = ? AND pe.employee_id = v.id`, args...); err != nil {
			return fmt.Errorf("instantané de clôture: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE payroll_periods SET status = 'closed',
		closed_at = paie_now(), updated_at = paie_now() WHERE period = ?`, period); err != nil {
		return fmt.Errorf("clôture de la période: %w", err)
	}
	return tx.Commit()
}

func (store *Store) ReopenPeriod(ctx context.Context, period string) error {
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("réouverture de la période: %w", err)
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE payroll_periods SET status = 'draft',
		closed_at = NULL, updated_at = paie_now() WHERE period = ? AND status = 'closed'`, period)
	if err != nil {
		return fmt.Errorf("réouverture de la période: %w", err)
	}
	if changed, _ := result.RowsAffected(); changed != 1 {
		return errors.New("période clôturée introuvable")
	}
	if err := reopenAliasedLines(ctx, tx, period); err != nil {
		return err
	}
	if err := releaseHeldPunches(ctx, tx, period); err != nil {
		return err
	}
	// A reopened month keeps every employee's frozen pay as issued: later raises on the
	// master record must not silently rewrite it. Only employees edited in this month
	// (SavePeriodEmployee) lose their snapshot and are recalculated.
	return tx.Commit()
}

func (store *Store) DeletePeriod(ctx context.Context, period string) error {
	// A closed month holds issued payslips and declarations: it must be reopened first.
	result, err := store.q().ExecContext(ctx, `DELETE FROM payroll_periods WHERE period = ? AND status = 'draft'`, period)
	if err != nil {
		return fmt.Errorf("suppression de la période: %w", err)
	}
	if changed, _ := result.RowsAffected(); changed != 1 {
		if err := requireDraftPeriod(ctx, store.q(), period); err != nil {
			return err
		}
		return errors.New("période introuvable")
	}
	return nil
}

// masterHoursSQL is the month variables a new month row starts from: the
// usual hours of an hourly employee's fiche (profile hoursWorked), else none.
const masterHoursSQL = `jsonb_strip_nulls(jsonb_build_object('hoursWorked', COALESCE(NULLIF(e.profile_json, ''), '{}')::jsonb -> 'hoursWorked'))`

func requireDraftPeriod(ctx context.Context, query databaseQuerier, period string) error {
	var status string
	if err := query.QueryRowContext(ctx, `SELECT status FROM payroll_periods WHERE period = ?`, period).Scan(&status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("période introuvable")
		}
		return err
	}
	if status != PeriodDraft {
		return errors.New("rouvrez la période clôturée avant de la modifier")
	}
	return nil
}

// masterFromPeriodEmployee is the master record written by a month edit: identity,
// profile and contractual pay terms follow the edit, but the month's own values
// (days worked, advance, overtime/item-driven gross) stay out of the master so a
// later month created from defaults does not inherit them.
func masterFromPeriodEmployee(ctx context.Context, tx *Tx, employee payroll.Employee) (payroll.Employee, error) {
	master := employee
	master.Items = nil
	master.OvertimeHours25, master.OvertimeHours50, master.OvertimeHours100 = 0, 0, 0
	master.HalfDay, master.HoursWorked = false, 0
	var days int
	var advance, gross, exempt int64
	var profileJSON string
	err := tx.QueryRowContext(ctx, `SELECT days_worked, advance_centimes, gross_centimes, exempt_centimes, COALESCE(profile_json, '{}')
		FROM employees WHERE id = ?`, strings.TrimSpace(employee.ID)).Scan(&days, &advance, &gross, &exempt, &profileJSON)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		master.DaysWorked, master.AdvanceCentimes = payroll.StandardMonthlyDays, 0
	case err != nil:
		return payroll.Employee{}, fmt.Errorf("lecture fiche salarié: %w", err)
	default:
		master.DaysWorked, master.AdvanceCentimes = days, advance
		// The fiche's usual hours stay (the month's hours are the month's).
		var stored payroll.Employee
		applyProfileJSON(&stored, profileJSON)
		master.HoursWorked = stored.HoursWorked
	}
	if master.Itemized() {
		master = withComputedGross(master)
	}
	return master, nil
}

// refreshPeriodEntries stores, for every entry of a draft month, the contractual
// pay terms it uses (taken from the master when missing, or always when refreeze
// is set) and the calculated gross of itemized employees, so the period totals
// (masse brute) match what the payroll calculation produces.
// employeeIDs optionally limits the refresh to some employees.
// fillSeniority: a month being created (or employees added to it) writes the
// item-type default of « soumis ancienneté » into items that have none;
// every other refresh keeps them unset (out of the seniority base).
func refreshPeriodEntries(ctx context.Context, tx *Tx, period string, refreeze, fillSeniority bool, employeeIDs ...string) error {
	query := `SELECT e.id, e.first_name, e.last_name, e.cin, e.cnss, e.rib,
		pe.days_worked, pe.dependants, pe.gross_centimes, pe.exempt_centimes, pe.advance_centimes,
		e.hire_date, e.job_title, e.site_id, e.profile_json, pe.variables_json
		FROM payroll_entries pe JOIN employees e ON e.id = pe.employee_id
		WHERE pe.period = ? AND pe.snapshot_json = ''`
	args := []any{period}
	if len(employeeIDs) > 0 {
		query += ` AND pe.employee_id IN (?` + strings.Repeat(",?", len(employeeIDs)-1) + `)`
		for _, id := range employeeIDs {
			args = append(args, strings.TrimSpace(id))
		}
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("mise à jour de la période: %w", err)
	}
	type update struct {
		id, variables string
		gross, exempt int64
	}
	var updates []update
	for rows.Next() {
		var employee payroll.Employee
		var profileJSON, variablesJSON string
		if err := rows.Scan(&employee.ID, &employee.FirstName, &employee.LastName, &employee.CIN,
			&employee.CNSS, &employee.RIB, &employee.DaysWorked, &employee.Dependants,
			&employee.GrossCentimes, &employee.ExemptCentimes, &employee.AdvanceCentimes,
			&employee.HireDate, &employee.JobTitle, &employee.SiteID, &profileJSON, &variablesJSON); err != nil {
			rows.Close()
			return fmt.Errorf("mise à jour de la période: %w", err)
		}
		applyProfileJSON(&employee, profileJSON)
		employee.HoursWorked = 0 // the row's own hours (variables), never the fiche's
		derive := fillSeniority
		if refreeze {
			master := employee
			applyVariablesJSON(&employee, variablesJSON, derive)
			employee.BaseSalaryCentimes = master.BaseSalaryCentimes
			employee.MutuelleEmployeeCentimes = master.MutuelleEmployeeCentimes
			employee.MutuelleEmployerCentimes = master.MutuelleEmployerCentimes
			employee.TargetNetCentimes = master.TargetNetCentimes
			employee.CIMRRateBP = master.CIMRRateBP
			employee.HourlyPaid, employee.HourlyRateCentimes = master.HourlyPaid, master.HourlyRateCentimes
			employee.DailyPaid, employee.DailyRateCentimes = master.DailyPaid, master.DailyRateCentimes
		} else {
			applyVariablesJSON(&employee, variablesJSON, derive)
		}
		employee.Period = period
		employee = withComputedGross(employee)
		stored := employee
		if !fillSeniority {
			// Re-encoding must not turn an unset flag into an explicit false:
			// the next month created from this one still writes the defaults.
			stored.Items = keepUnsetSeniority(employee.Items, variablesJSON)
		}
		updates = append(updates, update{employee.ID, encodeVariablesJSON(stored), employee.GrossCentimes, employee.ExemptCentimes})
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for start := 0; start < len(updates); start += batchRows {
		chunk := updates[start:min(start+batchRows, len(updates))]
		values := make([]string, len(chunk))
		args := make([]any, 0, 4*len(chunk)+1)
		for i, u := range chunk {
			values[i] = `(?::text, ?::text, ?::bigint, ?::bigint)`
			args = append(args, u.id, u.variables, u.gross, u.exempt)
		}
		args = append(args, period)
		if _, err := tx.ExecContext(ctx, `UPDATE payroll_entries AS pe SET variables_json = v.vars, gross_centimes = v.gross,
			exempt_centimes = v.exempt
			FROM (VALUES `+strings.Join(values, ", ")+`) AS v(id, vars, gross, exempt)
			WHERE pe.period = ? AND pe.employee_id = v.id`, args...); err != nil {
			return fmt.Errorf("mise à jour de la période: %w", err)
		}
	}
	return nil
}
