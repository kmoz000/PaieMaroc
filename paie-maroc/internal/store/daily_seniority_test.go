package store_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Daily pay is kept on the fiche and frozen in the month like hourly pay:
// the month computes paid days × daily rate.
func TestDailyPayStoredAndComputed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openStore(t)
	employee := validEmployee("EMP-D01", "168764720")
	employee.GrossCentimes, employee.DailyPaid, employee.DailyRateCentimes = 0, true, 15_000
	if err := db.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetEmployee(ctx, "EMP-D01")
	if err != nil || !got.DailyPaid || got.DailyRateCentimes != 15_000 {
		t.Fatalf("fiche: %+v, %v", got, err)
	}
	if _, err := db.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-09"}); err != nil {
		t.Fatal(err)
	}
	row, _ := db.GetPeriodEmployee(ctx, "2026-09", "EMP-D01")
	row.DaysWorked, row.HalfDay = 20, true
	if err := db.SavePeriodEmployee(ctx, "2026-09", row); err != nil {
		t.Fatal(err)
	}
	row, _ = db.GetPeriodEmployee(ctx, "2026-09", "EMP-D01")
	result, err := payroll.Calculate(row)
	if err != nil || !row.DailyPaid || result.BaseProrated != 307_500 {
		t.Fatalf("month: daily %v base %d, %v; want 307500", row.DailyPaid, result.BaseProrated, err)
	}
	// Leaving daily pay on the fiche applies to the open month.
	got.DailyPaid, got.DailyRateCentimes, got.BaseSalaryCentimes = false, 0, 500_000
	if err := db.Upsert(ctx, got); err != nil {
		t.Fatal(err)
	}
	if row, _ := db.GetPeriodEmployee(ctx, "2026-09", "EMP-D01"); row.DailyPaid || row.DailyRateCentimes != 0 {
		t.Fatalf("refreeze: %+v", row)
	}
}

func seniorStoreEmployee(id, cnss string) payroll.Employee {
	e := validEmployee(id, cnss)
	e.HireDate, e.GrossCentimes, e.BaseSalaryCentimes = "2018-01-01", 0, 500_000
	return e
}

// The company default resolves into the fiches that follow it and the open
// months are recomputed; a fiche's own choice wins; closed months keep
// their snapshot. Default on (setting absent) changes nothing.
func TestSeniorityDefaultResolvedAndClosedMonthFrozen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openStore(t)
	inherit := seniorStoreEmployee("EMP-S01", "168764720")
	forced := seniorStoreEmployee("EMP-S02", "123456789")
	forced.SeniorityMode = payroll.SeniorityOn
	for _, e := range []payroll.Employee{inherit, forced} {
		if err := db.Upsert(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-08"}); err != nil {
		t.Fatal(err)
	}
	before, _ := db.GetPeriodEmployee(ctx, "2026-08", "EMP-S01")
	if before.SeniorityOff {
		t.Fatal("default on: nothing set aside")
	}
	closedBefore, _ := payroll.Calculate(before)
	if closedBefore.SeniorityBonus == 0 {
		t.Fatal("expected a seniority bonus by default")
	}
	if err := db.ClosePeriod(ctx, "2026-08"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-09", CopyFrom: "2026-08"}); err != nil {
		t.Fatal(err)
	}
	settings, _ := db.GetCompanySettings(ctx)
	settings.SeniorityBonusOff = true
	if _, err := db.SaveCompanySettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	fiche, _ := db.GetEmployee(ctx, "EMP-S01")
	if !fiche.SeniorityOff || fiche.SeniorityMode != "" {
		t.Fatalf("inherit fiche: off %v mode %q", fiche.SeniorityOff, fiche.SeniorityMode)
	}
	open, _ := db.GetPeriodEmployee(ctx, "2026-09", "EMP-S01")
	if r, _ := payroll.Calculate(open); !open.SeniorityOff || r.SeniorityBonus != 0 || r.SeniorityWaivedBP == 0 {
		t.Fatalf("open month: off %v bonus %d", open.SeniorityOff, r.SeniorityBonus)
	}
	period, _ := db.GetPeriod(ctx, "2026-09")
	_ = period
	if keep, _ := db.GetPeriodEmployee(ctx, "2026-09", "EMP-S02"); keep.SeniorityOff {
		t.Fatal("a fiche forced on must keep the bonus")
	}
	closed, _ := db.GetPeriodEmployee(ctx, "2026-08", "EMP-S01")
	if r, _ := payroll.Calculate(closed); closed.SeniorityOff || r.SeniorityBonus != closedBefore.SeniorityBonus {
		t.Fatalf("closed month changed: off %v bonus %d", closed.SeniorityOff, r.SeniorityBonus)
	}
	// Back on: the resolved flag goes away again.
	settings.SeniorityBonusOff = false
	if _, err := db.SaveCompanySettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if fiche, _ := db.GetEmployee(ctx, "EMP-S01"); fiche.SeniorityOff {
		t.Fatal("default back on: still set aside")
	}
	// A fiche chosen off stays off whatever the default.
	off, _ := db.GetEmployee(ctx, "EMP-S02")
	off.SeniorityMode = payroll.SeniorityOff
	if err := db.Upsert(ctx, off); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetPeriodEmployee(ctx, "2026-09", "EMP-S02"); !got.SeniorityOff {
		t.Fatal("fiche off: the open month must set the bonus aside")
	}
}

// A new fiche saved while the company default is off follows it.
func TestSeniorityDefaultAppliesToNewFiche(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openStore(t)
	settings, _ := db.GetCompanySettings(ctx)
	settings.SeniorityBonusOff = true
	if _, err := db.SaveCompanySettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if err := db.Upsert(ctx, seniorStoreEmployee("EMP-S03", "168764720")); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetEmployee(ctx, "EMP-S03"); !got.SeniorityOff {
		t.Fatal("new fiche must follow the company default")
	}
}

// « Aucun » repos: kept as-is on the fiche (an older poste stores it
// unchanged), shown in the navette row, and « Remplir » writes no REPO.
func TestRestDayNoneRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openStore(t)
	employee := validEmployee("EMP-R01", "168764720")
	employee.RestDay = store.RestDayNone
	if err := db.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetEmployee(ctx, "EMP-R01"); got.RestDay != store.RestDayNone {
		t.Fatalf("restDay = %q", got.RestDay)
	}
	// The JSON an older poste receives and sends back holds the same value.
	got, _ := db.GetEmployee(ctx, "EMP-R01")
	raw, _ := json.Marshal(got)
	var echoed payroll.Employee
	_ = json.Unmarshal(raw, &echoed)
	echoed.FirstName = "Autre"
	if err := db.Upsert(ctx, echoed); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetEmployee(ctx, "EMP-R01"); got.RestDay != store.RestDayNone {
		t.Fatalf("after echo: restDay = %q", got.RestDay)
	}
	if _, err := db.FillNavetteDefaults(ctx, "", "2026-09", "EMP-R01"); err != nil {
		t.Fatal(err)
	}
	nav, err := db.GetEmployeeNavette(ctx, "EMP-R01", "2026-09", false)
	if err != nil {
		t.Fatal(err)
	}
	if nav.Row.RestDay != store.RestDayNone {
		t.Fatalf("navette restDay = %q", nav.Row.RestDay)
	}
	for day, code := range nav.Row.Days {
		if code != "P" {
			t.Fatalf("day %d = %q, want P (no rest day pre-filled)", day, code)
		}
	}
	if len(nav.Row.Days) != 30 {
		t.Fatalf("filled %d days, want 30", len(nav.Row.Days))
	}
	// A rest day set by hand counts as REPO.
	if err := db.SaveNavetteEntry(ctx, store.NavetteEntry{EmployeeID: "EMP-R01", Month: "2026-09", Day: 6, Code: "REPO"}); err != nil {
		t.Fatal(err)
	}
	nav, _ = db.GetEmployeeNavette(ctx, "EMP-R01", "2026-09", false)
	if nav.Row.Repos != 1 || nav.Row.Present != 29 {
		t.Fatalf("counts: repos %v present %v", nav.Row.Repos, nav.Row.Present)
	}
}

// A month closed by a version-3 poste reproduces what that poste issued: its
// snapshot (typed gross, no daily pay) is kept as is, never patched from the
// line or the fiche held here, so every closed amount stays the closer's.
func TestOlderPosteCloseKeepsIssuedPay(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openStore(t)
	const period = "2026-11"
	base := payroll.Employee{ID: "EMP-0043", FirstName: "Nadia", LastName: "Berrada", CIN: "BK123456",
		DaysWorked: 20, DailyPaid: true, DailyRateCentimes: 15_000}
	if err := db.Upsert(ctx, base); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreatePeriod(ctx, store.CreatePeriodInput{Period: period}); err != nil {
		t.Fatal(err)
	}
	frozen := base
	frozen.DailyPaid, frozen.DailyRateCentimes, frozen.GrossCentimes = false, 0, 300_000
	raw, _ := json.Marshal(frozen)
	snapshots := map[string]string{base.ID: string(raw)}
	if err := db.StagePeriodSnapshots(ctx, "close-v3", period, snapshots); err != nil {
		t.Fatal(err)
	}
	if err := db.ApplyPeriodClose(ctx, "close-v3", period, "", 1, store.SnapshotDigest(snapshots)); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetPeriodEmployee(ctx, period, base.ID)
	if err != nil || got.DailyPaid || got.DailyRateCentimes != 0 {
		t.Fatalf("closed by v3: daily fields patched in: %+v, %v", got, err)
	}
	issued, _ := payroll.Calculate(frozen)
	if result, err := payroll.Calculate(got); err != nil || result.Employee.GrossCentimes != issued.Employee.GrossCentimes ||
		result.NetPay != issued.NetPay || result.IncomeTax != issued.IncomeTax {
		t.Fatalf("closed amounts changed: gross %d net %d, issued %d / %d (%v)", result.Employee.GrossCentimes, result.NetPay,
			issued.Employee.GrossCentimes, issued.NetPay, err)
	}
	// The month's lines read back (payslips, Livre) carry the issued pay.
	page, err := db.ListPeriodEmployees(ctx, period, "", "", 10)
	if err != nil || len(page.Items) != 1 || page.Items[0].DailyPaid || page.Items[0].GrossCentimes != 300_000 {
		t.Fatalf("period list of a month closed by v3: %+v, %v", page.Items, err)
	}
}

// « Aucun » in a 31-day month: Remplir writes 31 P, the navette pays 26 days
// at most (MaxNavettePaidDays), so the month stays computable.
func TestRestDayNoneLongMonth(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openStore(t)
	employee := validEmployee("EMP-R02", "168764720")
	employee.RestDay, employee.GrossCentimes, employee.BaseSalaryCentimes = store.RestDayNone, 0, 520_000
	if err := db.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	if n, err := db.FillNavetteDefaults(ctx, "", "2026-10", "EMP-R02"); err != nil || n != 31 {
		t.Fatalf("filled %d, %v; want 31", n, err)
	}
	if _, err := db.ApplyNavetteToPeriod(ctx, "SITE-01", "2026-10"); err != nil {
		t.Fatal(err)
	}
	row, _ := db.GetPeriodEmployee(ctx, "2026-10", "EMP-R02")
	if row.DaysWorked != 26 || len(payroll.Validate(row)) > 0 {
		t.Fatalf("days %d, issues %+v", row.DaysWorked, payroll.Validate(row))
	}
}
