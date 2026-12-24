package store

import (
	"context"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// The persisted calc cache is stamped with the fingerprint of the embedded
// rules files: a build whose rules differ (a new year, a corrected value)
// misses every stamped row and recomputes it.
func TestCalcCacheRevisionFollowsRulesFiles(t *testing.T) {
	t.Parallel()
	fingerprint := payroll.RulesFingerprint()
	if len(fingerprint) != 16 || !strings.Contains(calcRev, "/"+fingerprint+"/") {
		t.Fatalf("calcRev %q does not carry the rules fingerprint %q", calcRev, fingerprint)
	}
}

// A row cached by a build with other rules files (same engine version and
// format, another fingerprint) holding a wrong net is not trusted: the totals
// are recomputed and the row is stamped again with this build's revision.
func TestCalcCacheRecomputesRowsOfOtherRulesFiles(t *testing.T) {
	t.Parallel()
	database := seedCacheStore(t, 6, []string{"2026-11", "2026-12"}, 2)
	otherRules := strings.Replace(calcRev, "/"+payroll.RulesFingerprint()+"/", "/0000000000000000/", 1)
	if otherRules == calcRev {
		t.Fatal("fingerprint not found in calcRev")
	}
	if _, err := database.db.Exec(`UPDATE payroll_entries SET calc_rev = ?, calc_net = 1, calc_gross = 1`, otherRules); err != nil {
		t.Fatal(err)
	}
	if n := cachedRows(t, database); n != 0 {
		t.Fatalf("%d rows still trusted", n)
	}
	assertCacheEquivalent(t, database, "other rules files")
	if n := cachedRows(t, database); n != 2*6 {
		t.Fatalf("restamped %d rows, want %d", n, 2*6)
	}
}

// Upgrade with open months: months whose items were saved without « soumis
// ancienneté » keep exactly their totals (bonus on base and overtime only);
// a month created from them writes the item-type defaults and gets the new
// base. Nothing is local to a poste: a second store holding the same rows
// (relay, restored backup), whatever its upgrade date, computes the same pay.
func TestSeniorityUpgradeKeepsOpenMonthsAndPostesAgree(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	legacy := `{"pay":{"baseSalaryCentimes":500000},"items":[{"code":"3010","label":"Prime de rendement","kind":"gain","amountCentimes":60000,"taxable":true}]}`
	setup := func() *Store {
		database := seedCacheStore(t, 0, nil, 0)
		employee := cacheTestEmployee("E00001", 1)
		employee.GrossCentimes, employee.BaseSalaryCentimes, employee.HireDate = 0, 500_000, "2016-01-01"
		if err := database.Upsert(ctx, employee); err != nil {
			t.Fatal(err)
		}
		if _, err := database.CreatePeriod(ctx, CreatePeriodInput{Period: "2026-10"}); err != nil {
			t.Fatal(err)
		}
		// As v0.5.29 stored it: no seniority key.
		if _, err := database.db.Exec(`UPDATE payroll_entries SET variables_json = ? WHERE period = '2026-10'`, legacy); err != nil {
			t.Fatal(err)
		}
		return database
	}
	result := func(database *Store, month string) payroll.Result {
		t.Helper()
		got, err := database.GetPeriodEmployee(ctx, month, "E00001")
		if err != nil {
			t.Fatal(err)
		}
		row, err := payroll.Calculate(got)
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	posteA, posteB := setup(), setup()
	// v0.5.29: 10 % of 5 000 = 500; gross 5 000 + 600 + 500.
	old := result(posteA, "2026-10")
	if old.SeniorityBonus != 50_000 || old.Employee.GrossCentimes != 610_000 {
		t.Fatalf("open month before the upgrade changed: bonus %d gross %d", old.SeniorityBonus, old.Employee.GrossCentimes)
	}
	trends, err := posteA.periodTrends(ctx, 12)
	if err != nil {
		t.Fatal(err)
	}
	for _, trend := range trends {
		if trend.Period == "2026-10" && (trend.Gross != old.Employee.GrossCentimes || trend.Net != old.NetPay) {
			t.Fatalf("2026-10 totals %d / %d, want %d / %d", trend.Gross, trend.Net, old.Employee.GrossCentimes, old.NetPay)
		}
	}
	// A navette refresh or a master edit re-encodes the old month without adding the prime.
	tx, err := posteA.q().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := refreshPeriodEntries(ctx, tx, "2026-10", true, false); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if again := result(posteA, "2026-10"); again.SeniorityBonus != 50_000 {
		t.Fatalf("refresh changed the old month: bonus %d", again.SeniorityBonus)
	}
	// Poste A creates the next month from it: explicit flags, new base.
	if _, err := posteA.CreatePeriod(ctx, CreatePeriodInput{Period: "2026-11", CopyFrom: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	next := result(posteA, "2026-11")
	if next.SeniorityBonus != 56_000 {
		t.Fatalf("new month: bonus %d, want 56 000 (prime in the base)", next.SeniorityBonus)
	}
	var created string
	if err := posteA.db.QueryRow(`SELECT variables_json FROM payroll_entries WHERE period = '2026-11'`).Scan(&created); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(created, `"seniority":true`) {
		t.Fatalf("new month flags not stored: %s", created)
	}
	// Poste B (upgraded another day) receives the rows as the relay carries them.
	if _, err := posteB.CreatePeriod(ctx, CreatePeriodInput{Period: "2026-11"}); err != nil {
		t.Fatal(err)
	}
	if _, err := posteB.db.Exec(`UPDATE payroll_entries SET variables_json = ? WHERE period = '2026-11'`, created); err != nil {
		t.Fatal(err)
	}
	for _, month := range []string{"2026-10", "2026-11"} {
		a, b := result(posteA, month), result(posteB, month)
		if a.Employee.GrossCentimes != b.Employee.GrossCentimes || a.NetPay != b.NetPay {
			t.Fatalf("%s: poste A %d / %d, poste B %d / %d", month, a.Employee.GrossCentimes, a.NetPay, b.Employee.GrossCentimes, b.NetPay)
		}
	}
}

// An open month saved before « soumis ancienneté » is read with the flag
// false (its pay unchanged); a form saving it back unchanged keeps the flag
// unset, so the month keeps its totals and the next month created from it
// still writes the item-type default, whoever opened the month.
func TestSeniorityLegacyFlagSurvivesFormSave(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := seedCacheStore(t, 0, nil, 0)
	employee := cacheTestEmployee("E00001", 1)
	employee.GrossCentimes, employee.BaseSalaryCentimes, employee.HireDate = 0, 500_000, "2016-01-01"
	if err := database.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreatePeriod(ctx, CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	legacy := `{"pay":{"baseSalaryCentimes":500000},"items":[{"code":"3010","label":"Prime de rendement","kind":"gain","amountCentimes":60000,"taxable":true}]}`
	if _, err := database.db.Exec(`UPDATE payroll_entries SET variables_json = ? WHERE period = '2026-10'`, legacy); err != nil {
		t.Fatal(err)
	}
	bonus := func(month string) int64 {
		t.Helper()
		got, err := database.GetPeriodEmployee(ctx, month, "E00001")
		if err != nil {
			t.Fatal(err)
		}
		row, err := payroll.Calculate(got)
		if err != nil {
			t.Fatal(err)
		}
		return row.SeniorityBonus
	}
	// The form reads the month and saves it back (UI path: explicit flags).
	read, err := database.GetPeriodEmployee(ctx, "2026-10", "E00001")
	if err != nil {
		t.Fatal(err)
	}
	if len(read.Items) != 1 || read.Items[0].Seniority == nil || *read.Items[0].Seniority {
		t.Fatalf("legacy item read as %+v, want an explicit false", read.Items)
	}
	read.Items = payroll.WithSeniorityFlags(read.Items, true)
	if err := database.SavePeriodEmployee(ctx, "2026-10", read); err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := database.db.QueryRow(`SELECT variables_json FROM payroll_entries WHERE period = '2026-10'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored, `"seniority"`) {
		t.Fatalf("form save wrote the legacy flag: %s", stored)
	}
	if got := bonus("2026-10"); got != 50_000 {
		t.Fatalf("open month after a form save: bonus %d, want 50 000", got)
	}
	if _, err := database.CreatePeriod(ctx, CreatePeriodInput{Period: "2026-11", CopyFrom: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	if got := bonus("2026-11"); got != 56_000 {
		t.Fatalf("new month: bonus %d, want 56 000 (prime in the base)", got)
	}
	// A box ticked in the form is kept explicitly.
	ticked, err := database.GetPeriodEmployee(ctx, "2026-10", "E00001")
	if err != nil {
		t.Fatal(err)
	}
	yes := true
	ticked.Items[0].Seniority = &yes
	if err := database.SavePeriodEmployee(ctx, "2026-10", ticked); err != nil {
		t.Fatal(err)
	}
	if got := bonus("2026-10"); got != 56_000 {
		t.Fatalf("ticked: bonus %d, want 56 000", got)
	}
}
