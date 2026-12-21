package store

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"sort"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// Frozen calculation cache of payroll entries.
//
// A closed month's entry carries snapshot_json: decodePeriodEmployee then
// reads the employee from the snapshot alone, so its payroll result can never
// change. The masse brute (ListPeriods/GetPeriod) and the dashboard trends
// used to decode and recalculate every such entry on every call. The calc_*
// columns keep that frozen result:
//
//   - only entries whose snapshot is actually used are cached; draft entries
//     (snapshot_json = ”) read the live master record and are always
//     recalculated in Go, so master edits are never missed;
//   - calc_key is md5(period|employee_id|snapshot_json) of the snapshot the
//     values were computed from. A trigger clears the cache whenever a write
//     (by any code path: relay, navette, restore, import) leaves a row whose
//     key no longer matches its snapshot;
//   - calc_rev stamps the engine version (rules version, cache format and
//     build revision): a new release recomputes the cache lazily;
//   - NULL means unknown: old rows, old backups and writers unaware of the
//     columns simply fall back to the Go calculation, which writes the cache
//     back (best effort) for the next read.
var periodCalcSchemaStatements = []string{
	`ALTER TABLE payroll_entries ADD COLUMN IF NOT EXISTS calc_rev TEXT`,
	`ALTER TABLE payroll_entries ADD COLUMN IF NOT EXISTS calc_key TEXT`,
	`ALTER TABLE payroll_entries ADD COLUMN IF NOT EXISTS calc_engine_gross BIGINT`,
	`ALTER TABLE payroll_entries ADD COLUMN IF NOT EXISTS calc_ok BIGINT`,
	`ALTER TABLE payroll_entries ADD COLUMN IF NOT EXISTS calc_gross BIGINT`,
	`ALTER TABLE payroll_entries ADD COLUMN IF NOT EXISTS calc_net BIGINT`,
	`ALTER TABLE payroll_entries ADD COLUMN IF NOT EXISTS calc_income_tax BIGINT`,
	`ALTER TABLE payroll_entries ADD COLUMN IF NOT EXISTS calc_employee_social BIGINT`,
	`ALTER TABLE payroll_entries ADD COLUMN IF NOT EXISTS calc_employer_cost BIGINT`,
	`ALTER TABLE payroll_entries ADD COLUMN IF NOT EXISTS calc_overtime BIGINT`,
	`ALTER TABLE payroll_entries ADD COLUMN IF NOT EXISTS calc_advance BIGINT`,
	`CREATE OR REPLACE FUNCTION paie_entry_calc_guard() RETURNS trigger
		LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW.calc_rev IS NOT NULL AND NEW.calc_key IS DISTINCT FROM
				md5(NEW.period || '|' || NEW.employee_id || '|' || NEW.snapshot_json) THEN
				NEW.calc_rev := NULL;
				NEW.calc_key := NULL;
				NEW.calc_engine_gross := NULL;
				NEW.calc_ok := NULL;
				NEW.calc_gross := NULL;
				NEW.calc_net := NULL;
				NEW.calc_income_tax := NULL;
				NEW.calc_employee_social := NULL;
				NEW.calc_employer_cost := NULL;
				NEW.calc_overtime := NULL;
				NEW.calc_advance := NULL;
			END IF;
			RETURN NEW;
		END $$`,
	`CREATE OR REPLACE TRIGGER payroll_entries_calc_guard BEFORE INSERT OR UPDATE ON payroll_entries
		FOR EACH ROW EXECUTE FUNCTION paie_entry_calc_guard()`,
	// Identifier uniqueness checks (checkUniqueIdentifiers, store.go) filter on
	// these exact expressions; without an index each save scans employees.
	`CREATE INDEX IF NOT EXISTS employees_cin_eq_idx ON employees (cin)`,
	`CREATE INDEX IF NOT EXISTS employees_rib_eq_idx ON employees (rib)`,
	`CREATE INDEX IF NOT EXISTS employees_iddoc_eq_idx ON employees ((paie_profile(profile_json)->>'idDocNumber'))`,
	// The masse brute (ListPeriods, GetPeriod) and the dashboard trends sum the
	// calc_* cache: this narrow covering index answers them with index-only
	// scans, and uncachedPredicate's lookup of the rows left to recalculate,
	// instead of scanning the wide entry rows (snapshots, variables) each time.
	`CREATE INDEX IF NOT EXISTS payroll_entries_calc_idx ON payroll_entries (calc_rev, period)
		INCLUDE (employee_id, calc_engine_gross, calc_ok, calc_gross, calc_net, calc_income_tax,
			calc_employee_social, calc_employer_cost, calc_overtime, calc_advance)`,
}

// Until prepare() (store.go) appends periodCalcSchemaStatements itself, they
// ride with the search statements, which run after paie_profile exists.
func init() {
	searchSchemaStatements = append(searchSchemaStatements, periodCalcSchemaStatements...)
}

// calcCacheFormat is bumped whenever the meaning of the calc_* columns or the
// way they are computed changes. 2: versioned rules files and the seniority
// base « soumis ancienneté » (v0.5.30).
const calcCacheFormat = "2"

// calcRev identifies the engine that filled the cache: rows stamped by another
// rules version, other rules files or another build are recomputed.
var calcRev = func() string {
	rev := payroll.RulesVersion + "/" + payroll.RulesFingerprint() + "/" + calcCacheFormat
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" || setting.Key == "vcs.modified" {
				rev += "/" + setting.Value
			}
		}
	}
	return rev
}()

// entryCalc is the cached result of one frozen entry.
type entryCalc struct {
	period, employeeID, key                                  string
	engineGross                                              int64
	ok                                                       bool
	gross, net, incomeTax, employeeSocial, employerCost, ovt int64
	advance                                                  int64
}

// snapshotInUse reports whether decodePeriodEmployee (variables.go) reads this
// entry from its snapshot. Keep both conditions identical.
func snapshotInUse(employeeID, snapshotJSON string) bool {
	if strings.TrimSpace(snapshotJSON) == "" {
		return false
	}
	var frozen payroll.Employee
	return json.Unmarshal([]byte(snapshotJSON), &frozen) == nil && frozen.ID == employeeID
}

func calcKey(period, employeeID, snapshotJSON string) string {
	sum := md5.Sum([]byte(period + "|" + employeeID + "|" + snapshotJSON))
	return hex.EncodeToString(sum[:])
}

// frozenCalc computes the cache of a decoded frozen entry.
func frozenCalc(employee payroll.Employee, period, snapshotJSON string) entryCalc {
	calc := entryCalc{period: period, employeeID: employee.ID, key: calcKey(period, employee.ID, snapshotJSON),
		engineGross: engineGross(employee)}
	if row, err := payroll.Calculate(employee); err == nil {
		calc.fill(row)
	}
	return calc
}

func (calc *entryCalc) fill(row payroll.Result) {
	calc.ok = true
	calc.gross = row.Employee.GrossCentimes
	calc.net = row.NetPay
	calc.incomeTax = row.IncomeTax
	calc.employeeSocial = row.EmployeeCNSS + row.EmployeeAMO + row.EmployeeCIMR + row.MutuelleEmployee
	calc.employerCost = row.EmployerCost
	calc.ovt = row.OvertimePay
	calc.advance = row.Employee.AdvanceCentimes
}

// calcCacheColumns is the SET list shared by the cache writers (alias v).
const calcCacheColumns = `calc_key = v.k, calc_engine_gross = v.eg, calc_ok = v.ok, calc_gross = v.g,
	calc_net = v.n, calc_income_tax = v.it, calc_employee_social = v.es, calc_employer_cost = v.ec,
	calc_overtime = v.ot, calc_advance = v.adv`

const calcCacheValueColumns = `k, eg, ok, g, n, it, es, ec, ot, adv`

func (calc entryCalc) args() []any {
	ok := int64(0)
	if calc.ok {
		ok = 1
	}
	return []any{calc.key, calc.engineGross, ok, calc.gross, calc.net, calc.incomeTax,
		calc.employeeSocial, calc.employerCost, calc.ovt, calc.advance}
}

const calcCacheValuePlaceholders = `?::text, ?::bigint, ?::bigint, ?::bigint, ?::bigint, ?::bigint, ?::bigint, ?::bigint, ?::bigint, ?::bigint`

// batchRows is the number of VALUES rows per statement: it keeps every batch
// far below PostgreSQL's 65 535 bind parameters.
const batchRows = 500

// storeCalcCache writes back computed caches. It is best effort: a failure
// (lock held by a writer, read-only session) only means the next read
// recalculates. Rows are written in key order and give up quickly on a lock so
// they can never deadlock or slow down a real write.
func (store *Store) storeCalcCache(ctx context.Context, calcs []entryCalc) {
	if len(calcs) == 0 {
		return
	}
	sort.Slice(calcs, func(i, j int) bool {
		if calcs[i].period != calcs[j].period {
			return calcs[i].period < calcs[j].period
		}
		return calcs[i].employeeID < calcs[j].employeeID
	})
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SET LOCAL lock_timeout = '200ms'`); err != nil {
		return
	}
	for start := 0; start < len(calcs); start += batchRows {
		chunk := calcs[start:min(start+batchRows, len(calcs))]
		values := make([]string, len(chunk))
		args := []any{calcRev}
		for i, calc := range chunk {
			values[i] = `(?::text, ?::text, ` + calcCacheValuePlaceholders + `)`
			args = append(args, calc.period, calc.employeeID)
			args = append(args, calc.args()...)
		}
		// The trigger drops the values again if the snapshot changed since it was read.
		if _, err := tx.ExecContext(ctx, `UPDATE payroll_entries AS pe SET calc_rev = ?, `+calcCacheColumns+`
			FROM (VALUES `+strings.Join(values, ", ")+`) AS v(p, id, `+calcCacheValueColumns+`)
			WHERE pe.period = v.p AND pe.employee_id = v.id`, args...); err != nil {
			return
		}
	}
	_ = tx.Commit()
}

// periodGrossTotals returns the masse brute of each period (or of one period)
// as computed by the payroll engine. The gross_centimes column cannot be summed
// directly: for gross-entered employees it holds the typed gross, to which the
// engine adds the month's pay items. Frozen entries are summed from their
// cache; the others are decoded and computed as before.
func (store *Store) periodGrossTotals(ctx context.Context, period string) (map[string]int64, error) {
	filter, args := "", []any{calcRev}
	if period != "" {
		filter = ` AND pe.period = ?`
		args = append(args, period)
	}
	totals := map[string]int64{}
	rows, err := store.db.QueryContext(ctx, `SELECT pe.period, SUM(pe.calc_engine_gross)
		FROM payroll_entries pe JOIN employees e ON e.id = pe.employee_id
		WHERE pe.calc_rev = ?`+filter+` GROUP BY pe.period`, args...)
	if err != nil {
		return nil, fmt.Errorf("calcul de la masse brute: %w", err)
	}
	for rows.Next() {
		var month string
		var sum int64
		if err := rows.Scan(&month, &sum); err != nil {
			rows.Close()
			return nil, fmt.Errorf("calcul de la masse brute: %w", err)
		}
		totals[month] += sum
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("calcul de la masse brute: %w", err)
	}
	var fresh []entryCalc
	err = store.walkUncachedResults(ctx, filter, args, false, func(entry uncachedEntry) {
		if entry.frozen {
			calc := frozenCalc(entry.employee, entry.period, entry.snapshotJSON)
			fresh = append(fresh, calc)
			totals[entry.period] += calc.engineGross
			return
		}
		totals[entry.period] += entry.live.engineGross
	})
	if err != nil {
		return nil, fmt.Errorf("calcul de la masse brute: %w", err)
	}
	store.storeCalcCache(ctx, fresh)
	return totals, nil
}

// uncachedPredicate is "pe.calc_rev IS DISTINCT FROM ?" written so that
// payroll_entries_calc_idx can find the few rows without a valid cache (draft
// months) instead of scanning every entry: for text, a <> b is a < b or a > b
// (PostgreSQL collations used here are deterministic). It takes the revision twice.
const uncachedPredicate = `(pe.calc_rev IS NULL OR pe.calc_rev < ? OR pe.calc_rev > ?)`

// uncachedArgs repeats args[0] (the revision) for uncachedPredicate.
func uncachedArgs(args []any) []any {
	return append([]any{args[0], args[0]}, args[1:]...)
}

// RequirePeriod fails with GetPeriod's « période introuvable » when the month
// does not exist, without computing its totals (for existence-only callers).
func (store *Store) RequirePeriod(ctx context.Context, period string) error {
	exists, err := store.PeriodExists(ctx, period)
	if err != nil {
		return err
	}
	if !exists {
		return errors.New("période introuvable")
	}
	return nil
}

// PeriodExists reports whether a payroll month exists, without computing its
// totals (GetPeriod sums the masse brute).
func (store *Store) PeriodExists(ctx context.Context, period string) (bool, error) {
	var exists bool
	if err := store.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM payroll_periods WHERE period = ?)`, period).Scan(&exists); err != nil {
		return false, fmt.Errorf("lecture période: %w", err)
	}
	return exists, nil
}
