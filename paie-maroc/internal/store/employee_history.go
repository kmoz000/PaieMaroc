package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// ---------- Actor ----------

type actorKey struct{}

// Actor is who made a change; recorded in the employee journals.
type Actor struct {
	UserID int64
	Label  string
}

// WithActor tags ctx with the user making the change. Saves without an actor
// (relay sync, imports) are journaled with an empty label.
func WithActor(ctx context.Context, userID int64, label string) context.Context {
	return context.WithValue(ctx, actorKey{}, Actor{UserID: userID, Label: label})
}

func actorFrom(ctx context.Context) (sql.NullInt64, string) {
	actor, ok := ctx.Value(actorKey{}).(Actor)
	if !ok || actor.UserID == 0 {
		return sql.NullInt64{}, strings.TrimSpace(actor.Label)
	}
	return sql.NullInt64{Int64: actor.UserID, Valid: true}, strings.TrimSpace(actor.Label)
}

// ---------- Employee change log ----------

// FieldChange is one modified field of the master employee record.
type FieldChange struct {
	Field  string `json:"field"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// trackedEmployeeFields are the master record fields journaled on save, in
// display order. Month values (days, advance, items, overtime) are not master
// data and are visible through the payslips instead.
var trackedEmployeeFields = []struct {
	key string
	get func(payroll.Employee) string
}{
	{"firstName", func(e payroll.Employee) string { return e.FirstName }},
	{"lastName", func(e payroll.Employee) string { return e.LastName }},
	{"cin", func(e payroll.Employee) string { return e.CIN }},
	{"cnss", func(e payroll.Employee) string { return e.CNSS }},
	{"rib", func(e payroll.Employee) string { return e.RIB }},
	{"hireDate", func(e payroll.Employee) string { return e.HireDate }},
	{"jobTitle", func(e payroll.Employee) string { return e.JobTitle }},
	{"siteId", func(e payroll.Employee) string { return siteOrDefault(e.SiteID) }},
	{"department", func(e payroll.Employee) string { return e.Department }},
	{"contractType", func(e payroll.Employee) string { return e.ContractType }},
	{"grossCentimes", func(e payroll.Employee) string { return strconv.FormatInt(e.GrossCentimes, 10) }},
	{"exemptCentimes", func(e payroll.Employee) string { return strconv.FormatInt(e.ExemptCentimes, 10) }},
	{"baseSalaryCentimes", func(e payroll.Employee) string { return strconv.FormatInt(e.BaseSalaryCentimes, 10) }},
	{"targetNetCentimes", func(e payroll.Employee) string { return strconv.FormatInt(e.TargetNetCentimes, 10) }},
	{"hourlyPaid", func(e payroll.Employee) string { return strconv.FormatBool(e.HourlyPaid) }},
	{"hourlyRateCentimes", func(e payroll.Employee) string { return strconv.FormatInt(e.HourlyRateCentimes, 10) }},
	{"dailyPaid", func(e payroll.Employee) string { return strconv.FormatBool(e.DailyPaid) }},
	{"dailyRateCentimes", func(e payroll.Employee) string { return strconv.FormatInt(e.DailyRateCentimes, 10) }},
	{"seniorityMode", func(e payroll.Employee) string { return e.SeniorityMode }},
	{"mutuelleEmployeeCentimes", func(e payroll.Employee) string { return strconv.FormatInt(e.MutuelleEmployeeCentimes, 10) }},
	{"mutuelleEmployerCentimes", func(e payroll.Employee) string { return strconv.FormatInt(e.MutuelleEmployerCentimes, 10) }},
	{"cimrRateBp", func(e payroll.Employee) string { return strconv.Itoa(e.CIMRRateBP) }},
	{"dependants", func(e payroll.Employee) string { return strconv.Itoa(e.Dependants) }},
	{"birthDate", func(e payroll.Employee) string { return e.BirthDate }},
	{"gender", func(e payroll.Employee) string { return e.Gender }},
	{"maritalStatus", func(e payroll.Employee) string { return e.MaritalStatus }},
	{"childrenCount", func(e payroll.Employee) string { return strconv.Itoa(e.ChildrenCount) }},
	{"address", func(e payroll.Employee) string { return e.Address }},
	{"phone", func(e payroll.Employee) string { return e.Phone }},
	{"email", func(e payroll.Employee) string { return e.Email }},
	{"paymentMethod", func(e payroll.Employee) string { return e.PaymentMethod }},
	{"bankName", func(e payroll.Employee) string { return e.BankName }},
	{"mutuelleNumber", func(e payroll.Employee) string { return e.MutuelleNumber }},
	{"cimrNumber", func(e payroll.Employee) string { return e.CIMRNumber }},
	{"restDay", func(e payroll.Employee) string { return e.RestDay }},
	{"city", func(e payroll.Employee) string { return e.City }},
	{"nationality", func(e payroll.Employee) string { return e.Nationality }},
	{"idDocType", func(e payroll.Employee) string { return e.IDDocType }},
	{"idDocNumber", func(e payroll.Employee) string { return e.IDDocNumber }},
	{"idDocExpiry", func(e payroll.Employee) string { return e.IDDocExpiry }},
	{"category", func(e payroll.Employee) string { return e.Category }},
	{"costCenter", func(e payroll.Employee) string { return e.CostCenter }},
	{"exitDate", func(e payroll.Employee) string { return e.ExitDate }},
	{"exitReason", func(e payroll.Employee) string { return e.ExitReason }},
	{"lastMedicalVisit", func(e payroll.Employee) string { return e.LastMedicalVisit }},
}

// journalRosterChange records that an employee was removed from (before =
// month) or put back into (after = month) a draft month, as a "change" row
// of the employee file (field payrollMonth).
func journalRosterChange(ctx context.Context, tx *Tx, employeeID, period string, removed bool) error {
	change := FieldChange{Field: "payrollMonth", After: period}
	if removed {
		change = FieldChange{Field: "payrollMonth", Before: period}
	}
	raw, err := json.Marshal([]FieldChange{change})
	if err != nil {
		return err
	}
	userID, label := actorFrom(ctx)
	if _, err := tx.ExecContext(ctx, `INSERT INTO employee_changes (employee_id, kind, changes_json, changed_by, changed_by_label)
		VALUES (?, 'change', ?, ?, ?)`, strings.TrimSpace(employeeID), string(raw), userID, label); err != nil {
		return fmt.Errorf("journal des modifications: %w", err)
	}
	return nil
}

func siteOrDefault(site string) string {
	if strings.TrimSpace(site) == "" {
		return "SITE-01"
	}
	return strings.TrimSpace(site)
}

// diffEmployee lists the tracked fields that differ between two master records.
func diffEmployee(before, after payroll.Employee) []FieldChange {
	var changes []FieldChange
	for _, field := range trackedEmployeeFields {
		old, now := strings.TrimSpace(field.get(before)), strings.TrimSpace(field.get(after))
		if old != now {
			changes = append(changes, FieldChange{Field: field.key, Before: old, After: now})
		}
	}
	return changes
}

// masterInTx reads the stored master record inside tx (found=false when new).
func masterInTx(ctx context.Context, tx *Tx, id string) (payroll.Employee, bool, error) {
	var e payroll.Employee
	var profileJSON string
	err := tx.QueryRowContext(ctx, `SELECT id, first_name, last_name, cin, cnss, rib, days_worked, dependants,
		gross_centimes, exempt_centimes, advance_centimes, hire_date, job_title, site_id, profile_json
		FROM employees WHERE id = ?`, strings.TrimSpace(id)).Scan(&e.ID, &e.FirstName, &e.LastName, &e.CIN, &e.CNSS, &e.RIB,
		&e.DaysWorked, &e.Dependants, &e.GrossCentimes, &e.ExemptCentimes, &e.AdvanceCentimes,
		&e.HireDate, &e.JobTitle, &e.SiteID, &profileJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return payroll.Employee{}, false, nil
	}
	if err != nil {
		return payroll.Employee{}, false, fmt.Errorf("lecture fiche salarié: %w", err)
	}
	applyProfileJSON(&e, profileJSON)
	return e, true, nil
}

// journalEmployeeSave writes the change log rows of one master save inside
// its transaction, after the write: "create" for a new employee, a "transfer" row when the
// site changes and a "change" row for every other modified field. A save that
// changes nothing writes nothing.
func journalEmployeeSave(ctx context.Context, tx *Tx, before payroll.Employee, existed bool, id string) error {
	// Diff what was stored: the upsert keeps some old values when the input is empty.
	after, _, err := masterInTx(ctx, tx, id)
	if err != nil {
		return err
	}
	userID, label := actorFrom(ctx)
	insert := func(kind string, changes []FieldChange) error {
		if changes == nil {
			changes = []FieldChange{}
		}
		raw, err := json.Marshal(changes)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO employee_changes (employee_id, kind, changes_json, changed_by, changed_by_label)
			VALUES (?, ?, ?, ?, ?)`, strings.TrimSpace(after.ID), kind, string(raw), userID, label)
		if err != nil {
			return fmt.Errorf("journal des modifications: %w", err)
		}
		return nil
	}
	if !existed {
		return insert("create", nil)
	}
	var transfer, other []FieldChange
	for _, change := range diffEmployee(before, after) {
		if change.Field == "siteId" {
			transfer = append(transfer, change)
		} else {
			other = append(other, change)
		}
	}
	if len(transfer) > 0 {
		if err := insert("transfer", transfer); err != nil {
			return err
		}
	}
	if len(other) > 0 {
		return insert("change", other)
	}
	return nil
}

func deleteEmployeeJournals(ctx context.Context, tx *Tx, id string) error {
	for _, table := range []string{"employee_changes", "hr_document_log", "employee_documents"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE employee_id = ?`, strings.TrimSpace(id)); err != nil {
			return fmt.Errorf("suppression de l'historique: %w", err)
		}
	}
	return nil
}

// ---------- HR document log ----------

// HRDocumentRecord is one HR document produced for an employee.
type HRDocumentRecord struct {
	EmployeeID string
	Kind       string
	Title      string
	InputJSON  string
	Action     string // generate, save, print
}

// RecordHRDocument journals a produced document. The same input (same
// employee, kind, dates, signatory…) is the same document: generating, saving
// and printing it again update one row instead of adding new ones.
func (store *Store) RecordHRDocument(ctx context.Context, record HRDocumentRecord) error {
	switch record.Action {
	case "generate", "save", "print":
	default:
		return fmt.Errorf("action de document inconnue: %q", record.Action)
	}
	if strings.TrimSpace(record.EmployeeID) == "" || strings.TrimSpace(record.Kind) == "" {
		return errors.New("document sans salarié ou sans type")
	}
	sum := sha256.Sum256([]byte(record.InputJSON))
	userID, label := actorFrom(ctx)
	_, err := store.q().ExecContext(ctx, `INSERT INTO hr_document_log
		(employee_id, kind, title, input_hash, input_json, last_action, created_by, created_by_label)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (employee_id, input_hash) DO UPDATE SET
			title = excluded.title, last_action = excluded.last_action,
			uses = hr_document_log.uses + 1, updated_at = paie_now()`,
		strings.TrimSpace(record.EmployeeID), record.Kind, record.Title, hex.EncodeToString(sum[:]),
		record.InputJSON, record.Action, userID, label)
	if err != nil {
		return fmt.Errorf("journal des documents RH: %w", err)
	}
	return nil
}

// ---------- Period employee ----------

// GetPeriodEmployee returns one employee as saved in a month (frozen snapshot
// for a closed month).
func (store *Store) GetPeriodEmployee(ctx context.Context, period, id string) (payroll.Employee, error) {
	var employee payroll.Employee
	var profileJSON, variablesJSON, snapshotJSON string
	err := store.q().QueryRowContext(ctx, `SELECT `+periodEmployeeColumns+`
		FROM `+periodEmployeeFrom+`
		WHERE pe.period = ? AND pe.employee_id = ? AND `+periodEmployeeHeld, period, id).Scan(&employee.ID, &employee.FirstName, &employee.LastName,
		&employee.CIN, &employee.CNSS, &employee.RIB, &employee.DaysWorked, &employee.Dependants,
		&employee.GrossCentimes, &employee.ExemptCentimes, &employee.AdvanceCentimes,
		&employee.HireDate, &employee.JobTitle, &employee.SiteID, &profileJSON, &variablesJSON, &snapshotJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return payroll.Employee{}, errors.New("bulletin introuvable pour cette période")
	}
	if err != nil {
		return payroll.Employee{}, fmt.Errorf("lecture du bulletin: %w", err)
	}
	decodePeriodEmployee(&employee, period, profileJSON, variablesJSON, snapshotJSON)
	return employee, nil
}

// ---------- Timeline ----------

// Timeline kinds, also the tie-break order of events sharing a timestamp.
const (
	TimelineAdvance    = "advance"
	TimelineAttendance = "attendance"
	TimelineChange     = "change"
	TimelineDocument   = "document"
	TimelineHire       = "hire"
	TimelineLeave      = "leave"
	TimelinePayslip    = "payslip"
	TimelineTransfer   = "transfer"
)

// TimelineKinds lists every kind.
var TimelineKinds = []string{TimelinePayslip, TimelineDocument, TimelineLeave, TimelineAttendance,
	TimelineAdvance, TimelineHire, TimelineChange, TimelineTransfer}

// TimelineCursor is the position after which the next page starts. Events are
// ordered by (Key, Kind, Ref) descending; Key is "YYYY-MM-DD HH:MM:SS".
type TimelineCursor struct {
	Key  string
	Kind string
	Ref  string
}

// TimelineRow is one raw event; the meaning of the generic columns depends
// on Kind (see the source queries below).
type TimelineRow struct {
	Kind string
	Key  string
	Ref  string
	At   string
	A    string
	B    string
	C    string
	D    string
	E    string
	N1   int64
	N2   int64
	F1   float64
}

// Before reports whether row sorts after cursor (descending order).
func (row TimelineRow) Before(cursor TimelineCursor) bool {
	if row.Key != cursor.Key {
		return row.Key < cursor.Key
	}
	if row.Kind != cursor.Kind {
		return row.Kind < cursor.Kind
	}
	return row.Ref < cursor.Ref
}

// Less orders rows newest first.
func (row TimelineRow) Less(other TimelineRow) bool {
	return other.Before(TimelineCursor{Key: row.Key, Kind: row.Kind, Ref: row.Ref})
}

type timelineSource struct {
	kind  string
	inner string // selects key, ref, at, a, b, c, d, e, n1, n2, f1; one "?" = employee id
	args  int    // number of employee id placeholders in inner
}

// Every key is a 19-character "YYYY-MM-DD HH:MM:SS" text so sources compare.
const lastDayOfMonth = `to_char((%s || '-01')::date + interval '1 month' - interval '1 day', 'YYYY-MM-DD')`

var timelineSources = []timelineSource{
	// Payslips: a = period status, n1 = gross, n2 = advance.
	{TimelinePayslip, `SELECT ` + fmt.Sprintf(lastDayOfMonth, "pe.period") + ` || ' 23:59:59' AS key, pe.period AS ref, pe.period AS at,
		p.status AS a, ''::text AS b, ''::text AS c, ''::text AS d, ''::text AS e,
		pe.gross_centimes AS n1, pe.advance_centimes AS n2, 0::double precision AS f1
		FROM payroll_entries pe JOIN payroll_periods p ON p.period = pe.period ` + periodAliasJoin + `
		WHERE ` + periodLineOwner + ` = ? AND pe.period ~ '^[0-9]{4}-[0-9]{2}$'`, 1},
	// Advances and deductions (prêts, retenues): a = variables, b = snapshot, n1 = advance.
	{TimelineAdvance, `SELECT ` + fmt.Sprintf(lastDayOfMonth, "pe.period") + ` || ' 23:59:58' AS key, pe.period AS ref, pe.period AS at,
		pe.variables_json AS a, pe.snapshot_json AS b, ''::text AS c, ''::text AS d, ''::text AS e,
		pe.advance_centimes AS n1, 0::bigint AS n2, 0::double precision AS f1
		FROM payroll_entries pe ` + periodAliasJoin + `
		WHERE ` + periodLineOwner + ` = ? AND pe.period ~ '^[0-9]{4}-[0-9]{2}$'
		  AND (pe.advance_centimes > 0 OR pe.variables_json LIKE '%"deduction"%' OR pe.snapshot_json LIKE '%"deduction"%')`, 1},
	// HR documents: a = kind, b = title, c = last action, d = input, e = author, n1 = uses.
	{TimelineDocument, `SELECT created_at AS key, lpad(id::text, 20, '0') AS ref, created_at AS at,
		kind AS a, title AS b, last_action AS c, input_json AS d, created_by_label AS e,
		uses AS n1, 0::bigint AS n2, 0::double precision AS f1
		FROM hr_document_log WHERE employee_id = ?`, 1},
	// Leaves: a = type, b = end, c = status, d = note, f1 = days.
	{TimelineLeave, `SELECT start_date || ' 00:00:00' AS key, lpad(id::text, 20, '0') AS ref, start_date AS at,
		leave_type AS a, end_date AS b, status AS c, note AS d, ''::text AS e,
		0::bigint AS n1, 0::bigint AS n2, days AS f1
		FROM employee_leaves WHERE employee_id = ?`, 1},
	// Punches per month: a = first, b = last punch, n1 = punches, n2 = corrected.
	{TimelineAttendance, `SELECT max(replace(substr(occurred_at, 1, 19), 'T', ' ')) AS key,
		'p:' || substr(occurred_at, 1, 7) AS ref, substr(occurred_at, 1, 7) AS at,
		min(occurred_at) AS a, max(occurred_at) AS b, ''::text AS c, ''::text AS d, ''::text AS e,
		count(*)::bigint AS n1, sum(edited)::bigint AS n2, 0::double precision AS f1
		FROM attendance_punches WHERE employee_id = ? AND voided_at = '' AND held_month = '' GROUP BY substr(occurred_at, 1, 7)`, 1},
	// Navette codes per month: a = "CODE:n,CODE:n".
	{TimelineAttendance, `SELECT ` + fmt.Sprintf(lastDayOfMonth, "month") + ` || ' 23:59:57' AS key, 'n:' || month AS ref, month AS at,
		string_agg(code || ':' || n, ',' ORDER BY code) AS a, ''::text AS b, ''::text AS c, ''::text AS d, ''::text AS e,
		sum(n)::bigint AS n1, 0::bigint AS n2, 0::double precision AS f1
		FROM (SELECT month, code, count(*) AS n FROM navette_entries
			WHERE employee_id = ? AND code <> '' AND month ~ '^[0-9]{4}-[0-9]{2}$' GROUP BY month, code) codes
		GROUP BY month`, 1},
	// Hire date of the master record.
	{TimelineHire, `SELECT hire_date || ' 00:00:00' AS key, 'hire' AS ref, hire_date AS at,
		''::text AS a, ''::text AS b, ''::text AS c, ''::text AS d, ''::text AS e,
		0::bigint AS n1, 0::bigint AS n2, 0::double precision AS f1
		FROM employees WHERE id = ? AND hire_date ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}$'`, 1},
	// Exit date of the master record: a = exit reason.
	{TimelineHire, `SELECT (paie_profile(profile_json)->>'exitDate') || ' 23:59:59' AS key, 'exit' AS ref,
		paie_profile(profile_json)->>'exitDate' AS at,
		coalesce(paie_profile(profile_json)->>'exitReason', '') AS a, ''::text AS b, ''::text AS c, ''::text AS d, ''::text AS e,
		0::bigint AS n1, 0::bigint AS n2, 0::double precision AS f1
		FROM employees WHERE id = ? AND paie_exit_month(profile_json) <> ''`, 1},
	// Record creation: e = author.
	{TimelineHire, changeLogSource("create"), 1},
	// Field changes: a = changes JSON, e = author.
	{TimelineChange, changeLogSource("change"), 1},
	{TimelineTransfer, changeLogSource("transfer"), 1},
}

func changeLogSource(kind string) string {
	return `SELECT changed_at AS key, 'c:' || lpad(id::text, 20, '0') AS ref, changed_at AS at,
		changes_json AS a, ''::text AS b, ''::text AS c, ''::text AS d, changed_by_label AS e,
		0::bigint AS n1, 0::bigint AS n2, 0::double precision AS f1
		FROM employee_changes WHERE employee_id = ? AND kind = '` + kind + `'`
}

// EmployeeTimeline returns up to limit+1 events of the given kinds strictly
// after cursor (nil = from the newest), newest first. Each source is read
// with its own keyset bound and limit; only the monthly punch and navette
// summaries aggregate the employee's rows (one index range) before the bound.
func (store *Store) EmployeeTimeline(ctx context.Context, employeeID string, kinds []string, cursor *TimelineCursor, limit int) ([]TimelineRow, error) {
	wanted := map[string]bool{}
	for _, kind := range kinds {
		wanted[kind] = true
	}
	var rows []TimelineRow
	for _, source := range timelineSources {
		if !wanted[source.kind] {
			continue
		}
		where, args := "TRUE", []any{}
		for i := 0; i < source.args; i++ {
			args = append(args, employeeID)
		}
		if cursor != nil {
			switch {
			case source.kind < cursor.Kind:
				where = `key COLLATE "C" <= ?`
				args = append(args, cursor.Key)
			case source.kind > cursor.Kind:
				where = `key COLLATE "C" < ?`
				args = append(args, cursor.Key)
			default:
				where = `(key COLLATE "C" < ? OR (key = ? AND ref COLLATE "C" < ?))`
				args = append(args, cursor.Key, cursor.Key, cursor.Ref)
			}
		}
		args = append(args, limit+1)
		query := `SELECT key, ref, at, a, b, c, d, e, n1, n2, f1 FROM (` + source.inner + `) s
			WHERE length(key) = 19 AND ` + where + ` ORDER BY key COLLATE "C" DESC, ref COLLATE "C" DESC LIMIT ?`
		result, err := store.q().QueryContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("historique du salarié (%s): %w", source.kind, err)
		}
		for result.Next() {
			row := TimelineRow{Kind: source.kind}
			if err := result.Scan(&row.Key, &row.Ref, &row.At, &row.A, &row.B, &row.C, &row.D, &row.E, &row.N1, &row.N2, &row.F1); err != nil {
				result.Close()
				return nil, fmt.Errorf("historique du salarié (%s): %w", source.kind, err)
			}
			rows = append(rows, row)
		}
		if err := result.Close(); err != nil {
			return nil, err
		}
		if err := result.Err(); err != nil {
			return nil, err
		}
	}
	sortTimeline(rows)
	if len(rows) > limit+1 {
		rows = rows[:limit+1]
	}
	return rows, nil
}

func sortTimeline(rows []TimelineRow) {
	sort.Slice(rows, func(i, j int) bool { return rows[i].Less(rows[j]) })
}
