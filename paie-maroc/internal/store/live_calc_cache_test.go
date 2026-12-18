package store

import (
	"context"
	"fmt"
	"sync"
	"testing"
)

func liveDigestOf(t *testing.T, database *Store, period, id string) string {
	t.Helper()
	var digest string
	if err := database.db.QueryRow(`SELECT `+liveDigestSQL+` FROM payroll_entries pe JOIN employees e ON e.id = pe.employee_id
		WHERE pe.period = ? AND pe.employee_id = ?`, period, id).Scan(&digest); err != nil {
		t.Fatal(err)
	}
	return digest
}

func liveMemoSize(database *Store) int {
	database.live.mu.Lock()
	defer database.live.mu.Unlock()
	return len(database.live.entries)
}

// Every input decodePeriodEmployee reads changes the digest, and after each
// change the memoised totals still equal the pre-cache implementation.
func TestLiveMemoFollowsEveryInput(t *testing.T) {
	t.Parallel()
	database := seedCacheStore(t, 12, []string{"2026-01", "2026-02", "2026-03"}, 1) // 1 closed, 2 drafts
	assertCacheEquivalent(t, database, "seeded")
	// The two draft months are memoised (the closed one was too while it was
	// a draft, during seeding: harmless, its entries are frozen now).
	if n := liveMemoSize(database); n < 2*12 {
		t.Fatalf("memo holds %d entries, want at least %d", n, 2*12)
	}
	// One column at a time, on one draft entry (the others stay memo hits).
	for i, change := range []string{
		`UPDATE employees SET first_name = 'Samir' WHERE id = 'E00004'`,
		`UPDATE employees SET last_name = 'Bennani' WHERE id = 'E00004'`,
		`UPDATE employees SET cin = 'ZZ999999' WHERE id = 'E00004'`,
		`UPDATE employees SET cnss = '123456789' WHERE id = 'E00004'`,
		`UPDATE employees SET rib = '011780000012345678901296' WHERE id = 'E00004'`,
		`UPDATE employees SET hire_date = '2001-03-04' WHERE id = 'E00004'`,
		`UPDATE employees SET job_title = 'Chef' WHERE id = 'E00004'`,
		`UPDATE employees SET site_id = 'SITE-02' WHERE id = 'E00004'`,
		`UPDATE employees SET profile_json = replace(profile_json, '}', ',"department":"X"}') WHERE id = 'E00004'`,
		`UPDATE payroll_entries SET days_worked = 20 WHERE period = '2026-03' AND employee_id = 'E00004'`,
		`UPDATE payroll_entries SET dependants = 3 WHERE period = '2026-03' AND employee_id = 'E00004'`,
		`UPDATE payroll_entries SET gross_centimes = gross_centimes + 12345 WHERE period = '2026-03' AND employee_id = 'E00004'`,
		`UPDATE payroll_entries SET exempt_centimes = exempt_centimes + 500 WHERE period = '2026-03' AND employee_id = 'E00004'`,
		`UPDATE payroll_entries SET advance_centimes = 10000 WHERE period = '2026-03' AND employee_id = 'E00004'`,
		`UPDATE payroll_entries SET variables_json = '{"overtimeHours25":3}' WHERE period = '2026-03' AND employee_id = 'E00004'`,
		`UPDATE payroll_entries SET snapshot_json = '{"id":"OTHER"}' WHERE period = '2026-03' AND employee_id = 'E00004'`,
	} {
		before := liveDigestOf(t, database, "2026-03", "E00004")
		if _, err := database.db.Exec(change); err != nil {
			t.Fatalf("%s: %v", change, err)
		}
		if after := liveDigestOf(t, database, "2026-03", "E00004"); after == before {
			t.Fatalf("%s: digest unchanged", change)
		}
		assertCacheEquivalent(t, database, fmt.Sprintf("change %d", i))
	}
	// Master edits reach every draft month of that employee.
	if _, err := database.db.Exec(`UPDATE employees SET gross_centimes = gross_centimes + 77777,
		profile_json = replace(profile_json, '"baseSalaryCentimes":', '"baseSalaryCentimes":1') WHERE id = 'E00005'`); err != nil {
		t.Fatal(err)
	}
	assertCacheEquivalent(t, database, "master edit")
	ctx := context.Background()
	edited := cacheTestEmployee("E00006", 6)
	edited.GrossCentimes += 99_999
	if err := database.SavePeriodEmployee(ctx, "2026-02", edited); err != nil {
		t.Fatal(err)
	}
	assertCacheEquivalent(t, database, "saved")
	// Removing and re-adding an employee, deleting a month.
	if _, err := database.RemoveEmployeeFromPeriod(ctx, "2026-03", "E00007"); err != nil {
		t.Fatal(err)
	}
	assertCacheEquivalent(t, database, "removed")
	if _, err := database.AddEmployeesToPeriod(ctx, "2026-03", []string{"E00007"}); err != nil {
		t.Fatal(err)
	}
	assertCacheEquivalent(t, database, "re-added")
	if err := database.DeletePeriod(ctx, "2026-03"); err != nil {
		t.Fatal(err)
	}
	assertCacheEquivalent(t, database, "month deleted")
}

// Readers and writers at once (run with -race): totals stay those of the
// pre-cache implementation once the writes settle.
func TestLiveMemoConcurrentReadersAndWriters(t *testing.T) {
	t.Parallel()
	database := seedCacheStore(t, 20, []string{"2026-01", "2026-02"}, 1)
	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for reader := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 10 {
				if reader%2 == 0 {
					if _, err := database.ListPeriods(ctx); err != nil {
						errs <- err
					}
				} else if _, err := database.periodTrends(ctx, 12); err != nil {
					errs <- err
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := range 10 {
			edited := cacheTestEmployee(fmt.Sprintf("E%05d", i), i)
			edited.GrossCentimes += int64(1_000 * (i + 1))
			edited.TargetNetCentimes = 0
			if err := database.SavePeriodEmployee(ctx, "2026-02", edited); err != nil {
				errs <- err
			}
		}
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	assertCacheEquivalent(t, database, "after concurrent writes")
}
