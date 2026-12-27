// Package store provides disk-backed employee storage for large payrolls.
package store

import (
	"bufio"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/mavalid"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

const (
	maxPageSize = 200
)

// Store keeps payroll data on disk and exposes bounded pages to Wails.
type Store struct {
	db          *sql.DB
	configFiles func() map[string]json.RawMessage // see SetConfigFiles
	// installationGuard: see SetInstallationGuard (matricule.go).
	installationGuard func(ctx context.Context, code string) error
	// userLimit: see SetUserLimit (users_limit.go).
	userLimit func() int
	// live memoises the engine results of draft entries (live_calc_cache.go).
	live liveCalcMemo
	// mcpSQL: the restricted roles of the MCP SQL tools (mcp_sql_roles.go).
	mcpSQL mcpSQLAccess
}

type Page struct {
	Items      []payroll.Employee `json:"items"`
	NextCursor string             `json:"nextCursor"`
	Total      int64              `json:"total"`
}

type ImportStats struct {
	Imported int64    `json:"imported"`
	Rejected int64    `json:"rejected"`
	Errors   []string `json:"errors"`
	// Warnings lists the non-blocking notices of imported rows (odd phone, RIB
	// key, truncated text…): the row is kept, the notice surfaced.
	Warnings   []string `json:"warnings"`
	DurationMS int64    `json:"durationMs"`
}

// Open connects to the PostgreSQL database dsn and creates or upgrades the schema.
func Open(dsn string) (*Store, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, errors.New("connexion PostgreSQL non configurée")
	}
	db, err := openPostgres(dsn)
	if err != nil {
		return nil, err
	}
	// One connection, as with SQLite: operations stay serialised exactly as
	// before (the desktop app has a single writer).
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("connexion PostgreSQL: %w", err)
	}
	store := &Store{db: db}
	if err := store.prepareWithRetry(); err != nil {
		_ = db.Close()
		return nil, err
	}
	store.resumeStaleDrafts() // a recompute of the open months left unfinished
	return store, nil
}

// prepareWithRetry retries schema setup when PostgreSQL aborts it as a
// deadlock victim or on a lock timeout (another session held the tables).
func (store *Store) prepareWithRetry() error {
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		if err = store.prepare(); err == nil || !retryableLockError(err) {
			return err
		}
		time.Sleep(time.Duration(200*(attempt+1)) * time.Millisecond)
	}
	return err
}

func retryableLockError(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "40P01" || pgErr.Code == "55P03" || pgErr.Code == "40001")
}

// addedColumn parses "ALTER TABLE t ADD COLUMN IF NOT EXISTS c ..." statements.
func addedColumn(statement string) (table, column string, ok bool) {
	fields := strings.Fields(statement)
	if len(fields) < 9 || !strings.EqualFold(fields[0], "ALTER") || !strings.EqualFold(fields[1], "TABLE") ||
		!strings.EqualFold(fields[3], "ADD") || !strings.EqualFold(fields[4], "COLUMN") ||
		!strings.EqualFold(fields[5], "IF") || !strings.EqualFold(fields[6], "NOT") || !strings.EqualFold(fields[7], "EXISTS") {
		return "", "", false
	}
	return fields[2], fields[8], true
}

// Ping checks the pooled connection (the PostgreSQL watchdog's probe).
func (store *Store) Ping(ctx context.Context) error {
	return store.db.PingContext(ctx)
}

func (store *Store) Close() error {
	return store.db.Close()
}

func (store *Store) Upsert(ctx context.Context, employee payroll.Employee) error {
	if issues := payroll.Validate(employee); len(issues) > 0 {
		return fmt.Errorf("%s: %s", issues[0].Field, issues[0].Message)
	}
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("enregistrement salarié: %w", err)
	}
	defer tx.Rollback()
	// The stored gross is computed with the prime d'ancienneté choice that
	// reconcileSeniority will store (fiche choice, else the company setting).
	if employee, err = withResolvedSeniority(ctx, tx, employee); err != nil {
		return err
	}
	employee = withComputedGross(employee)
	if err := upsertInTx(ctx, tx, employee); err != nil {
		return err
	}
	return tx.Commit()
}

// upsertInTx is Upsert inside tx (employee already validated and computed).
func upsertInTx(ctx context.Context, tx *Tx, employee payroll.Employee) error {
	if err := checkUniqueIdentifiers(ctx, tx, employee); err != nil {
		return err
	}
	before, existed, err := masterInTx(ctx, tx, employee.ID)
	if err != nil {
		return err
	}
	employee.PersonUID = resolvePersonUID(before.PersonUID, employee.PersonUID)
	if _, err := tx.ExecContext(ctx, upsertSQL, employeeArgs(employee)...); err != nil {
		return fmt.Errorf("enregistrement salarié: %w", err)
	}
	if _, err := tx.ExecContext(ctx, profileOverwriteSQL, encodeProfileJSON(employee), strings.TrimSpace(employee.ID)); err != nil {
		return fmt.Errorf("enregistrement fiche salarié: %w", err)
	}
	if _, err := reconcileSeniority(ctx, tx, strings.TrimSpace(employee.ID)); err != nil {
		return err
	}
	if err := journalEmployeeSave(ctx, tx, before, existed, employee.ID); err != nil {
		return err
	}
	// A change of contractual terms on the master record applies to the months
	// still in preparation; closed months keep their snapshot.
	rows, err := tx.QueryContext(ctx, `SELECT pe.period FROM payroll_entries pe
		JOIN payroll_periods p ON p.period = pe.period AND p.status = 'draft'
		WHERE pe.employee_id = ?`, strings.TrimSpace(employee.ID))
	if err != nil {
		return fmt.Errorf("mise à jour des mois en préparation: %w", err)
	}
	var drafts []string
	for rows.Next() {
		var period string
		if err := rows.Scan(&period); err != nil {
			rows.Close()
			return err
		}
		drafts = append(drafts, period)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	// An exit leaves the employee out of the draft months after the exit
	// month (closed months keep their payslips).
	exitMonth := employee.ExitMonth()
	for _, period := range drafts {
		if exitMonth != "" && period > exitMonth {
			if _, err := tx.ExecContext(ctx, `DELETE FROM payroll_entries WHERE period = ? AND employee_id = ?`,
				period, strings.TrimSpace(employee.ID)); err != nil {
				return fmt.Errorf("sortie du salarié: %w", err)
			}
			continue
		}
		if err := refreshPeriodEntries(ctx, tx, period, true, false, employee.ID); err != nil {
			return err
		}
	}
	return nil
}

// ErrEmployeeHasPayroll refuses deleting an employee whose payslips are
// recorded (employeeHasPayslips, employee_scope.go).
var ErrEmployeeHasPayroll = errors.New("Ce salarié a des bulletins enregistrés : il ne peut pas être supprimé. Utilisez la date de sortie.")

// isForeignKeyViolation reports a PostgreSQL foreign_key_violation (SQLSTATE 23503).
func isForeignKeyViolation(err error) bool {
	return hasSQLState(err, "23503")
}

// isUniqueViolation reports a PostgreSQL unique_violation (SQLSTATE 23505).
func isUniqueViolation(err error) bool {
	return hasSQLState(err, "23505")
}

func hasSQLState(err error, code string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == code
}

func (store *Store) Delete(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("matricule vide")
	}
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("suppression salarié: %w", err)
	}
	defer tx.Rollback()
	if held, err := employeeHasPayslips(ctx, tx, id); err != nil {
		return err
	} else if held {
		return ErrEmployeeHasPayroll
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM employees WHERE id = ?`, id)
	if isForeignKeyViolation(err) {
		return ErrEmployeeHasPayroll
	}
	if err != nil {
		return fmt.Errorf("suppression salarié: %w", err)
	}
	if affected, err := result.RowsAffected(); err == nil && affected == 0 {
		return errors.New("salarié introuvable")
	}
	// The history journals go with the employee: a matricule reused later
	// must not show the previous person's changes or documents.
	if err := deleteEmployeeJournals(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

// List uses keyset pagination, so page cost stays stable as the table grows.
func (store *Store) List(ctx context.Context, cursor, prefix string, limit int) (Page, error) {
	return store.ListInSites(ctx, cursor, prefix, limit, nil)
}

// siteClause restricts a query to the given sites (nil = every site).
func siteClause(column string, sites []string) (string, []any) {
	if sites == nil {
		return "", nil
	}
	if len(sites) == 0 {
		return " AND FALSE", nil
	}
	args := make([]any, len(sites))
	for i, site := range sites {
		args[i] = site
	}
	return " AND " + column + " IN (?" + strings.Repeat(",?", len(sites)-1) + ")", args
}

// ListInSites is List restricted to employees of the given sites (nil = all).
func (store *Store) ListInSites(ctx context.Context, cursor, prefix string, limit int, sites []string) (Page, error) {
	if limit <= 0 || limit > maxPageSize {
		limit = 50
	}
	prefix = strings.ToUpper(strings.TrimSpace(prefix))
	query := `SELECT id, first_name, last_name, cin, cnss, rib, days_worked, dependants,
		gross_centimes, exempt_centimes, advance_centimes, hire_date, job_title, site_id, profile_json
		FROM employees WHERE id > ?`
	args := []any{cursor}
	siteSQL, siteArgs := siteClause("site_id", sites)
	query += siteSQL
	args = append(args, siteArgs...)
	if prefix != "" {
		query += ` AND (id ILIKE ? ESCAPE '' OR search_last_name ILIKE ? ESCAPE '' OR cnss ILIKE ? ESCAPE '')`
		needle := prefix + "%"
		args = append(args, needle, needle, needle)
	}
	query += ` ORDER BY id LIMIT ?`
	args = append(args, limit+1)

	rows, err := store.q().QueryContext(ctx, query, args...)
	if err != nil {
		return Page{}, fmt.Errorf("lecture salariés: %w", err)
	}
	defer rows.Close()

	items := make([]payroll.Employee, 0, limit)
	for rows.Next() {
		var employee payroll.Employee
		var profileJSON string
		if err := rows.Scan(
			&employee.ID,
			&employee.FirstName,
			&employee.LastName,
			&employee.CIN,
			&employee.CNSS,
			&employee.RIB,
			&employee.DaysWorked,
			&employee.Dependants,
			&employee.GrossCentimes,
			&employee.ExemptCentimes,
			&employee.AdvanceCentimes,
			&employee.HireDate,
			&employee.JobTitle,
			&employee.SiteID,
			&profileJSON,
		); err != nil {
			return Page{}, fmt.Errorf("décodage salarié: %w", err)
		}
		applyProfileJSON(&employee, profileJSON)
		items = append(items, employee)
	}
	if err := rows.Err(); err != nil {
		return Page{}, fmt.Errorf("parcours salariés: %w", err)
	}

	var nextCursor string
	if len(items) > limit {
		nextCursor = items[limit-1].ID
		items = items[:limit]
	}
	var total int64
	if err := store.q().QueryRowContext(ctx, `SELECT COUNT(*) FROM employees WHERE TRUE`+siteSQL, siteArgs...).Scan(&total); err != nil {
		return Page{}, fmt.Errorf("comptage salariés: %w", err)
	}
	return Page{Items: items, NextCursor: nextCursor, Total: total}, nil
}

// WalkPayroll calculates rows one at a time in key order. The callback must not
// retain rows indefinitely; this contract keeps memory usage independent of size.
func (store *Store) WalkPayroll(ctx context.Context, yield func(payroll.Result) error) error {
	rows, err := store.q().QueryContext(ctx, `SELECT id, first_name, last_name, cin, cnss, rib,
		days_worked, dependants, gross_centimes, exempt_centimes, advance_centimes, hire_date, job_title, site_id, profile_json
		FROM employees ORDER BY id`)
	if err != nil {
		return fmt.Errorf("parcours de la paie: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var employee payroll.Employee
		var profileJSON string
		if err := rows.Scan(
			&employee.ID, &employee.FirstName, &employee.LastName, &employee.CIN, &employee.CNSS,
			&employee.RIB, &employee.DaysWorked, &employee.Dependants, &employee.GrossCentimes,
			&employee.ExemptCentimes, &employee.AdvanceCentimes, &employee.HireDate, &employee.JobTitle,
			&employee.SiteID, &profileJSON,
		); err != nil {
			return fmt.Errorf("décodage de la paie: %w", err)
		}
		applyProfileJSON(&employee, profileJSON)
		result, err := payroll.Calculate(employee)
		if err != nil {
			return fmt.Errorf("calcul %s: %w", employee.ID, err)
		}
		if err := yield(result); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("parcours de la paie: %w", err)
	}
	return nil
}

// ImportCSV streams records in one transaction (all or nothing: an import
// interrupted by an error, a crash or a kill leaves no partial state); it
// never loads the file in memory: only rows without a matricule wait until
// the end, to be numbered in hire-date order.
func (store *Store) ImportCSV(ctx context.Context, reader io.Reader) (ImportStats, error) {
	startedAt := time.Now()
	reader, err := csvUTF8Reader(reader)
	if err != nil {
		return ImportStats{}, err
	}
	buffered := bufio.NewReaderSize(reader, 64*1024)
	csvReader := csv.NewReader(buffered)
	csvReader.Comma = employeeCSVDelimiter(buffered)
	csvReader.ReuseRecord = true
	csvReader.FieldsPerRecord = -1

	header, err := csvReader.Read()
	if err != nil {
		return ImportStats{}, csvHeaderError(err)
	}
	if len(header) > 0 {
		header[0] = strings.TrimPrefix(header[0], "\uFEFF")
	}
	columns, err := mapColumns(header, csvReader.Comma)
	if err != nil {
		return ImportStats{}, err
	}
	// Read before the transaction holds the only pooled connection.
	numbering, err := store.newImportNumbering(ctx)
	if err != nil {
		return ImportStats{}, err
	}

	transaction, statement, err := store.importTransaction(ctx)
	if err != nil {
		return ImportStats{}, err
	}
	defer statement.Close()
	defer transaction.Rollback()

	stats := ImportStats{Errors: []string{}}
	seen := map[string]int{} // matricule → file line of its first row
	var pending []importPending
	write := func(employee payroll.Employee, line int, rowWarnings []string) error {
		for _, warning := range rowWarnings {
			stats.addWarning(fmt.Sprintf("ligne %d: %s", line, warning))
		}
		stats.warnDuplicate(seen, employee.ID, line)
		employee.PersonUID = newPersonUID() // kept only when the row has none yet (importUpsertSQL)
		if _, execErr := statement.ExecContext(ctx, employeeArgs(employee)...); execErr != nil {
			return fmt.Errorf("import ligne %d: %w", line, execErr)
		}
		stats.Imported++
		return nil
	}
	for {
		record, readErr := csvReader.Read()
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			stats.Rejected++
			stats.addError(csvReadError(readErr))
			continue
		}
		line, _ := csvReader.FieldPos(0) // file line (quoted fields may span lines)
		employee, rowWarnings, parseErr := employeeFromRecord(record, columns)
		parseErr = importGate(ctx, &employee, parseErr)
		if parseErr == nil {
			parseErr = numbering.resolveSite(&employee)
		}
		if parseErr != nil {
			stats.Rejected++
			stats.addError(fmt.Sprintf("ligne %d: %v", line, parseErr))
			continue
		}
		known, identifyErr := numbering.identify(ctx, transaction, &employee)
		if identifyErr != nil {
			stats.Rejected++
			stats.addError(fmt.Sprintf("ligne %d: %v", line, identifyErr))
			continue
		}
		if !known {
			// Numbered after the whole file is read, oldest hire first.
			pending = append(pending, importPending{employee: employee, line: line, warnings: rowWarnings})
			continue
		}
		if err := write(employee, line, rowWarnings); err != nil {
			return stats, err
		}
	}
	sortImportPending(pending)
	for _, row := range pending {
		if assignErr := numbering.assign(ctx, transaction, &row.employee); assignErr != nil {
			stats.Rejected++
			stats.addError(fmt.Sprintf("ligne %d: %v", row.line, assignErr))
			continue
		}
		if err := write(row.employee, row.line, row.warnings); err != nil {
			return stats, err
		}
	}
	if err := statement.Close(); err != nil {
		return stats, fmt.Errorf("finalisation import: %w", err)
	}
	if err := transaction.Commit(); err != nil {
		return stats, fmt.Errorf("validation import: %w", err)
	}
	// New fiches follow the company's prime d'ancienneté setting.
	store.alignSeniorityAfterImport(ctx, &stats)
	stats.DurationMS = time.Since(startedAt).Milliseconds()
	return stats, nil
}

// ImportCSVForPeriod streams a large employee file into the unique employee
// register and the selected draft month in one transaction (all or nothing).
func (store *Store) ImportCSVForPeriod(ctx context.Context, period string, reader io.Reader) (ImportStats, error) {
	startedAt := time.Now()
	reader, err := csvUTF8Reader(reader)
	if err != nil {
		return ImportStats{}, err
	}
	buffered := bufio.NewReaderSize(reader, 64*1024)
	csvReader := csv.NewReader(buffered)
	csvReader.Comma = employeeCSVDelimiter(buffered)
	csvReader.ReuseRecord = true
	csvReader.FieldsPerRecord = -1
	header, err := csvReader.Read()
	if err != nil {
		return ImportStats{}, csvHeaderError(err)
	}
	if len(header) > 0 {
		header[0] = strings.TrimPrefix(header[0], "\uFEFF")
	}
	columns, err := mapColumns(header, csvReader.Comma)
	if err != nil {
		return ImportStats{}, err
	}
	// Read before a batch holds the only pooled connection.
	numbering, err := store.newImportNumbering(ctx)
	if err != nil {
		return ImportStats{}, err
	}

	var transaction *Tx
	var employeeStatement, periodStatement *sql.Stmt
	openBatch := func() error {
		transaction, err = store.q().BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if err = requireDraftPeriod(ctx, transaction, period); err != nil {
			_ = transaction.Rollback()
			transaction = nil
			return err
		}
		employeeStatement, err = transaction.PrepareContext(ctx, importUpsertSQL)
		if err != nil {
			_ = transaction.Rollback()
			transaction = nil
			return err
		}
		periodStatement, err = transaction.PrepareContext(ctx, upsertPeriodEntrySQL)
		if err != nil {
			_ = employeeStatement.Close()
			_ = transaction.Rollback()
			transaction = nil
			return err
		}
		return nil
	}
	commitBatch := func() error {
		if err := employeeStatement.Close(); err != nil {
			return err
		}
		if err := periodStatement.Close(); err != nil {
			return err
		}
		if err := transaction.Commit(); err != nil {
			return err
		}
		transaction = nil
		return nil
	}
	if err := openBatch(); err != nil {
		return ImportStats{}, fmt.Errorf("début import mensuel: %w", err)
	}
	defer func() {
		if transaction != nil {
			_ = transaction.Rollback()
		}
	}()

	stats := ImportStats{Errors: []string{}}
	seen := map[string]int{} // matricule → file line of its first row
	var pending []importPending
	write := func(employee payroll.Employee, line int, rowWarnings []string) error {
		for _, warning := range rowWarnings {
			stats.addWarning(fmt.Sprintf("ligne %d: %s", line, warning))
		}
		stats.warnDuplicate(seen, employee.ID, line)
		employee.PersonUID = newPersonUID() // kept only when the row has none yet (importUpsertSQL)
		if _, err := employeeStatement.ExecContext(ctx, employeeArgs(employee)...); err != nil {
			return fmt.Errorf("import salarié ligne %d: %w", line, err)
		}
		if _, err := periodStatement.ExecContext(ctx, period, employee.ID, employee.DaysWorked,
			employee.Dependants, employee.GrossCentimes, employee.ExemptCentimes, employee.AdvanceCentimes); err != nil {
			return fmt.Errorf("import paie ligne %d: %w", line, err)
		}
		stats.Imported++
		return nil
	}
	for {
		record, readErr := csvReader.Read()
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			stats.Rejected++
			stats.addError(csvReadError(readErr))
			continue
		}
		line, _ := csvReader.FieldPos(0) // file line (quoted fields may span lines)
		employee, rowWarnings, parseErr := employeeFromRecord(record, columns)
		parseErr = importGate(ctx, &employee, parseErr)
		if parseErr == nil {
			parseErr = numbering.resolveSite(&employee)
		}
		if parseErr != nil {
			stats.Rejected++
			stats.addError(fmt.Sprintf("ligne %d: %v", line, parseErr))
			continue
		}
		known, identifyErr := numbering.identify(ctx, transaction, &employee)
		if identifyErr != nil {
			stats.Rejected++
			stats.addError(fmt.Sprintf("ligne %d: %v", line, identifyErr))
			continue
		}
		if !known {
			// Numbered after the whole file is read, oldest hire first.
			pending = append(pending, importPending{employee: employee, line: line, warnings: rowWarnings})
			continue
		}
		if err := write(employee, line, rowWarnings); err != nil {
			return stats, err
		}
	}
	sortImportPending(pending)
	for _, row := range pending {
		if assignErr := numbering.assign(ctx, transaction, &row.employee); assignErr != nil {
			stats.Rejected++
			stats.addError(fmt.Sprintf("ligne %d: %v", row.line, assignErr))
			continue
		}
		if err := write(row.employee, row.line, row.warnings); err != nil {
			return stats, err
		}
	}
	if err := commitBatch(); err != nil {
		return stats, fmt.Errorf("validation import: %w", err)
	}
	store.alignSeniorityAfterImport(ctx, &stats)
	stats.DurationMS = time.Since(startedAt).Milliseconds()
	return stats, nil
}

// schemaLockKey serialises schema setup between processes (pg_advisory_xact_lock).
const schemaLockKey int64 = 0x5061_6965_4d61_726f // "PaieMaro"

// prepare creates or upgrades the schema. Every statement is idempotent and
// runs at each start inside one transaction holding an advisory lock.
func (store *Store) prepare() error {
	ctx := context.Background()
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("initialisation base: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(?)`, schemaLockKey); err != nil {
		return fmt.Errorf("verrou de migration: %w", err)
	}
	// SQLite's paie_now() text format (UTC, to the second), kept for
	// every *_at column so stored values and comparisons stay unchanged.
	if _, err := tx.ExecContext(ctx, `CREATE OR REPLACE FUNCTION paie_now() RETURNS text
		LANGUAGE sql STABLE AS $$ SELECT to_char(statement_timestamp() AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS') $$`); err != nil {
		return fmt.Errorf("initialisation base: %w", err)
	}
	// SQLite's unixepoch(text): seconds since 1970 for an ISO-8601 time (UTC when
	// no offset is given), NULL when the text is not a time.
	if _, err := tx.ExecContext(ctx, `CREATE OR REPLACE FUNCTION paie_unixepoch(value text) RETURNS bigint
		LANGUAGE plpgsql STABLE SET timezone = 'UTC' AS $$
		BEGIN
			RETURN floor(extract(epoch FROM value::timestamptz));
		EXCEPTION WHEN others THEN
			RETURN NULL;
		END $$`); err != nil {
		return fmt.Errorf("initialisation base: %w", err)
	}
	statements := []string{
		`CREATE TABLE IF NOT EXISTS employees (
			id TEXT PRIMARY KEY,
			first_name TEXT NOT NULL,
			last_name TEXT NOT NULL,
			search_last_name TEXT NOT NULL,
			cin TEXT NOT NULL,
			cnss TEXT NOT NULL,
			rib TEXT NOT NULL,
			days_worked BIGINT NOT NULL,
			dependants BIGINT NOT NULL,
			gross_centimes BIGINT NOT NULL,
			exempt_centimes BIGINT NOT NULL,
			advance_centimes BIGINT NOT NULL,
			hire_date TEXT NOT NULL DEFAULT '',
			job_title TEXT NOT NULL DEFAULT '',
			site_id TEXT NOT NULL DEFAULT 'SITE-01',
			profile_json TEXT NOT NULL DEFAULT '{}',
			updated_at TEXT NOT NULL DEFAULT paie_now()
		)`,
		`CREATE INDEX IF NOT EXISTS employees_last_name_idx ON employees(search_last_name, id)`,
		`CREATE INDEX IF NOT EXISTS employees_cnss_idx ON employees(cnss, id)`,
		`CREATE TABLE IF NOT EXISTS users (
			id BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY,
			username TEXT NOT NULL,
			display_name TEXT NOT NULL,
			role TEXT NOT NULL CHECK(role IN ('admin', 'manager')),
			password_hash TEXT NOT NULL,
			enabled BIGINT NOT NULL DEFAULT 1 CHECK(enabled IN (0, 1)),
			created_at TEXT NOT NULL DEFAULT paie_now(),
			updated_at TEXT NOT NULL DEFAULT paie_now(),
			last_login_at TEXT
		)`,
		`CREATE INDEX IF NOT EXISTS users_role_enabled_idx ON users(role, enabled)`,
		`CREATE TABLE IF NOT EXISTS payroll_periods (
			period TEXT PRIMARY KEY,
			status TEXT NOT NULL DEFAULT 'draft' CHECK(status IN ('draft', 'closed')),
			copied_from TEXT,
			created_at TEXT NOT NULL DEFAULT paie_now(),
			updated_at TEXT NOT NULL DEFAULT paie_now(),
			closed_at TEXT,
			FOREIGN KEY(copied_from) REFERENCES payroll_periods(period) ON DELETE SET NULL
		)`,
		`CREATE TABLE IF NOT EXISTS payroll_entries (
			period TEXT NOT NULL,
			employee_id TEXT NOT NULL,
			days_worked BIGINT NOT NULL,
			dependants BIGINT NOT NULL,
			gross_centimes BIGINT NOT NULL,
			exempt_centimes BIGINT NOT NULL,
			advance_centimes BIGINT NOT NULL,
			updated_at TEXT NOT NULL DEFAULT paie_now(),
			PRIMARY KEY(period, employee_id),
			FOREIGN KEY(period) REFERENCES payroll_periods(period) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS payroll_entries_employee_idx ON payroll_entries(employee_id, period)`,
		`CREATE TABLE IF NOT EXISTS attendance_devices (
			id BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY,
			name TEXT NOT NULL,
			model TEXT NOT NULL,
			protocol TEXT NOT NULL CHECK(protocol IN ('standalone', 'adms', 'biotime')),
			transport TEXT NOT NULL DEFAULT 'lan' CHECK(transport IN ('lan', 'wireguard')),
			serial_number TEXT NOT NULL DEFAULT '',
			host TEXT NOT NULL,
			port BIGINT NOT NULL CHECK(port BETWEEN 1 AND 65535),
			enabled BIGINT NOT NULL DEFAULT 1 CHECK(enabled IN (0, 1)),
			last_status TEXT NOT NULL DEFAULT 'never',
			last_checked_at TEXT,
			created_at TEXT NOT NULL DEFAULT paie_now(),
			updated_at TEXT NOT NULL DEFAULT paie_now(),
			UNIQUE(host, port)
		)`,
		`CREATE TABLE IF NOT EXISTS attendance_employee_links (
			device_id BIGINT NOT NULL,
			employee_id TEXT NOT NULL,
			device_user_id TEXT NOT NULL,
			PRIMARY KEY(device_id, employee_id),
			UNIQUE(device_id, device_user_id),
			FOREIGN KEY(device_id) REFERENCES attendance_devices(id) ON DELETE CASCADE,
			FOREIGN KEY(employee_id) REFERENCES employees(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS attendance_punches (
			id BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY,
			device_id BIGINT,
			employee_id TEXT,
			device_user_id TEXT NOT NULL DEFAULT '',
			external_id TEXT,
			occurred_at TEXT NOT NULL,
			direction TEXT NOT NULL CHECK(direction IN ('entry', 'exit', 'unknown')),
			verification TEXT NOT NULL CHECK(verification IN ('face', 'fingerprint', 'card', 'password', 'manual', 'other')),
			source TEXT NOT NULL CHECK(source IN ('device', 'manual')),
			note TEXT NOT NULL DEFAULT '',
			edited BIGINT NOT NULL DEFAULT 0 CHECK(edited IN (0, 1)),
			created_at TEXT NOT NULL DEFAULT paie_now(),
			updated_at TEXT NOT NULL DEFAULT paie_now(),
			UNIQUE(device_id, external_id),
			FOREIGN KEY(device_id) REFERENCES attendance_devices(id) ON DELETE SET NULL,
			FOREIGN KEY(employee_id) REFERENCES employees(id) ON DELETE SET NULL
		)`,
		`CREATE INDEX IF NOT EXISTS attendance_punches_time_idx ON attendance_punches(occurred_at DESC, id DESC)`,
		`CREATE INDEX IF NOT EXISTS attendance_punches_employee_time_idx ON attendance_punches(employee_id, occurred_at DESC, id DESC)`,
		`CREATE INDEX IF NOT EXISTS attendance_punches_device_time_idx ON attendance_punches(device_id, occurred_at DESC, id DESC)`,
		`CREATE TABLE IF NOT EXISTS attendance_punch_changes (
			id BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY,
			punch_id BIGINT NOT NULL,
			action TEXT NOT NULL CHECK(action IN ('create', 'edit')),
			reason TEXT NOT NULL,
			changed_by BIGINT NOT NULL,
			before_json TEXT NOT NULL,
			after_json TEXT NOT NULL,
			changed_at TEXT NOT NULL DEFAULT paie_now(),
			FOREIGN KEY(punch_id) REFERENCES attendance_punches(id) ON DELETE CASCADE,
			FOREIGN KEY(changed_by) REFERENCES users(id) ON DELETE RESTRICT
		)`,
		`CREATE INDEX IF NOT EXISTS attendance_punch_changes_punch_idx ON attendance_punch_changes(punch_id, id DESC)`,
		`CREATE TABLE IF NOT EXISTS attendance_sync_state (
			device_id BIGINT PRIMARY KEY,
			last_synced_at TEXT,
			last_error TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL DEFAULT paie_now(),
			FOREIGN KEY(device_id) REFERENCES attendance_devices(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS attendance_holidays (
			date TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			kind TEXT NOT NULL CHECK(kind IN ('national', 'religious', 'company')),
			paid BIGINT NOT NULL CHECK(paid IN (0, 1)),
			premium_basis_points BIGINT NOT NULL CHECK(premium_basis_points BETWEEN 0 AND 50000),
			status TEXT NOT NULL CHECK(status IN ('confirmed', 'provisional')),
			source TEXT NOT NULL,
			updated_at TEXT NOT NULL DEFAULT paie_now()
		)`,
		`CREATE TABLE IF NOT EXISTS attendance_work_policy (
			id BIGINT PRIMARY KEY CHECK(id = 1),
			sector TEXT NOT NULL CHECK(sector IN ('non_agricultural', 'agricultural')),
			weekly_minutes BIGINT NOT NULL CHECK(weekly_minutes BETWEEN 1 AND 10080),
			day_start TEXT NOT NULL,
			day_end TEXT NOT NULL,
			break_minutes BIGINT NOT NULL CHECK(break_minutes BETWEEN 0 AND 720),
			grace_minutes BIGINT NOT NULL CHECK(grace_minutes BETWEEN 0 AND 180),
			day_premium_basis_points BIGINT NOT NULL,
			night_premium_basis_points BIGINT NOT NULL,
			rest_day_premium_basis_points BIGINT NOT NULL,
			rest_night_premium_basis_points BIGINT NOT NULL,
			rules_version TEXT NOT NULL,
			updated_at TEXT NOT NULL DEFAULT paie_now()
		)`,
		`CREATE TABLE IF NOT EXISTS employee_leaves (
			id BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY,
			employee_id TEXT NOT NULL REFERENCES employees(id) ON DELETE CASCADE,
			leave_type TEXT NOT NULL CHECK(leave_type IN ('conge_paye', 'maladie', 'maternite', 'exceptionnel', 'sans_solde')),
			start_date TEXT NOT NULL,
			end_date TEXT NOT NULL,
			days DOUBLE PRECISION NOT NULL CHECK(days > 0),
			status TEXT NOT NULL DEFAULT 'approved' CHECK(status IN ('pending', 'approved', 'rejected')),
			note TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT paie_now()
		)`,
		`CREATE INDEX IF NOT EXISTS employee_leaves_emp_idx ON employee_leaves(employee_id, start_date DESC)`,
		`CREATE TABLE IF NOT EXISTS sites (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			address TEXT NOT NULL DEFAULT '',
			cnss_affiliate TEXT NOT NULL DEFAULT '',
			rib TEXT NOT NULL DEFAULT '',
			is_local BIGINT NOT NULL DEFAULT 0 CHECK(is_local IN (0, 1)),
			sync_endpoint TEXT NOT NULL DEFAULT '',
			sync_token TEXT NOT NULL DEFAULT '',
			use_wireguard BIGINT NOT NULL DEFAULT 1 CHECK(use_wireguard IN (0, 1)),
			enabled BIGINT NOT NULL DEFAULT 1 CHECK(enabled IN (0, 1)),
			last_sync_at TEXT NOT NULL DEFAULT '',
			last_sync_status TEXT NOT NULL DEFAULT 'never',
			updated_at TEXT NOT NULL DEFAULT paie_now()
		)`,
		`INSERT INTO sites (id, name, address, is_local, use_wireguard, enabled)
		 VALUES ('SITE-01', 'Siège principal', '', 1, 1, 1) ON CONFLICT (id) DO NOTHING`,
		`CREATE TABLE IF NOT EXISTS navette_entries (
			site_id TEXT NOT NULL DEFAULT 'SITE-01',
			month TEXT NOT NULL,
			employee_id TEXT NOT NULL REFERENCES employees(id) ON DELETE CASCADE,
			day BIGINT NOT NULL CHECK(day BETWEEN 1 AND 31),
			code TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL DEFAULT paie_now(),
			PRIMARY KEY (month, employee_id, day)
		)`,
		`CREATE TABLE IF NOT EXISTS app_settings (
			key TEXT PRIMARY KEY,
			value_json TEXT NOT NULL,
			updated_at TEXT NOT NULL DEFAULT paie_now()
		)`,
		// Relay sync (internal/relaysync): applied-chain cursor and unsent changes.
		`CREATE TABLE IF NOT EXISTS relay_cursor (
			room_id TEXT PRIMARY KEY,
			seq BIGINT NOT NULL,
			hash TEXT NOT NULL,
			updated_at TEXT NOT NULL DEFAULT paie_now()
		)`,
		`CREATE TABLE IF NOT EXISTS relay_outbox (
			id BIGSERIAL PRIMARY KEY,
			room_id TEXT NOT NULL,
			scope TEXT NOT NULL,
			change_json TEXT NOT NULL,
			created_at TEXT NOT NULL DEFAULT paie_now()
		)`,
		`CREATE INDEX IF NOT EXISTS relay_outbox_room ON relay_outbox (room_id, id)`,
		// merge_key: record of a save queued while sync is off; a later save
		// of the same record is merged into that row (relaysync Enqueue).
		`ALTER TABLE relay_outbox ADD COLUMN IF NOT EXISTS merge_key TEXT NOT NULL DEFAULT ''`,
		// Batch (payload) id given to rows before their first send and reused
		// on every retry: a lost answer never publishes them twice.
		`ALTER TABLE relay_outbox ADD COLUMN IF NOT EXISTS batch_id TEXT NOT NULL DEFAULT ''`,
		`CREATE INDEX IF NOT EXISTS relay_outbox_merge ON relay_outbox (room_id, merge_key) WHERE merge_key <> ''`,
		`ALTER TABLE relay_cursor ADD COLUMN IF NOT EXISTS epoch BIGINT NOT NULL DEFAULT 0`,
		// Group-wide identities of synchronised rows whose local key is a
		// BIGINT identity (leaves, punches, punch corrections).
		`ALTER TABLE employee_leaves ADD COLUMN IF NOT EXISTS sync_id TEXT NOT NULL DEFAULT gen_random_uuid()::text`,
		`CREATE UNIQUE INDEX IF NOT EXISTS employee_leaves_sync_idx ON employee_leaves (sync_id)`,
		`ALTER TABLE attendance_punches ADD COLUMN IF NOT EXISTS sync_id TEXT NOT NULL DEFAULT gen_random_uuid()::text`,
		`CREATE UNIQUE INDEX IF NOT EXISTS attendance_punches_sync_idx ON attendance_punches (sync_id)`,
		`ALTER TABLE attendance_punch_changes ADD COLUMN IF NOT EXISTS sync_id TEXT NOT NULL DEFAULT gen_random_uuid()::text`,
		`CREATE UNIQUE INDEX IF NOT EXISTS attendance_punch_changes_sync_idx ON attendance_punch_changes (sync_id)`,
		// Corrections made on another instance have no local user.
		`ALTER TABLE attendance_punch_changes ALTER COLUMN changed_by DROP NOT NULL`,
		`ALTER TABLE attendance_punch_changes ADD COLUMN IF NOT EXISTS changed_by_label TEXT NOT NULL DEFAULT ''`,
		// Frozen snapshots of a month closed on another instance, staged until
		// the close marker arrives (applied atomically, then deleted).
		`CREATE TABLE IF NOT EXISTS relay_close_staging (
			close_id TEXT NOT NULL,
			period TEXT NOT NULL,
			employee_id TEXT NOT NULL,
			snapshot_json TEXT NOT NULL,
			PRIMARY KEY (close_id, employee_id)
		)`,
		// Columns added after the first releases (databases created by older versions).
		`ALTER TABLE employees ADD COLUMN IF NOT EXISTS hire_date TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE employees ADD COLUMN IF NOT EXISTS job_title TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE employees ADD COLUMN IF NOT EXISTS site_id TEXT NOT NULL DEFAULT 'SITE-01'`,
		`ALTER TABLE employees ADD COLUMN IF NOT EXISTS profile_json TEXT NOT NULL DEFAULT '{}'`,
		`ALTER TABLE payroll_entries ADD COLUMN IF NOT EXISTS variables_json TEXT NOT NULL DEFAULT '{}'`,
		`ALTER TABLE payroll_entries ADD COLUMN IF NOT EXISTS snapshot_json TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE users ADD COLUMN IF NOT EXISTS paused BIGINT NOT NULL DEFAULT 0 CHECK(paused IN (0, 1))`,
		`ALTER TABLE users ADD COLUMN IF NOT EXISTS allowed_modules TEXT NOT NULL DEFAULT '["*"]'`,
		`ALTER TABLE users ADD COLUMN IF NOT EXISTS site_ids TEXT NOT NULL DEFAULT '["*"]'`,
		`ALTER TABLE attendance_devices ADD COLUMN IF NOT EXISTS transport TEXT NOT NULL DEFAULT 'lan' CHECK(transport IN ('lan', 'wireguard'))`,
		`ALTER TABLE attendance_devices ADD COLUMN IF NOT EXISTS serial_number TEXT NOT NULL DEFAULT ''`,
		// Per-site frame colour (curated palette, see site_colors.go) and the
		// last result of « Vérifier le jeton » for LAN/WireGuard site sync.
		`ALTER TABLE sites ADD COLUMN IF NOT EXISTS color TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE sites ADD COLUMN IF NOT EXISTS token_checked_at TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE sites ADD COLUMN IF NOT EXISTS token_check_status TEXT NOT NULL DEFAULT ''`,
		// Optional pictures (imgasset): the site's logo in the top-bar picker
		// (base64 PNG, 128 px square) and the employee's photo (base64 JPEG,
		// 256 px square) with its 64 px list thumbnail. Kept out of the
		// payroll.Employee record so snapshots and lists stay small.
		`ALTER TABLE sites ADD COLUMN IF NOT EXISTS logo TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE employees ADD COLUMN IF NOT EXISTS photo TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE employees ADD COLUMN IF NOT EXISTS photo_thumb TEXT NOT NULL DEFAULT ''`,
		// SQLite used COLLATE NOCASE for these two unique keys.
		`CREATE UNIQUE INDEX IF NOT EXISTS users_username_key ON users (lower(username))`,
		`CREATE UNIQUE INDEX IF NOT EXISTS attendance_devices_serial_idx
			ON attendance_devices (lower(serial_number)) WHERE serial_number <> ''`,
		// Employee file history (employee_history.go). Local journals: no
		// foreign key so a restore or a sync never depends on them.
		`CREATE TABLE IF NOT EXISTS employee_changes (
			id BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY,
			employee_id TEXT NOT NULL,
			kind TEXT NOT NULL CHECK(kind IN ('create', 'change', 'transfer')),
			changes_json TEXT NOT NULL DEFAULT '[]',
			changed_by BIGINT,
			changed_by_label TEXT NOT NULL DEFAULT '',
			changed_at TEXT NOT NULL DEFAULT paie_now()
		)`,
		`CREATE INDEX IF NOT EXISTS employee_changes_emp_idx ON employee_changes (employee_id, changed_at DESC, id DESC)`,
		`CREATE TABLE IF NOT EXISTS hr_document_log (
			id BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY,
			employee_id TEXT NOT NULL,
			kind TEXT NOT NULL,
			title TEXT NOT NULL DEFAULT '',
			input_hash TEXT NOT NULL,
			input_json TEXT NOT NULL DEFAULT '{}',
			last_action TEXT NOT NULL CHECK(last_action IN ('generate', 'save', 'print')),
			uses BIGINT NOT NULL DEFAULT 1,
			created_by BIGINT,
			created_by_label TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT paie_now(),
			updated_at TEXT NOT NULL DEFAULT paie_now(),
			UNIQUE (employee_id, input_hash)
		)`,
		`CREATE INDEX IF NOT EXISTS hr_document_log_emp_idx ON hr_document_log (employee_id, created_at DESC, id DESC)`,
		// Users managed by the main instance of a sync group (user_admin.go):
		// managed_by is the owner's member kid; a temporary credential set by
		// the main admin must be changed at the next login.
		`ALTER TABLE users ADD COLUMN IF NOT EXISTS managed_by TEXT NOT NULL DEFAULT ''`,
		// group_account: "<owner kid>/<username>" for an account created by the
		// group owner through the account directory (one session per group
		// account, app_session_group.go); '' for a purely local account.
		`ALTER TABLE users ADD COLUMN IF NOT EXISTS group_account TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE users ADD COLUMN IF NOT EXISTS must_change_password BIGINT NOT NULL DEFAULT 0 CHECK(must_change_password IN (0, 1))`,
		// Interface language chosen by each user ('' = the computer's default).
		`ALTER TABLE users ADD COLUMN IF NOT EXISTS language TEXT NOT NULL DEFAULT '' CHECK(language IN ('', 'fr', 'en', 'ar'))`,
		// Users published by every instance of the group (no password hashes).
		`CREATE TABLE IF NOT EXISTS relay_user_directory (
			member_kid TEXT PRIMARY KEY,
			label TEXT NOT NULL DEFAULT '',
			sites TEXT NOT NULL DEFAULT '',
			users_json TEXT NOT NULL DEFAULT '[]',
			published_at TEXT NOT NULL DEFAULT '',
			received_at TEXT NOT NULL DEFAULT paie_now()
		)`,
		// Audit of cross-site user administration: commands issued here
		// (origin 'issued') and commands applied or refused here ('applied').
		// One row per (command, origin): a replayed command is never applied twice.
		`CREATE TABLE IF NOT EXISTS user_admin_audit (
			id BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY,
			command_id TEXT NOT NULL,
			origin TEXT NOT NULL CHECK(origin IN ('issued', 'applied')),
			target_kid TEXT NOT NULL DEFAULT '',
			target_label TEXT NOT NULL DEFAULT '',
			author_kid TEXT NOT NULL DEFAULT '',
			author_label TEXT NOT NULL DEFAULT '',
			op TEXT NOT NULL,
			username TEXT NOT NULL,
			status TEXT NOT NULL,
			detail TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT paie_now(),
			updated_at TEXT NOT NULL DEFAULT paie_now(),
			UNIQUE (command_id, origin)
		)`,
		`CREATE INDEX IF NOT EXISTS user_admin_audit_time_idx ON user_admin_audit (created_at DESC, id DESC)`,
	}
	// Skip all DDL when this exact schema is already installed: even
	// IF NOT EXISTS statements lock their tables (CREATE INDEX takes SHARE,
	// ALTER TABLE takes ACCESS EXCLUSIVE), which would block a routine start
	// behind any open write transaction.
	statements = append(statements, profileSchemaStatements...)          // profile merge, exit month (store.go)
	statements = append(statements, syncConflictSchemaStatements...)     // relay identity conflicts (sync_conflicts.go)
	statements = append(statements, searchSchemaStatements...)           // global search (search.go)
	statements = append(statements, mcpSchemaStatements...)              // MCP keys and audit (mcp_keys.go)
	statements = append(statements, rememberSchemaStatements...)         // « Rester connecté » (remembered_sessions.go)
	statements = append(statements, talentSchemaStatements...)           // talents & stagiaires (talents.go)
	statements = append(statements, talentOnboardingSchemaStatements...) // talent onboarding (talent_onboarding.go)
	statements = append(statements, changeLogSchemaStatements...)        // decoded cross-clone change log (change_log.go)
	statements = append(statements, reminderMarkSchemaStatements...)     // annual reminders done/snooze (reminder_marks.go)
	statements = append(statements, employeeDocumentSchemaStatements...) // employee documents (employee_documents.go)
	statements = append(statements, loginThrottleSchemaStatements...)    // failed-login lockout (login_throttle.go)
	statements = append(statements, relayClockSchemaStatements...)       // last-writer-wins clocks (relay_clock.go)
	statements = append(statements, relayQuarantineSchemaStatements...)  // refused sync changes (relay_quarantine.go)
	statements = append(statements, relayBlobSchemaStatements...)        // blob.chunk slices until complete (relay_blobs.go)
	statements = append(statements, relayDeviceSchemaStatements...)      // postes authorised by device ID (relay_devices.go)
	statements = append(statements, sageDefaultsSchemaStatements...)     // AMO default of never-saved installs (settings.go)
	statements = append(statements, cnssSituationSchemaStatements...)    // e-BDS situation codes (cnss_situations.go)
	statements = append(statements, payrollEntryLinkStatements...)       // closed lines without their employee (employee_scope.go)
	statements = append(statements, punchVoidSchemaStatements...)        // deleted punches kept with history (attendance_journal.go)
	statements = append(statements, renumberSchemaStatements...)         // « Réordonner les matricules » (matricule_renumber.go)
	fingerprint := sha256.Sum256([]byte(strings.Join(statements, "\x00")))
	schemaHash := hex.EncodeToString(fingerprint[:])
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS paie_schema (id BIGINT PRIMARY KEY, hash TEXT NOT NULL)`); err != nil {
		return fmt.Errorf("initialisation base: %w", err)
	}
	var installed string
	if err := tx.QueryRowContext(ctx, `SELECT hash FROM paie_schema WHERE id = 1`).Scan(&installed); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("initialisation base: %w", err)
	}
	if installed == schemaHash {
		return tx.Commit()
	}
	for _, statement := range statements {
		// ADD COLUMN IF NOT EXISTS still takes an ACCESS EXCLUSIVE lock even
		// when the column exists; skip it so a routine start never blocks or
		// deadlocks against another session already using the tables.
		if table, column, ok := addedColumn(statement); ok {
			var present bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
				WHERE table_schema = current_schema() AND table_name = ? AND column_name = ?)`, table, column).Scan(&present); err != nil {
				return fmt.Errorf("initialisation base: %w", err)
			}
			if present {
				continue
			}
		}
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("initialisation base: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO paie_schema (id, hash) VALUES (1, ?)
		ON CONFLICT (id) DO UPDATE SET hash = excluded.hash`, schemaHash); err != nil {
		return fmt.Errorf("initialisation base: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("initialisation base: %w", err)
	}
	return nil
}

func (store *Store) importTransaction(ctx context.Context) (*Tx, *sql.Stmt, error) {
	transaction, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("début lot: %w", err)
	}
	statement, err := transaction.PrepareContext(ctx, importUpsertSQL)
	if err != nil {
		_ = transaction.Rollback()
		return nil, nil, fmt.Errorf("préparation import: %w", err)
	}
	return transaction, statement, nil
}

func (stats *ImportStats) addError(message string) {
	if len(stats.Errors) < 100 {
		stats.Errors = append(stats.Errors, message)
	}
}

// warnDuplicate flags a matricule seen earlier in the same file: the row is
// kept (it replaces the earlier one, as before) but never silently.
func (stats *ImportStats) warnDuplicate(seen map[string]int, id string, line int) {
	key := strings.ToUpper(strings.TrimSpace(id))
	if key == "" {
		return
	}
	if first, ok := seen[key]; ok {
		stats.addWarning(fmt.Sprintf("ligne %d: matricule %s déjà présent ligne %d du fichier ; cette ligne remplace la précédente", line, id, first))
		return
	}
	seen[key] = line
}

func (stats *ImportStats) addWarning(message string) {
	if len(stats.Warnings) < 100 {
		stats.Warnings = append(stats.Warnings, message)
	}
}

// employeeCSVDelimiter picks ";" (Excel FR), "," or tab from the header line
// without consuming it.
func employeeCSVDelimiter(reader *bufio.Reader) rune {
	sample, _ := reader.Peek(4096)
	line := string(sample)
	if end := strings.IndexAny(line, "\r\n"); end >= 0 {
		line = line[:end]
	}
	best, bestCount := ';', strings.Count(line, ";")
	for _, candidate := range []rune{',', '\t'} {
		if count := strings.Count(line, string(candidate)); count > bestCount {
			best, bestCount = candidate, count
		}
	}
	return best
}

var csvHeaderAccents = strings.NewReplacer("é", "e", "è", "e", "ê", "e", "ë", "e", "à", "a", "â", "a", "î", "i", "ï", "i",
	"ô", "o", "ù", "u", "û", "u", "ç", "c", "°", "")

// csvColumnKey turns a human header ("Personnes à charge", "Prénom",
// "Salaire brut MAD") into the technical key ("personnes_a_charge", …).
func csvColumnKey(name string) string {
	name = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(name, "\uFEFF")))
	name = csvHeaderAccents.Replace(name)
	return strings.Join(strings.FieldsFunc(name, func(r rune) bool {
		return r == ' ' || r == '_' || r == '-' || r == '\'' || r == '.'
	}), "_")
}

func mapColumns(header []string, delimiter rune) (map[string]int, error) {
	if strings.TrimSpace(strings.Join(header, "")) == "" {
		return nil, csvHeaderError(io.EOF) // only a BOM or blanks
	}
	columns := make(map[string]int, len(header))
	for index, name := range header {
		columns[csvColumnKey(name)] = index
	}
	// matricule may be absent: rows without one are numbered by the
	// matricule scheme (Paramètres › Numérotation des matricules).
	required := []string{"prenom", "nom", "cin", "cnss", "rib", "jours", "personnes_a_charge", "salaire_brut_mad"}
	missing := []string{}
	for _, name := range required {
		if _, exists := columns[name]; !exists {
			missing = append(missing, name)
		}
	}
	switch {
	case len(missing) == 1:
		return nil, fmt.Errorf("colonne obligatoire absente: %s (séparateur détecté : %s)", missing[0], delimiterName(delimiter))
	case len(missing) > 1:
		return nil, fmt.Errorf("colonnes obligatoires absentes: %s (séparateur détecté : %s ; la première ligne doit contenir les noms des colonnes)",
			strings.Join(missing, ", "), delimiterName(delimiter))
	}
	return columns, nil
}

func employeeFromRecord(record []string, columns map[string]int) (payroll.Employee, []string, error) {
	value := func(name string) string {
		index, exists := columns[name]
		if !exists || index >= len(record) {
			return ""
		}
		return strings.TrimSpace(record[index])
	}
	days, err := strconv.Atoi(value("jours"))
	if err != nil {
		return payroll.Employee{}, nil, errors.New("jours invalides")
	}
	dependants, err := strconv.Atoi(value("personnes_a_charge"))
	if err != nil {
		return payroll.Employee{}, nil, errors.New("personnes à charge invalides")
	}
	gross, err := parseMAD(value("salaire_brut_mad"))
	if err != nil {
		return payroll.Employee{}, nil, fmt.Errorf("salaire brut: %w", err)
	}
	exempt, err := parseOptionalMAD(value("exonere_mad"))
	if err != nil {
		return payroll.Employee{}, nil, fmt.Errorf("exonéré: %w", err)
	}
	advance, err := parseOptionalMAD(value("avance_mad"))
	if err != nil {
		return payroll.Employee{}, nil, fmt.Errorf("avance: %w", err)
	}
	employee := payroll.Employee{
		ID: value("matricule"), FirstName: value("prenom"), LastName: value("nom"), CIN: value("cin"),
		CNSS: value("cnss"), RIB: value("rib"), DaysWorked: days, Dependants: dependants,
		GrossCentimes: gross, ExemptCentimes: exempt, AdvanceCentimes: advance,
	}
	if err := applyCSVProfileColumns(&employee, value); err != nil {
		return payroll.Employee{}, nil, err
	}
	// Optional « payé à l'heure » / « payé à la journée » columns: a rate
	// switches the employee to that mode; both on one row is refused.
	hourlyRate, err := parseOptionalMAD(csvFirst(value, "taux_horaire_mad", "taux_horaire"))
	if err != nil {
		return payroll.Employee{}, nil, fmt.Errorf("taux horaire: %w", err)
	}
	dailyRate, err := parseOptionalMAD(csvFirst(value, "taux_journalier_mad", "taux_journalier"))
	if err != nil {
		return payroll.Employee{}, nil, fmt.Errorf("taux journalier: %w", err)
	}
	switch {
	case hourlyRate > 0 && dailyRate > 0:
		return payroll.Employee{}, nil, errors.New("taux horaire et taux journalier renseignés : un seul mode de paiement par salarié (à l'heure ou à la journée)")
	case hourlyRate > 0:
		employee.HourlyPaid, employee.HourlyRateCentimes = true, hourlyRate
	case dailyRate > 0:
		employee.DailyPaid, employee.DailyRateCentimes = true, dailyRate
	}
	// Warn, never block: sanitize the free text, keep the row and surface the
	// plausibility notices. Only the calculation-time checks of Validate still
	// reject a row (a record that cannot be computed must not import).
	clean, sanitizeWarnings := payroll.Sanitize(employee)
	employee = clean
	warnings := []string{}
	for _, issue := range sanitizeWarnings {
		warnings = append(warnings, fmt.Sprintf("%s: %s", issue.Field, issue.Message))
	}
	check := employee
	if check.ID == "" {
		check.ID = "AUTO" // numbered at insert time (importNumbering)
	}
	if issues := payroll.Validate(check); len(issues) > 0 {
		return payroll.Employee{}, nil, fmt.Errorf("%s: %s", issues[0].Field, issues[0].Message)
	}
	for _, issue := range payroll.ValidateIdentityFields(check) {
		warnings = append(warnings, fmt.Sprintf("%s: %s", issue.Field, issue.Message))
	}
	// The RIB key is advisory (the bank would reject the transfer, but the row
	// is still worth importing); it was a hard refusal before.
	if payroll.HasInvalidRIBKey(employee.RIB) {
		warnings = append(warnings, fmt.Sprintf("rib: %s", mavalid.MsgRIBKey))
	}
	return employee, warnings, nil
}

// csvFirst returns the first non-empty value among column aliases.
// importGate applies the sync group's gates to a parsed import row: hourly
// rows refused while hourly pay is blocked, daily rows while daily pay (model
// v4) is; a new fiche gets « Aucun » as rest day when the group allows it
// (insert only: importUpsertSQL keeps a stored employee's rest day).
func importGate(ctx context.Context, employee *payroll.Employee, parseErr error) error {
	if parseErr != nil {
		return parseErr
	}
	if employee.HourlyPaid && hourlyRefusal(ctx) != "" {
		return errors.New(hourlyRefusal(ctx))
	}
	if employee.DailyPaid && dailyRefusal(ctx) != "" {
		return errors.New(dailyRefusal(ctx))
	}
	if strings.TrimSpace(employee.RestDay) == "" && dailyRefusal(ctx) == "" {
		employee.RestDay = RestDayNone
	}
	return nil
}

// seniorityAfterImport is applySeniorityDefault (a variable for the tests).
var seniorityAfterImport = (*Store).applySeniorityDefault

// alignSeniorityAfterImport resolves the company's prime d'ancienneté
// setting into the imported fiches. The rows are already committed: a
// failure here is a warning (logged), never an import error, or the user
// would import the file again and get duplicates; the next settings change
// or employee save aligns them.
func (store *Store) alignSeniorityAfterImport(ctx context.Context, stats *ImportStats) {
	if err := seniorityAfterImport(store, ctx); err != nil {
		log.Printf("import: prime d'ancienneté non alignée après l'import: %v", err)
		stats.addWarning("Import enregistré, mais la prime d'ancienneté par défaut n'a pas encore été appliquée aux nouvelles fiches : " +
			err.Error() + ". Elle le sera au prochain enregistrement des paramètres société.")
	}
}

func csvFirst(value func(string) string, names ...string) string {
	for _, name := range names {
		if v := value(name); v != "" {
			return v
		}
	}
	return ""
}

// csvDate accepts AAAA-MM-JJ or JJ/MM/AAAA (Excel FR) and returns AAAA-MM-JJ.
func csvDate(raw, label string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if parsed, err := time.Parse("2006-01-02", raw); err == nil {
		return parsed.Format("2006-01-02"), nil
	}
	if parsed, err := time.Parse("02/01/2006", raw); err == nil {
		return parsed.Format("2006-01-02"), nil
	}
	return "", fmt.Errorf("%s: date invalide (AAAA-MM-JJ ou JJ/MM/AAAA)", label)
}

// csvExitReasons maps the folded labels of a CSV to the exit reason codes.
var csvExitReasons = map[string]string{
	"demission": "demission", "licenciement": "licenciement", "fin_cdd": "fin_cdd", "fin_de_cdd": "fin_cdd",
	"fin_de_contrat": "fin_cdd", "rupture_conventionnelle": "rupture_conventionnelle", "retraite": "retraite",
	"deces": "deces", "autre": "autre",
}

// applyCSVProfileColumns reads the optional descriptive columns of the
// employee CSV (ville, nationalité, pièce d'identité, catégorie, centre de
// coût, sortie). Absent columns leave the fields empty (kept on update).
func applyCSVProfileColumns(employee *payroll.Employee, value func(string) string) error {
	employee.City = value("ville")
	employee.Nationality = value("nationalite")
	employee.Category = csvFirst(value, "categorie", "qualification")
	employee.CostCenter = csvFirst(value, "centre_de_cout", "centre_cout", "agence")
	docType, ok := payroll.ParseIDDocType(csvFirst(value, "type_piece", "type_de_piece", "piece_identite_type"))
	if !ok {
		return errors.New("type_piece: CIN, passeport ou carte de séjour")
	}
	employee.IDDocType = docType
	employee.IDDocNumber = csvFirst(value, "numero_piece", "n_piece", "numero_de_piece", "passeport", "carte_de_sejour")
	if employee.IDDocType == "" && employee.IDDocNumber != "" {
		if value("passeport") != "" {
			employee.IDDocType = payroll.IDDocPassport
		} else if value("carte_de_sejour") != "" {
			employee.IDDocType = payroll.IDDocResidence
		}
	}
	var err error
	employee.SiteID = value("site")
	// Optional hire date: also orders the numbering of rows without matricule.
	if employee.HireDate, err = csvDate(csvFirst(value, "date_d_embauche", "date_embauche", "date_entree", "embauche"), "date_embauche"); err != nil {
		return err
	}
	if employee.IDDocExpiry, err = csvDate(csvFirst(value, "expiration_piece", "date_expiration_piece", "expiration"), "expiration_piece"); err != nil {
		return err
	}
	if employee.ExitDate, err = csvDate(csvFirst(value, "date_de_sortie", "date_sortie"), "date_sortie"); err != nil {
		return err
	}
	if reason := csvColumnKey(csvFirst(value, "motif_de_sortie", "motif_sortie")); reason != "" {
		code, known := csvExitReasons[reason]
		if !known {
			return errors.New("motif_sortie: démission, licenciement, fin_cdd, rupture_conventionnelle, retraite, décès ou autre")
		}
		employee.ExitReason = code
	}
	return nil
}

func parseOptionalMAD(value string) (int64, error) {
	if value == "" {
		return 0, nil
	}
	return parseMAD(value)
}

var madSpaces = strings.NewReplacer(" ", "", "\u00a0", "", "\u202f", "")

func parseMAD(value string) (int64, error) {
	// Thousand separators as the app displays them: "9 000,00", "9.000,00".
	value = madSpaces.Replace(strings.TrimSpace(value))
	if strings.Contains(value, ",") {
		value = strings.ReplaceAll(value, ".", "")
	}
	normalized := strings.ReplaceAll(value, ",", ".")
	parts := strings.Split(normalized, ".")
	if len(parts) > 2 || parts[0] == "" {
		return 0, errors.New("montant invalide")
	}
	dirhams, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || dirhams < 0 {
		return 0, errors.New("montant invalide")
	}
	var centimes int64
	if len(parts) == 2 {
		fraction := parts[1]
		if len(fraction) == 1 {
			fraction += "0"
		}
		if len(fraction) != 2 {
			return 0, errors.New("deux décimales maximum")
		}
		if fraction[0] < '0' || fraction[0] > '9' || fraction[1] < '0' || fraction[1] > '9' {
			return 0, errors.New("montant invalide") // "5,-5" or "5,+5"
		}
		centimes, err = strconv.ParseInt(fraction, 10, 64)
		if err != nil {
			return 0, errors.New("montant invalide")
		}
	}
	return dirhams*100 + centimes, nil
}

type employeeProfile struct {
	Department     string `json:"department,omitempty"`
	ContractType   string `json:"contractType,omitempty"`
	BirthDate      string `json:"birthDate,omitempty"`
	Gender         string `json:"gender,omitempty"`
	MaritalStatus  string `json:"maritalStatus,omitempty"`
	ChildrenCount  int    `json:"childrenCount,omitempty"`
	Address        string `json:"address,omitempty"`
	Phone          string `json:"phone,omitempty"`
	Email          string `json:"email,omitempty"`
	PaymentMethod  string `json:"paymentMethod,omitempty"`
	BankName       string `json:"bankName,omitempty"`
	MutuelleNumber string `json:"mutuelleNumber,omitempty"`
	CIMRNumber     string `json:"cimrNumber,omitempty"`
	CIMRRateBP     int    `json:"cimrRateBp,omitempty"`
	RestDay        string `json:"restDay,omitempty"`
	City           string `json:"city,omitempty"`
	Category       string `json:"category,omitempty"`
	CostCenter     string `json:"costCenter,omitempty"`
	Nationality    string `json:"nationality,omitempty"`
	IDDocType      string `json:"idDocType,omitempty"`
	IDDocNumber    string `json:"idDocNumber,omitempty"`
	IDDocExpiry    string `json:"idDocExpiry,omitempty"`
	ExitDate       string `json:"exitDate,omitempty"`
	ExitReason     string `json:"exitReason,omitempty"`
	PersonUID      string `json:"personUid,omitempty"`
	// LastMedicalVisit: dernière visite médicale (AAAA-MM-JJ, optional).
	LastMedicalVisit string `json:"lastMedicalVisit,omitempty"`

	BaseSalaryCentimes       int64 `json:"baseSalaryCentimes,omitempty"`
	MutuelleEmployeeCentimes int64 `json:"mutuelleEmployeeCentimes,omitempty"`
	MutuelleEmployerCentimes int64 `json:"mutuelleEmployerCentimes,omitempty"`
	TargetNetCentimes        int64 `json:"targetNetCentimes,omitempty"`
	// Payé à l'heure: flag and hourly rate of the fiche.
	HourlyPaid         bool  `json:"hourlyPaid,omitempty"`
	HourlyRateCentimes int64 `json:"hourlyRateCentimes,omitempty"`
	// HoursWorked: usual hours of the month of an hourly employee, the hours a
	// new month row starts from (« Ajouter au mois », a new month).
	HoursWorked float64 `json:"hoursWorked,omitempty"`
	// Payé à la journée: flag and daily rate of the fiche.
	DailyPaid         bool  `json:"dailyPaid,omitempty"`
	DailyRateCentimes int64 `json:"dailyRateCentimes,omitempty"`
	// SeniorityMode: the fiche's prime d'ancienneté choice ("" = company
	// setting); SeniorityOff: the choice resolved with the company setting
	// (reconcileSeniority), what the open months compute with.
	SeniorityMode string `json:"seniorityMode,omitempty"`
	SeniorityOff  bool   `json:"seniorityOff,omitempty"`
}

// profileSeniorityOff resolves the fiche's choice; inherit keeps the value
// the record carries (resolved where it was read), reconcileSeniority then
// aligns it with this poste's company setting.
func profileSeniorityOff(e payroll.Employee) bool {
	switch payroll.NormalizeSeniorityMode(e.SeniorityMode) {
	case payroll.SeniorityOff:
		return true
	case payroll.SeniorityOn:
		return false
	}
	return e.SeniorityOff
}

func encodeProfileJSON(e payroll.Employee) string {
	p := employeeProfile{
		Department:     strings.TrimSpace(e.Department),
		ContractType:   strings.TrimSpace(e.ContractType),
		BirthDate:      strings.TrimSpace(e.BirthDate),
		Gender:         strings.TrimSpace(e.Gender),
		MaritalStatus:  strings.TrimSpace(e.MaritalStatus),
		ChildrenCount:  e.ChildrenCount,
		Address:        strings.TrimSpace(e.Address),
		Phone:          strings.TrimSpace(e.Phone),
		Email:          strings.TrimSpace(e.Email),
		PaymentMethod:  strings.TrimSpace(e.PaymentMethod),
		BankName:       strings.TrimSpace(e.BankName),
		MutuelleNumber: strings.TrimSpace(e.MutuelleNumber),
		CIMRNumber:     strings.TrimSpace(e.CIMRNumber),
		CIMRRateBP:     e.CIMRRateBP,
		RestDay:        strings.TrimSpace(e.RestDay),
		City:           strings.TrimSpace(e.City),
		Category:       strings.TrimSpace(e.Category),
		CostCenter:     strings.TrimSpace(e.CostCenter),
		Nationality:    strings.TrimSpace(e.Nationality),
		IDDocType:      strings.TrimSpace(e.IDDocType),
		IDDocNumber:    strings.ToUpper(mavalid.Compact(e.IDDocNumber)),
		IDDocExpiry:    strings.TrimSpace(e.IDDocExpiry),
		ExitDate:       strings.TrimSpace(e.ExitDate),
		ExitReason:     strings.TrimSpace(e.ExitReason),
		PersonUID:      strings.TrimSpace(e.PersonUID),

		LastMedicalVisit: strings.TrimSpace(e.LastMedicalVisit),

		BaseSalaryCentimes:       e.BaseSalaryCentimes,
		MutuelleEmployeeCentimes: e.MutuelleEmployeeCentimes,
		MutuelleEmployerCentimes: e.MutuelleEmployerCentimes,
		TargetNetCentimes:        e.TargetNetCentimes,
		HourlyPaid:               e.HourlyPaid,
		HourlyRateCentimes:       e.HourlyRateCentimes,
		DailyPaid:                e.DailyPaid,
		DailyRateCentimes:        e.DailyRateCentimes,
		SeniorityMode:            payroll.NormalizeSeniorityMode(e.SeniorityMode),
		SeniorityOff:             profileSeniorityOff(e),
	}
	if e.HourlyPaid {
		p.HoursWorked = e.HoursWorked
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func applyProfileJSON(e *payroll.Employee, raw string) {
	if strings.TrimSpace(raw) == "" || raw == "{}" {
		return
	}
	var p employeeProfile
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return
	}
	e.Department = p.Department
	e.ContractType = p.ContractType
	e.BirthDate = p.BirthDate
	e.Gender = p.Gender
	e.MaritalStatus = p.MaritalStatus
	e.ChildrenCount = p.ChildrenCount
	e.Address = p.Address
	e.Phone = p.Phone
	e.Email = p.Email
	e.PaymentMethod = p.PaymentMethod
	e.BankName = p.BankName
	e.MutuelleNumber = p.MutuelleNumber
	e.CIMRNumber = p.CIMRNumber
	e.CIMRRateBP = p.CIMRRateBP
	e.RestDay = p.RestDay
	e.City, e.Category, e.CostCenter = p.City, p.Category, p.CostCenter
	e.Nationality, e.IDDocType, e.IDDocNumber, e.IDDocExpiry = p.Nationality, p.IDDocType, p.IDDocNumber, p.IDDocExpiry
	e.ExitDate, e.ExitReason, e.PersonUID = p.ExitDate, p.ExitReason, p.PersonUID
	e.LastMedicalVisit = p.LastMedicalVisit
	e.BaseSalaryCentimes = p.BaseSalaryCentimes
	e.MutuelleEmployeeCentimes = p.MutuelleEmployeeCentimes
	e.MutuelleEmployerCentimes = p.MutuelleEmployerCentimes
	e.TargetNetCentimes = p.TargetNetCentimes
	e.HourlyPaid, e.HourlyRateCentimes = p.HourlyPaid, p.HourlyRateCentimes
	e.HoursWorked = p.HoursWorked
	e.DailyPaid, e.DailyRateCentimes = p.DailyPaid, p.DailyRateCentimes
	e.SeniorityMode, e.SeniorityOff = p.SeniorityMode, p.SeniorityOff
}

// profileOverwriteSQL replaces the profile exactly as edited in the UI. The bulk
// upsert keeps the previous profile when the new one is empty (CSV imports carry
// no profile), which would otherwise make cleared fields impossible to save.
const profileOverwriteSQL = `UPDATE employees SET profile_json = ? WHERE id = ?`

func employeeArgs(employee payroll.Employee) []any {
	// An empty site keeps the existing employee's site (upsertSQL); new rows get SITE-01.
	siteID := strings.TrimSpace(employee.SiteID)
	return []any{
		employee.ID, employee.FirstName, employee.LastName, strings.ToUpper(employee.LastName), employee.CIN,
		digits(employee.CNSS), digits(employee.RIB), employee.DaysWorked, employee.Dependants,
		employee.GrossCentimes, employee.ExemptCentimes, employee.AdvanceCentimes,
		strings.TrimSpace(employee.HireDate), strings.TrimSpace(employee.JobTitle),
		siteID, encodeProfileJSON(employee),
	}
}

func digits(value string) string {
	var builder strings.Builder
	for _, character := range value {
		if character >= '0' && character <= '9' {
			builder.WriteRune(character)
		}
	}
	return builder.String()
}

const upsertSQL = `INSERT INTO employees (
	id, first_name, last_name, search_last_name, cin, cnss, rib, days_worked, dependants,
	gross_centimes, exempt_centimes, advance_centimes, hire_date, job_title, site_id, profile_json
) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14, COALESCE(NULLIF(?15, ''), 'SITE-01'), ?16)
ON CONFLICT(id) DO UPDATE SET
	first_name=excluded.first_name,
	last_name=excluded.last_name,
	search_last_name=excluded.search_last_name,
	cin=excluded.cin,
	cnss=excluded.cnss,
	rib=excluded.rib,
	days_worked=excluded.days_worked,
	dependants=excluded.dependants,
	gross_centimes=excluded.gross_centimes,
	exempt_centimes=excluded.exempt_centimes,
	advance_centimes=excluded.advance_centimes,
	hire_date=CASE WHEN excluded.hire_date <> '' THEN excluded.hire_date ELSE employees.hire_date END,
	job_title=CASE WHEN excluded.job_title <> '' THEN excluded.job_title ELSE employees.job_title END,
	site_id=CASE WHEN ?15 <> '' THEN ?15 ELSE employees.site_id END,
	profile_json=CASE WHEN excluded.profile_json <> '{}'
		THEN (excluded.profile_json::jsonb || ` + keepPersonUIDSQL + `)::text
		ELSE employees.profile_json END,
	updated_at=paie_now()`

// keepPersonUIDSQL keeps the stored person UID: it is never replaced by a
// bulk write (sync snapshot, import).
const keepPersonUIDSQL = `CASE WHEN coalesce(paie_profile(employees.profile_json)->>'personUid', '') <> ''
	THEN jsonb_build_object('personUid', paie_profile(employees.profile_json)->>'personUid')
	ELSE '{}'::jsonb END`

// importUpsertSQL is upsertSQL for the CSV import: the imported profile
// columns are merged into the stored profile, so a file with a few
// descriptive columns does not erase the rest (salary base, birth date,
// exit, person identity).
var importUpsertSQL = strings.Replace(upsertSQL,
	`(excluded.profile_json::jsonb || `+keepPersonUIDSQL+`)::text`,
	`(`+importProfileMergeSQL+` || `+keepPersonUIDSQL+`)::text`, 1)

// importProfileMergeSQL merges an imported profile into the stored one. The
// rest day is never taken from the file (no such column: a default for new
// fiches only), and a row switching to hourly or daily pay drops the other
// mode's fields and a net → brut target, so a fiche never holds two modes.
const importProfileMergeSQL = `(paie_profile(employees.profile_json) - CASE
		WHEN excluded.profile_json::jsonb->>'dailyPaid' = 'true' THEN ARRAY['hourlyPaid', 'hourlyRateCentimes', 'hoursWorked', 'targetNetCentimes']
		WHEN excluded.profile_json::jsonb->>'hourlyPaid' = 'true' THEN ARRAY['dailyPaid', 'dailyRateCentimes', 'targetNetCentimes']
		ELSE ARRAY[]::text[] END) || (excluded.profile_json::jsonb - 'restDay')`

// profileSchemaStatements are appended to the schema statements of prepare().
// paie_profile reads profile_json as jsonb ('{}' when damaged);
// paie_exit_month is the AAAA-MM of the exit date ("" when none), used to
// leave exited employees out of later months. The exception handler needs a
// subtransaction, so neither function is PARALLEL SAFE.
var profileSchemaStatements = []string{
	`CREATE OR REPLACE FUNCTION paie_profile(profile text) RETURNS jsonb
		LANGUAGE plpgsql IMMUTABLE AS $$
		BEGIN
			IF profile IS NULL OR btrim(profile) = '' THEN RETURN '{}'::jsonb; END IF;
			RETURN CASE WHEN jsonb_typeof(profile::jsonb) = 'object' THEN profile::jsonb ELSE '{}'::jsonb END;
		EXCEPTION WHEN others THEN RETURN '{}'::jsonb;
		END $$`,
	`CREATE OR REPLACE FUNCTION paie_exit_month(profile text) RETURNS text
		LANGUAGE sql IMMUTABLE AS $$
		SELECT CASE WHEN coalesce(paie_profile(profile)->>'exitDate', '') ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}$'
			THEN left(paie_profile(profile)->>'exitDate', 7) ELSE '' END
		$$`,
}

// notExitedBefore is the SQL condition keeping employees (alias e) still
// present in month ? (no exit, or an exit in that month or later).
const notExitedBefore = `(paie_exit_month(e.profile_json) = '' OR paie_exit_month(e.profile_json) >= ?)`

const upsertPeriodEntrySQL = `INSERT INTO payroll_entries (
	period, employee_id, days_worked, dependants, gross_centimes, exempt_centimes, advance_centimes
) VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(period, employee_id) DO UPDATE SET
	days_worked=excluded.days_worked,
	dependants=excluded.dependants,
	gross_centimes=excluded.gross_centimes,
	exempt_centimes=excluded.exempt_centimes,
	advance_centimes=excluded.advance_centimes,
	snapshot_json='',
	updated_at=paie_now()`

// checkUniqueIdentifiers refuses a CIN, CNSS number or RIB already used by another
// employee: exports and CNSS declarations would otherwise be rejected later.
func checkUniqueIdentifiers(ctx context.Context, tx *Tx, employee payroll.Employee) error {
	id := strings.TrimSpace(employee.ID)
	checks := []struct {
		column, value, label string
	}{
		{"cin", strings.ToUpper(strings.ReplaceAll(employee.CIN, " ", "")), "Ce CIN"},
		{"cnss", strings.TrimSpace(employee.CNSS), "Ce numéro CNSS"},
		{"rib", strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, employee.RIB), "Ce RIB"},
	}
	for _, check := range checks {
		if check.value == "" {
			continue
		}
		var owner string
		err := tx.QueryRowContext(ctx, `SELECT id FROM employees WHERE `+check.column+` = ? AND id <> ? LIMIT 1`, check.value, id).Scan(&owner)
		if err == nil {
			return fmt.Errorf("%s: %s est déjà utilisé par le salarié %s", check.column, check.label, owner)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("contrôle d'unicité: %w", err)
		}
	}
	if employee.ForeignDocument() {
		if number := strings.ToUpper(mavalid.Compact(employee.IDDocNumber)); number != "" {
			var owner string
			err := tx.QueryRowContext(ctx, `SELECT id FROM employees
				WHERE paie_profile(profile_json)->>'idDocNumber' = ? AND paie_profile(profile_json)->>'idDocType' = ? AND id <> ? LIMIT 1`,
				number, employee.IDDocType, id).Scan(&owner)
			if err == nil {
				return fmt.Errorf("idDocNumber: Ce numéro de pièce d'identité est déjà utilisé par le salarié %s", owner)
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("contrôle d'unicité: %w", err)
			}
		}
	}
	return nil
}
