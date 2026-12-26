package store

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/cnss"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
)

func auditPreEstablished() string {
	fixed := func(value string, width int) string { return value + strings.Repeat(" ", width-len(value)) }
	a00 := "A00" + "00000000000001" + "A0" + strings.Repeat(" ", 241)
	a01 := "A01" + "1773341" + "202610" + fixed("ATLAS CONSEIL", 40) + fixed("SERVICES", 40) +
		fixed("1 RUE ATLAS", 120) + fixed("CASABLANCA", 20) + fixed("20000", 6) + "01" + "20261001" + "20261110"
	a02 := func(number, name string) string {
		return "A02" + "1773341" + "202610" + number + fixed(name, 60) + "00" + "000000" + "000000" + "000000" + strings.Repeat(" ", 155)
	}
	a03 := "A03" + "1773341" + "202610" + "000002" + "000000" + "000000000000" + "000000000000" +
		"000000000000" + fmt.Sprintf("%015d", 168764720+170000001) + strings.Repeat(" ", 181)
	return strings.Join([]string{a00, a01, a02("168764720", "AMINE ALAOUI"), a02("170000001", "SARA IDRISSI"), a03}, "\n") + "\n"
}

// auditBDS exports the month's e-BDS and the days declared per CNSS number.
func auditBDS(t *testing.T, db *Store, period string) (string, map[string]int) {
	t.Helper()
	ctx := context.Background()
	source, _, err := cnss.OpenPayrollSourceWith(ctx, t.TempDir()+"/cnss.db", func(yield func(payroll.Employee) error) error {
		return db.WalkPeriodEmployees(ctx, period, yield)
	}, cnss.DeclarationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	days := map[string]int{}
	for _, number := range []string{"168764720", "170000001"} {
		declaration, found, err := source.Existing(number)
		if err != nil || !found {
			t.Fatalf("%s: %v, %v", number, found, err)
		}
		days[number] = declaration.Days
	}
	var out bytes.Buffer
	if _, err := cnss.Generate(strings.NewReader(auditPreEstablished()), &out, source); err != nil {
		t.Fatal(err)
	}
	return out.String(), days
}

// Declared days are a per-day count of the navette (a half day counts a
// day: 24 full + 2 half days = 26), the days typed rounded up without one;
// a closed month exports exactly what it declared, also when it was closed
// before this rule (rounded down then) and whatever changes afterwards.
func TestCNSSDaysPerDayAndClosedMonthsFrozen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	navette := payroll.Employee{ID: "EMP-K01", FirstName: "Amine", LastName: "Alaoui", CIN: "AB123456", CNSS: "168764720",
		DaysWorked: 26, BaseSalaryCentimes: 520_000, SiteID: "SITE-01"}
	typed := payroll.Employee{ID: "EMP-K02", FirstName: "Sara", LastName: "Idrissi", CIN: "BE123456", CNSS: "170000001",
		DaysWorked: 26, BaseSalaryCentimes: 520_000, SiteID: "SITE-01"}
	for _, e := range []payroll.Employee{navette, typed} {
		if err := db.Upsert(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	setup := func(period string) {
		t.Helper()
		if _, err := db.CreatePeriod(ctx, CreatePeriodInput{Period: period}); err != nil {
			t.Fatal(err)
		}
		entries := []NavetteEntry{}
		for day := 1; day <= 26; day++ {
			code := "P"
			if day > 24 {
				code = "P/ABS"
			}
			entries = append(entries, NavetteEntry{EmployeeID: "EMP-K01", Month: period, Day: day, Code: code})
		}
		if _, err := db.SaveNavetteBulk(ctx, "SITE-01", period, entries); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ApplyNavetteToPeriod(ctx, "SITE-01", period); err != nil {
			t.Fatal(err)
		}
		row, _ := db.GetPeriodEmployee(ctx, period, "EMP-K02")
		row.DaysWorked, row.HalfDay = 25, true
		if err := db.SavePeriodEmployee(ctx, period, row); err != nil {
			t.Fatal(err)
		}
	}
	setup("2026-10")
	if row, _ := db.GetPeriodEmployee(ctx, "2026-10", "EMP-K01"); row.DaysWorked != 25 || row.CNSSDays != 26 {
		t.Fatalf("navette line: days %d cnss %d", row.DaysWorked, row.CNSSDays)
	}
	if _, days := auditBDS(t, db, "2026-10"); days["168764720"] != 26 || days["170000001"] != 26 {
		t.Fatalf("open month days %v, want 26 / 26", days)
	}
	if err := db.ClosePeriod(ctx, "2026-10"); err != nil {
		t.Fatal(err)
	}
	closed, days := auditBDS(t, db, "2026-10")
	if days["168764720"] != 26 || days["170000001"] != 26 {
		t.Fatalf("closed month days %v, want 26 / 26", days)
	}
	// A month closed by an earlier version: its snapshot has no cnssDays, and
	// it declared the days worked, rounded down.
	setup("2026-11")
	if err := db.ClosePeriod(ctx, "2026-11"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.ExecContext(ctx, `UPDATE payroll_entries SET snapshot_json = (snapshot_json::jsonb - 'cnssDays')::text WHERE period = '2026-11'`); err != nil {
		t.Fatal(err)
	}
	legacy, days := auditBDS(t, db, "2026-11")
	if days["168764720"] != 25 || days["170000001"] != 25 {
		t.Fatalf("month closed before the rule: days %v, want 25 / 25 (as declared then)", days)
	}
	// Later edits of the live data never change a closed month's file.
	more := []NavetteEntry{}
	for _, period := range []string{"2026-10", "2026-11"} {
		for day := 25; day <= 28; day++ {
			more = append(more, NavetteEntry{EmployeeID: "EMP-K01", Month: period, Day: day, Code: "P"})
		}
		if _, err := db.SaveNavetteBulk(ctx, "SITE-01", period, more); err != nil {
			t.Fatal(err)
		}
		more = more[:0]
	}
	fiche, _ := db.GetEmployee(ctx, "EMP-K02")
	fiche.DaysWorked = 20
	if err := db.Upsert(ctx, fiche); err != nil {
		t.Fatal(err)
	}
	if again, _ := auditBDS(t, db, "2026-10"); again != closed {
		t.Fatal("closed month e-BDS changed after later edits")
	}
	if again, _ := auditBDS(t, db, "2026-11"); again != legacy {
		t.Fatal("e-BDS of a month closed before the rule changed")
	}
}

// The navette's CNSS count is kept while the line's days are unchanged (an
// overtime edit), dropped when the days are retyped by hand.
func TestCNSSDaysDroppedWhenDaysRetyped(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	e := payroll.Employee{ID: "EMP-K03", FirstName: "Amine", LastName: "Alaoui", CIN: "AB123456", CNSS: "168764720",
		DaysWorked: 26, BaseSalaryCentimes: 520_000, SiteID: "SITE-01"}
	if err := db.Upsert(ctx, e); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreatePeriod(ctx, CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	entries := []NavetteEntry{}
	for day := 1; day <= 26; day++ {
		entries = append(entries, NavetteEntry{EmployeeID: e.ID, Month: "2026-10", Day: day, Code: "P/ABS"})
	}
	if _, err := db.SaveNavetteBulk(ctx, "SITE-01", "2026-10", entries); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ApplyNavetteToPeriod(ctx, "SITE-01", "2026-10"); err != nil {
		t.Fatal(err)
	}
	row, _ := db.GetPeriodEmployee(ctx, "2026-10", e.ID)
	if row.DaysWorked != 13 || row.CNSSDays != 26 || payroll.CNSSDeclaredDays(row, 1) != 26 {
		t.Fatalf("26 half days: days %d cnss %d", row.DaysWorked, row.CNSSDays)
	}
	row.OvertimeHours25 = 2
	if err := db.SavePeriodEmployee(ctx, "2026-10", row); err != nil {
		t.Fatal(err)
	}
	if row, _ = db.GetPeriodEmployee(ctx, "2026-10", e.ID); row.CNSSDays != 26 {
		t.Fatalf("overtime edit dropped the navette count: %d", row.CNSSDays)
	}
	row.DaysWorked = 20
	if err := db.SavePeriodEmployee(ctx, "2026-10", row); err != nil {
		t.Fatal(err)
	}
	row, _ = db.GetPeriodEmployee(ctx, "2026-10", e.ID)
	if got := payroll.CNSSDeclaredDays(row, 1); row.CNSSDays != 0 || got != 20 {
		t.Fatalf("days retyped to 20: cnss %d declared %d, want 0 / 20", row.CNSSDays, got)
	}
}

// A month copied from another starts its CNSS days over with its days
// (monthly, like the half day): the source's navette count is not carried.
// The source line of a poste that received the close holds the count frozen
// at close, the closer's does not: carrying it made the copies differ
// between postes (e2e r8).
func TestCopiedMonthDropsCNSSDays(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	employee := payroll.Employee{ID: "EMP-K03", FirstName: "Amine", LastName: "Alaoui", CIN: "AB123456", CNSS: "168764720",
		DaysWorked: 26, BaseSalaryCentimes: 520_000, SiteID: "SITE-01"}
	if err := db.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreatePeriod(ctx, CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	entries := []NavetteEntry{}
	for day := 1; day <= 25; day++ {
		entries = append(entries, NavetteEntry{EmployeeID: "EMP-K03", Month: "2026-10", Day: day, Code: "P"})
	}
	if _, err := db.SaveNavetteBulk(ctx, "SITE-01", "2026-10", entries); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ApplyNavetteToPeriod(ctx, "SITE-01", "2026-10"); err != nil {
		t.Fatal(err)
	}
	if row, _ := db.GetPeriodEmployee(ctx, "2026-10", "EMP-K03"); row.CNSSDays != 25 {
		t.Fatalf("source cnssDays %d, want 25", row.CNSSDays)
	}
	if _, err := db.CreatePeriod(ctx, CreatePeriodInput{Period: "2026-11", CopyFrom: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	if row, _ := db.GetPeriodEmployee(ctx, "2026-11", "EMP-K03"); row.CNSSDays != 0 || row.DaysWorked != 26 {
		t.Fatalf("copied line: days %d cnssDays %d, want 26 and 0", row.DaysWorked, row.CNSSDays)
	}
}
