package cnss

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	_ "modernc.org/sqlite"
)

// PayrollWalker streams the employee values stored for one payroll period.
type PayrollWalker func(yield func(payroll.Employee) error) error

// PayrollSource is a bounded-memory bridge between monthly payroll data and
// the e-BDS generator. A temporary SQLite index records which employees were
// present in the CNSS pre-established file; every unmatched row becomes B04.
type PayrollSource struct {
	ctx  context.Context
	db   *sql.DB
	path string
}

// DeclarationOptions adjust the e-BDS lines built from the payroll.
type DeclarationOptions struct {
	// CapDays (« Plafonner à 26 jours »): days worked above 26 (calendar
	// months of 27-31 days) are declared as 26, silently. Days at or under
	// 26 are always declared as worked: nobody is raised to 26. Without it,
	// the same cap applies (the e-BDS holds at most 26 days) but every capped
	// employee is listed in ImportStats.DaysCapped so the user is warned.
	CapDays bool
	// MinimumMonthlyCentimes: when > 0, the declared salary never goes under
	// this amount prorated to the declared days (amount × days / 26): a full
	// month declares at least the SMIG.
	MinimumMonthlyCentimes int64
}

// floorSalary applies the minimum (prorated to the declared days).
func (options DeclarationOptions) floorSalary(declared int64, days int) int64 {
	if options.MinimumMonthlyCentimes <= 0 || days <= 0 {
		return declared
	}
	floor := (options.MinimumMonthlyCentimes*int64(days) + 13) / 26
	return max(declared, floor)
}

func OpenPayrollSource(ctx context.Context, path string, walk PayrollWalker) (*PayrollSource, ImportStats, error) {
	return OpenPayrollSourceWith(ctx, path, walk, DeclarationOptions{})
}

// OpenPayrollSourceWith is OpenPayrollSource with declaration options.
func OpenPayrollSourceWith(ctx context.Context, path string, walk PayrollWalker, options DeclarationOptions) (*PayrollSource, ImportStats, error) {
	if path == "" {
		return nil, ImportStats{}, errors.New("chemin temporaire vide")
	}
	if walk == nil {
		return nil, ImportStats{}, errors.New("source de période absente")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, ImportStats{}, fmt.Errorf("ouverture de l'index de période CNSS: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	source := &PayrollSource{ctx: ctx, db: db, path: path}
	if err := source.prepare(); err != nil {
		source.Close()
		return nil, ImportStats{}, err
	}
	stats, err := source.importPayroll(walk, options)
	if err != nil {
		source.Close()
		return nil, stats, err
	}
	_ = os.Chmod(path, 0o600)
	return source, stats, nil
}

func (source *PayrollSource) Close() error {
	err := source.db.Close()
	removeErr := os.Remove(source.path)
	if err != nil {
		return err
	}
	if removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
		return removeErr
	}
	return nil
}

// Existing returns the payroll line of a préétabli employee. A CNSS number
// carried by several employees of the period is returned with a problem (the
// line is left out of the declaration with a warning naming them); all of
// them are consumed so that none becomes an entrant B04.
func (source *PayrollSource) Existing(number string) (Declaration, bool, error) {
	rows, err := source.db.QueryContext(source.ctx, `SELECT cnss, full_name, cin, days,
		gross_centimes, capped_centimes, situation, af_reversal, employee_id, problem
		FROM declarations WHERE cnss = ? ORDER BY id`, number)
	if err != nil {
		return Declaration{}, false, err
	}
	defer rows.Close()
	var declaration Declaration
	ids := []string{}
	for rows.Next() {
		var row Declaration
		if err := scanPayrollDeclaration(rows, &row); err != nil {
			return Declaration{}, false, err
		}
		if len(ids) == 0 {
			declaration = row
		}
		ids = append(ids, row.EmployeeID)
	}
	if err := rows.Err(); err != nil {
		return Declaration{}, false, err
	}
	if len(ids) == 0 {
		return Declaration{}, false, nil
	}
	if len(ids) > 1 {
		declaration.EmployeeID = strings.Join(ids, ", ")
		declaration.problem = fmt.Sprintf("numéro CNSS %s porté par plusieurs salariés de la période (%s)", number, strings.Join(ids, ", "))
	}
	if _, err := source.db.ExecContext(source.ctx, `UPDATE declarations SET matched = 1 WHERE cnss = ?`, number); err != nil {
		return Declaration{}, false, err
	}
	return declaration, true, nil
}

// cnssSeparators are those payroll.Employee normalisation removes.
var cnssSeparators = strings.NewReplacer(" ", "", "-", "", ".", "")

func scanPayrollDeclaration(scanner interface{ Scan(...any) error }, declaration *Declaration) error {
	return scanner.Scan(
		&declaration.CNSS, &declaration.FullName, &declaration.CIN, &declaration.Days,
		&declaration.GrossCentimes, &declaration.CappedGrossCentimes, &declaration.Situation,
		&declaration.FamilyAllowanceReversal, &declaration.EmployeeID, &declaration.problem,
	)
}

func (source *PayrollSource) WalkEntrants(yield func(Declaration) error) error {
	// A real CNSS number (not 000000000 / 999999999) carried by several
	// entrants is left out for each of them.
	rows, err := source.db.QueryContext(source.ctx, `SELECT d.cnss, d.full_name, d.cin, d.days,
		d.gross_centimes, d.capped_centimes, d.situation, d.af_reversal, d.employee_id, d.problem,
		CASE WHEN d.cnss IN ('000000000', '999999999') THEN 1
			ELSE (SELECT COUNT(*) FROM declarations o WHERE o.cnss = d.cnss) END
		FROM declarations d WHERE d.matched = 0 ORDER BY d.cnss, d.id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := source.ctx.Err(); err != nil {
			return err
		}
		var declaration Declaration
		var carriers int64
		if err := rows.Scan(
			&declaration.CNSS, &declaration.FullName, &declaration.CIN, &declaration.Days,
			&declaration.GrossCentimes, &declaration.CappedGrossCentimes, &declaration.Situation,
			&declaration.FamilyAllowanceReversal, &declaration.EmployeeID, &declaration.problem, &carriers,
		); err != nil {
			return err
		}
		if carriers > 1 && declaration.problem == "" {
			declaration.problem = fmt.Sprintf("numéro CNSS %s porté par plusieurs salariés de la période", declaration.CNSS)
		}
		if err := yield(declaration); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (source *PayrollSource) prepare() error {
	statements := []string{
		`PRAGMA journal_mode = OFF`,
		`PRAGMA synchronous = OFF`,
		`PRAGMA temp_store = FILE`,
		`CREATE TABLE declarations (
			id INTEGER PRIMARY KEY,
			cnss TEXT NOT NULL,
			full_name TEXT NOT NULL,
			cin TEXT NOT NULL,
			days INTEGER NOT NULL,
			gross_centimes INTEGER NOT NULL,
			capped_centimes INTEGER NOT NULL,
			situation TEXT NOT NULL,
			af_reversal INTEGER NOT NULL,
			employee_id TEXT NOT NULL DEFAULT '',
			problem TEXT NOT NULL DEFAULT '',
			matched INTEGER NOT NULL DEFAULT 0 CHECK (matched IN (0, 1))
		) STRICT`,
	}
	for _, statement := range statements {
		if _, err := source.db.ExecContext(source.ctx, statement); err != nil {
			return fmt.Errorf("préparation de l'index de période CNSS: %w", err)
		}
	}
	return nil
}

func (source *PayrollSource) importPayroll(walk PayrollWalker, options DeclarationOptions) (ImportStats, error) {
	tx, err := source.db.BeginTx(source.ctx, nil)
	if err != nil {
		return ImportStats{}, err
	}
	defer tx.Rollback()
	statement, err := tx.PrepareContext(source.ctx, `INSERT INTO declarations
		(cnss, full_name, cin, days, gross_centimes, capped_centimes, situation, af_reversal, employee_id, problem)
		VALUES (?, ?, ?, ?, ?, ?, '', 0, ?, ?)`)
	if err != nil {
		return ImportStats{}, err
	}
	defer statement.Close()

	var stats ImportStats
	err = walk(func(employee payroll.Employee) error {
		// Written as the payroll reads it (« 170 000 001 » = 170000001), so a
		// number typed with separators still matches the préétabli and its
		// duplicates on another site are found.
		cnssNumber := cnssSeparators.Replace(strings.TrimSpace(employee.CNSS))
		if cnssNumber == "" {
			cnssNumber = "000000000"
		}
		// Salaire réel déclaré = brut soumis (hors indemnités exonérées), built from
		// rubrics for itemized employees.
		declared := employee.GrossCentimes - employee.ExemptCentimes
		problem := ""
		if result, err := payroll.Calculate(employee); err == nil {
			declared = result.TaxableGross
		} else if employee.Itemized() {
			// Faulty, not absent: the line is left out with a warning.
			problem = "salaire déclarable non calculable : " + err.Error()
			declared = 0
		}
		// The CNSS declares at most 26 days a month; payroll accepts calendar days (≤ 30).
		// Days with a paid presence, hourly staff included (payroll.CNSSWorkedDays).
		days := payroll.CNSSWorkedDays(employee, declared)
		if days > 26 {
			days = 26
			if !options.CapDays {
				stats.DaysCapped = append(stats.DaysCapped, employee.ID)
			}
		}
		declared = options.floorSalary(declared, days)
		if _, err := statement.ExecContext(
			source.ctx,
			cnssNumber,
			strings.TrimSpace(employee.FirstName+" "+employee.LastName),
			employee.CIN,
			days,
			declared,
			min(declared, monthlyCeiling(employee.Period)),
			strings.TrimSpace(employee.ID),
			problem,
		); err != nil {
			return fmt.Errorf("indexation du salarié %s: %w", employee.ID, err)
		}
		stats.Imported++
		return nil
	})
	if err != nil {
		return stats, err
	}
	if stats.Imported == 0 {
		return stats, errors.New("la période active ne contient aucun salarié")
	}
	if err := statement.Close(); err != nil {
		return stats, err
	}
	if err := tx.Commit(); err != nil {
		return stats, err
	}
	if _, err := source.db.ExecContext(source.ctx, `CREATE INDEX declaration_cnss_idx ON declarations(cnss, id)`); err != nil {
		return stats, fmt.Errorf("indexation des numéros CNSS: %w", err)
	}
	return stats, nil
}
