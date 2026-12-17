package store

import (
	"context"
	"fmt"
	"hash/crc32"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
)

// ---- Oracles: the implementations before the calc cache, kept verbatim. ----

func (store *Store) legacyPeriodGrossTotals(ctx context.Context, period string) (map[string]int64, error) {
	query := `SELECT pe.period, e.id, e.hire_date, pe.days_worked, pe.gross_centimes, pe.exempt_centimes,
		e.profile_json, pe.variables_json, pe.snapshot_json
		FROM payroll_entries pe JOIN employees e ON e.id = pe.employee_id`
	args := []any{}
	if period != "" {
		query += ` WHERE pe.period = ?`
		args = append(args, period)
	}
	rows, err := store.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	totals := map[string]int64{}
	for rows.Next() {
		var month, profileJSON, variablesJSON, snapshotJSON string
		var employee payroll.Employee
		if err := rows.Scan(&month, &employee.ID, &employee.HireDate, &employee.DaysWorked,
			&employee.GrossCentimes, &employee.ExemptCentimes, &profileJSON, &variablesJSON, &snapshotJSON); err != nil {
			return nil, err
		}
		decodePeriodEmployee(&employee, month, profileJSON, variablesJSON, snapshotJSON)
		totals[month] += engineGross(employee)
	}
	return totals, rows.Err()
}

// legacyListPeriodGross is the old ListPeriods' GrossCentimes per period.
func (store *Store) legacyListPeriodGross(ctx context.Context) (map[string]int64, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT period FROM payroll_periods`)
	if err != nil {
		return nil, err
	}
	var periods []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		periods = append(periods, p)
	}
	rows.Close()
	totals, err := store.legacyPeriodGrossTotals(ctx, "")
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, p := range periods {
		out[p] = totals[p]
	}
	return out, nil
}

func (store *Store) legacyTrends(ctx context.Context, months int) ([]PeriodTrend, error) {
	periods, err := store.ListPeriods(ctx)
	if err != nil {
		return nil, err
	}
	sort.Slice(periods, func(i, j int) bool { return periods[i].Period < periods[j].Period })
	if len(periods) > months {
		periods = periods[len(periods)-months:]
	}
	var out []PeriodTrend
	for _, period := range periods {
		trend := PeriodTrend{Period: period.Period, Status: period.Status}
		err := store.WalkPeriodEmployees(ctx, period.Period, func(e payroll.Employee) error {
			row, err := payroll.Calculate(e)
			if err != nil {
				trend.Errors++
				return nil
			}
			trend.Headcount++
			trend.Gross += row.Employee.GrossCentimes
			trend.Net += row.NetPay
			trend.IncomeTax += row.IncomeTax
			trend.EmployeeSocial += row.EmployeeCNSS + row.EmployeeAMO + row.EmployeeCIMR + row.MutuelleEmployee
			trend.EmployerCharges += row.EmployerCost - row.Employee.GrossCentimes
			trend.EmployerCost += row.EmployerCost
			trend.Overtime += row.OvertimePay
			trend.Advances += row.Employee.AdvanceCentimes
			return nil
		})
		if err != nil {
			return nil, err
		}
		out = append(out, trend)
	}
	return out, nil
}

// ---- Helpers ----

func cacheTestEmployee(id string, n int) payroll.Employee {
	sum := crc32.ChecksumIEEE([]byte(id))
	first := fmt.Sprintf("011780%016d", sum)
	key, _ := exporter.RIBKey(first)
	e := payroll.Employee{
		ID: id, FirstName: "Amine", LastName: "Alaoui" + id, CIN: fmt.Sprintf("AB%06d", n), // n is unique per seed; a hashed CIN collides at ~1k rows
		RIB: first + key, DaysWorked: 26, GrossCentimes: int64(400_000 + (n%37)*13_571),
		Dependants: n % 4, HireDate: fmt.Sprintf("%04d-%02d-%02d", 1998+n%27, 1+n%12, 1+n%28),
	}
	switch n % 4 {
	case 1: // salaried with overtime
		e.BaseSalaryCentimes, e.OvertimeHours25 = int64(500_000+(n%11)*7_777), float64(n%5)
	case 2: // net → brut
		e.TargetNetCentimes = int64(450_000 + (n%9)*10_001)
	case 3: // typed gross with items
		e.Items = []payroll.PayItem{{Code: "PR01", Label: "Prime", Kind: payroll.ItemGain, AmountCentimes: int64(10_000 + n), Taxable: true},
			{Code: "IT01", Label: "Transport", Kind: payroll.ItemGain, AmountCentimes: 30_000}}
	}
	return e
}

func seedCacheStore(tb testing.TB, employees int, months []string, closeUpTo int) *Store {
	tb.Helper()
	database, err := Open(pgtest.DSN(tb))
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = database.Close() })
	ctx := context.Background()
	for i := range employees {
		if err := database.Upsert(ctx, cacheTestEmployee(fmt.Sprintf("E%05d", i), i)); err != nil {
			tb.Fatal(err)
		}
	}
	for i, month := range months {
		input := CreatePeriodInput{Period: month}
		if i > 0 {
			input.CopyFrom = months[i-1]
		}
		if _, err := database.CreatePeriod(ctx, input); err != nil {
			tb.Fatal(err)
		}
		if i < closeUpTo {
			if err := database.ClosePeriod(ctx, month); err != nil {
				tb.Fatal(err)
			}
		}
	}
	return database
}

func assertCacheEquivalent(t *testing.T, database *Store, label string) {
	t.Helper()
	ctx := context.Background()
	want, err := database.legacyListPeriodGross(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wantTrends, err := database.legacyTrends(ctx, 36)
	if err != nil {
		t.Fatal(err)
	}
	// Twice: the first read may fill the cache, the second reads it.
	for pass := range 2 {
		periods, err := database.ListPeriods(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(periods) != len(want) {
			t.Fatalf("%s/%d: %d periods, want %d", label, pass, len(periods), len(want))
		}
		for _, p := range periods {
			if p.GrossCentimes != want[p.Period] {
				t.Fatalf("%s/%d: ListPeriods %s gross %d, legacy %d", label, pass, p.Period, p.GrossCentimes, want[p.Period])
			}
			one, err := database.GetPeriod(ctx, p.Period)
			if err != nil {
				t.Fatal(err)
			}
			if one.GrossCentimes != want[p.Period] {
				t.Fatalf("%s/%d: GetPeriod %s gross %d, legacy %d", label, pass, p.Period, one.GrossCentimes, want[p.Period])
			}
		}
		for _, months := range []int{36, 3, 1} {
			got, err := database.periodTrends(ctx, months)
			if err != nil {
				t.Fatal(err)
			}
			expected := wantTrends
			if len(expected) > months {
				expected = expected[len(expected)-months:]
			}
			if !reflect.DeepEqual(got, expected) {
				t.Fatalf("%s/%d: trends(%d)\n got %+v\nwant %+v", label, pass, months, got, expected)
			}
		}
		dashboard, err := database.Dashboard(ctx, 36)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(dashboard.Trend, wantTrends) {
			t.Fatalf("%s/%d: Dashboard trend differs", label, pass)
		}
	}
}

func cachedRows(t *testing.T, database *Store) int {
	t.Helper()
	var n int
	if err := database.db.QueryRow(`SELECT count(*) FROM payroll_entries WHERE calc_rev = ?`, calcRev).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// ---- Tests ----

func TestCalcCacheMatchesLegacyThroughMutations(t *testing.T) {
	t.Parallel()
	months := []string{"2025-11", "2025-12", "2026-01", "2026-02", "2026-03"}
	database := seedCacheStore(t, 24, months, 3) // 3 closed, 2 drafts
	ctx := context.Background()
	if n := cachedRows(t, database); n != 3*24 {
		t.Fatalf("ClosePeriod cached %d rows, want %d", n, 3*24)
	}
	assertCacheEquivalent(t, database, "seeded")

	// Legacy rows: cache cleared (as on an existing customer database).
	if _, err := database.db.Exec(`UPDATE payroll_entries SET calc_rev = NULL, calc_key = NULL, calc_engine_gross = NULL WHERE employee_id < 'E00010'`); err != nil {
		t.Fatal(err)
	}
	assertCacheEquivalent(t, database, "legacy rows")
	if n := cachedRows(t, database); n != 3*24 {
		t.Fatalf("lazy backfill cached %d rows, want %d", n, 3*24)
	}

	// Stale engine revision.
	if _, err := database.db.Exec(`UPDATE payroll_entries SET calc_rev = 'old-build' WHERE employee_id >= 'E00020'`); err != nil {
		t.Fatal(err)
	}
	assertCacheEquivalent(t, database, "old revision")

	// Master hire date moved across a seniority tier: drafts change, frozen months do not.
	if _, err := database.db.Exec(`UPDATE employees SET hire_date = '2005-01-01' WHERE id IN ('E00001', 'E00005')`); err != nil {
		t.Fatal(err)
	}
	assertCacheEquivalent(t, database, "hire date")

	// Navette-like write: days changed and snapshot dropped on a closed entry.
	if _, err := database.db.Exec(`UPDATE payroll_entries SET days_worked = 13, snapshot_json = '' WHERE period = '2025-12' AND employee_id = 'E00003'`); err != nil {
		t.Fatal(err)
	}
	assertCacheEquivalent(t, database, "navette")

	// Relay-like write: another snapshot, calc columns untouched → trigger must drop them.
	var snapshot string
	if err := database.db.QueryRow(`SELECT snapshot_json FROM payroll_entries WHERE period = '2025-11' AND employee_id = 'E00007'`).Scan(&snapshot); err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(snapshot, `"daysWorked":26`, `"daysWorked":11`, 1)
	if changed == snapshot {
		t.Fatalf("snapshot not modified: %s", snapshot)
	}
	if _, err := database.db.Exec(`UPDATE payroll_entries SET snapshot_json = ? WHERE period = '2025-11' AND employee_id = 'E00007'`, changed); err != nil {
		t.Fatal(err)
	}
	var rev *string
	if err := database.db.QueryRow(`SELECT calc_rev FROM payroll_entries WHERE period = '2025-11' AND employee_id = 'E00007'`).Scan(&rev); err != nil {
		t.Fatal(err)
	}
	if rev != nil {
		t.Fatal("trigger kept the cache of a rewritten snapshot")
	}
	assertCacheEquivalent(t, database, "relay snapshot")

	// Restore/relay insert without the columns, and an insert carrying a forged cache.
	if _, err := database.db.Exec(`DELETE FROM payroll_entries WHERE period = '2026-01' AND employee_id IN ('E00008', 'E00009')`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.db.Exec(`INSERT INTO payroll_entries (period, employee_id, days_worked, dependants, gross_centimes,
		exempt_centimes, advance_centimes, variables_json, snapshot_json) SELECT '2026-01', employee_id, days_worked, dependants,
		gross_centimes, exempt_centimes, advance_centimes, variables_json,
		replace(snapshot_json, '2025-12', '2025-12') FROM payroll_entries WHERE period = '2025-12' AND employee_id = 'E00008'`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.db.Exec(`INSERT INTO payroll_entries (period, employee_id, days_worked, dependants, gross_centimes,
		exempt_centimes, advance_centimes, variables_json, snapshot_json, calc_rev, calc_key, calc_engine_gross, calc_ok)
		SELECT '2026-01', employee_id, days_worked, dependants, gross_centimes, exempt_centimes, advance_centimes, variables_json,
		snapshot_json, calc_rev, calc_key, 999999999, 1 FROM payroll_entries WHERE period = '2025-12' AND employee_id = 'E00009'`); err != nil {
		t.Fatal(err)
	}
	assertCacheEquivalent(t, database, "insert without cache / forged cache")

	// Reopen, edit one employee, close again.
	if err := database.ReopenPeriod(ctx, "2026-01"); err != nil {
		t.Fatal(err)
	}
	edited := cacheTestEmployee("E00002", 2)
	edited.TargetNetCentimes = 0
	edited.GrossCentimes = 912_345
	if err := database.SavePeriodEmployee(ctx, "2026-01", edited); err != nil {
		t.Fatal(err)
	}
	assertCacheEquivalent(t, database, "reopened + edited")
	if err := database.ClosePeriod(ctx, "2026-01"); err != nil {
		t.Fatal(err)
	}
	assertCacheEquivalent(t, database, "closed again")

	// An entry the engine rejects counts as an error in both paths.
	if _, err := database.db.Exec(`UPDATE payroll_entries SET snapshot_json = replace(snapshot_json, '"daysWorked":26', '"daysWorked":-4')
		WHERE period = '2025-11' AND employee_id = 'E00011'`); err != nil {
		t.Fatal(err)
	}
	assertCacheEquivalent(t, database, "engine error")

	// Draft edits and roster changes after closing.
	if _, err := database.AddEmployeesToPeriod(ctx, "2026-03", []string{"E00003"}); err != nil {
		t.Fatal(err)
	}
	if _, err := database.RemoveEmployeeFromPeriod(ctx, "2026-03", "E00004"); err != nil {
		t.Fatal(err)
	}
	assertCacheEquivalent(t, database, "roster")
}

func TestBatchedWritesKeepRowsAndJournalOrder(t *testing.T) {
	t.Parallel()
	database := seedCacheStore(t, 1203, nil, 0) // > 2 batches
	ctx := context.Background()
	if _, err := database.db.Exec(`INSERT INTO payroll_periods (period) VALUES ('2026-05')`); err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, 1203)
	for i := 1202; i >= 0; i-- { // reverse order: the journal must follow `added`
		ids = append(ids, fmt.Sprintf("E%05d", i))
	}
	added, err := database.AddEmployeesToPeriod(ctx, "2026-05", ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(added) != 1203 {
		t.Fatalf("added %d", len(added))
	}
	rows, err := database.db.Query(`SELECT employee_id FROM employee_changes WHERE changes_json LIKE '%payrollMonth%' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var journal []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		journal = append(journal, id)
	}
	rows.Close()
	if !reflect.DeepEqual(journal, added) {
		t.Fatalf("journal order differs from added (%d vs %d rows)", len(journal), len(added))
	}
	// Every entry was refreshed with the computed gross, as per-row updates did.
	page, err := database.ListPeriodEmployees(ctx, "2026-05", "", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1203 {
		t.Fatalf("total %d", page.Total)
	}
	var mismatched int
	if err := database.db.QueryRow(`SELECT count(*) FROM payroll_entries pe JOIN employees e ON e.id = pe.employee_id
		WHERE pe.period = '2026-05' AND pe.gross_centimes <> e.gross_centimes
		AND substr(pe.employee_id, 2)::int % 4 <> 1`).Scan(&mismatched); err != nil { // n%4==1 is itemized pay: its month gross (prorated base + overtime) differs from the master by design
		t.Fatal(err)
	}
	if mismatched != 0 {
		t.Fatalf("%d entries not refreshed from master", mismatched)
	}
	assertCacheEquivalent(t, database, "batch")
	if err := database.ClosePeriod(ctx, "2026-05"); err != nil {
		t.Fatal(err)
	}
	if n := cachedRows(t, database); n != 1203 {
		t.Fatalf("cached %d", n)
	}
	assertCacheEquivalent(t, database, "batch closed")
}

func TestMedianIsUpperMiddleForEvenHeadcount(t *testing.T) {
	t.Parallel()
	database := seedCacheStore(t, 4, nil, 0)
	dashboard, err := database.Dashboard(context.Background(), 12)
	if err != nil {
		t.Fatal(err)
	}
	var grosses []int64
	if err := database.walkMasterEmployees(context.Background(), func(e payroll.Employee) error {
		g := e.GrossCentimes
		if e.BaseSalaryCentimes > 0 {
			g = e.BaseSalaryCentimes
		}
		grosses = append(grosses, g)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sort.Slice(grosses, func(i, j int) bool { return grosses[i] < grosses[j] })
	if dashboard.MedianGross != grosses[2] || grosses[1] == grosses[2] {
		t.Fatalf("median %d, sorted %v", dashboard.MedianGross, grosses)
	}
}

func TestPeriodExists(t *testing.T) {
	t.Parallel()
	database := seedCacheStore(t, 1, []string{"2026-01"}, 0)
	ctx := context.Background()
	if ok, err := database.PeriodExists(ctx, "2026-01"); err != nil || !ok {
		t.Fatalf("existing: %v %v", ok, err)
	}
	if ok, err := database.PeriodExists(ctx, "2026-02"); err != nil || ok {
		t.Fatalf("missing: %v %v", ok, err)
	}
}

func TestUniquenessChecksUseIndexes(t *testing.T) {
	t.Parallel()
	database := seedCacheStore(t, 1, nil, 0)
	tx, err := database.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`SET LOCAL enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`EXPLAIN SELECT id FROM employees WHERE cin = 'AB1' AND id <> 'X' LIMIT 1`,
		`EXPLAIN SELECT id FROM employees WHERE rib = '0' AND id <> 'X' LIMIT 1`,
		`EXPLAIN SELECT id FROM employees WHERE paie_profile(profile_json)->>'idDocNumber' = 'P1' AND paie_profile(profile_json)->>'idDocType' = 'passport' AND id <> 'X' LIMIT 1`,
	} {
		rows, err := tx.Query(query)
		if err != nil {
			t.Fatal(err)
		}
		var plan strings.Builder
		for rows.Next() {
			var line string
			_ = rows.Scan(&line)
			plan.WriteString(line + "\n")
		}
		rows.Close()
		if !strings.Contains(plan.String(), "_eq_idx") {
			t.Fatalf("%s\n%s", query, plan.String())
		}
	}
}

// ---- Benchmarks: 2 000 employees × 24 months (22 closed, 2 drafts). ----

var benchMonths = func() []string {
	var out []string
	for i := range 24 {
		out = append(out, fmt.Sprintf("%04d-%02d", 2025+i/12, 1+i%12))
	}
	return out
}()

func BenchmarkPeriodTotals(b *testing.B) {
	database := seedCacheStore(b, 2000, benchMonths, 22)
	ctx := context.Background()
	if _, err := database.ListPeriods(ctx); err != nil { // warm the cache
		b.Fatal(err)
	}
	b.Run("ListPeriods/legacy", func(b *testing.B) {
		for b.Loop() {
			if _, err := database.legacyListPeriodGross(ctx); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("ListPeriods/cached", func(b *testing.B) {
		for b.Loop() {
			if _, err := database.ListPeriods(ctx); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("DashboardTrend24/legacy", func(b *testing.B) {
		for b.Loop() {
			if _, err := database.legacyTrends(ctx, 24); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("DashboardTrend24/cached", func(b *testing.B) {
		for b.Loop() {
			if _, err := database.periodTrends(ctx, 24); err != nil {
				b.Fatal(err)
			}
		}
	})
}
