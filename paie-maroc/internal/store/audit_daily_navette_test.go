package store_test

import (
	"context"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// A daily-paid employee is paid every paid day of the navette (27 P days in
// December 2026 at 150 MAD = 4 050 MAD); the CNSS still declares 26 days, and
// a monthly employee with the same navette keeps the 26-day basis.
func TestNavetteDailyPaidNotCappedAt26(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openStore(t)
	daily := validEmployee("EMP-N01", "168764720")
	daily.GrossCentimes, daily.DailyPaid, daily.DailyRateCentimes = 0, true, 15_000
	monthly := validEmployee("EMP-N02", "123456789")
	monthly.GrossCentimes, monthly.BaseSalaryCentimes = 0, 520_000
	for _, e := range []payroll.Employee{daily, monthly} {
		if err := db.Upsert(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-12"}); err != nil {
		t.Fatal(err)
	}
	entries := []store.NavetteEntry{}
	for _, id := range []string{"EMP-N01", "EMP-N02"} {
		for day := 1; day <= 27; day++ {
			entries = append(entries, store.NavetteEntry{EmployeeID: id, Month: "2026-12", Day: day, Code: "P"})
		}
	}
	if _, err := db.SaveNavetteBulk(ctx, "SITE-01", "2026-12", entries); err != nil {
		t.Fatal(err)
	}
	rows, err := db.ListNavette(ctx, "SITE-01", "2026-12")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		want := 26.0
		if row.EmployeeID == "EMP-N01" {
			want = 27
		}
		if row.PaidDays != want {
			t.Fatalf("%s navette paid days %v, want %v", row.EmployeeID, row.PaidDays, want)
		}
	}
	if _, err := db.ApplyNavetteToPeriod(ctx, "SITE-01", "2026-12"); err != nil {
		t.Fatal(err)
	}
	row, _ := db.GetPeriodEmployee(ctx, "2026-12", "EMP-N01")
	result, err := payroll.Calculate(row)
	if err != nil || row.DaysWorked != 27 || result.BaseProrated != 405_000 || result.Employee.GrossCentimes != 405_000 {
		t.Fatalf("daily: days %d base %d gross %d, %v; want 27 / 405000", row.DaysWorked, result.BaseProrated, result.Employee.GrossCentimes, err)
	}
	if got := payroll.CNSSDeclaredDays(row, 405_000); got != 26 {
		t.Fatalf("CNSS days %d, want 26", got)
	}
	if one, _ := db.GetEmployeeNavette(ctx, "EMP-N01", "2026-12", false); one.Row.PaidDays != 27 {
		t.Fatalf("employee journal paid days %v, want 27", one.Row.PaidDays)
	}
	if row, _ := db.GetPeriodEmployee(ctx, "2026-12", "EMP-N02"); row.DaysWorked != 26 {
		t.Fatalf("monthly: days %d, want 26", row.DaysWorked)
	}
}

// « Aucun » + Remplir in a 31-day month: a daily-paid employee is paid all
// 31 days (465 000 at 150 MAD); the CNSS declares 26.
func TestNavetteDailyPaidWholeMonth(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openStore(t)
	e := validEmployee("EMP-N03", "168764720")
	e.GrossCentimes, e.DailyPaid, e.DailyRateCentimes, e.RestDay = 0, true, 15_000, store.RestDayNone
	if err := db.Upsert(ctx, e); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-12"}); err != nil {
		t.Fatal(err)
	}
	if n, err := db.FillNavetteDefaults(ctx, "", "2026-12", "EMP-N03"); err != nil || n != 31 {
		t.Fatalf("filled %d, %v; want 31", n, err)
	}
	if _, err := db.ApplyNavetteToPeriod(ctx, "SITE-01", "2026-12"); err != nil {
		t.Fatal(err)
	}
	row, _ := db.GetPeriodEmployee(ctx, "2026-12", "EMP-N03")
	result, err := payroll.Calculate(row)
	if err != nil || row.DaysWorked != 31 || result.BaseProrated != 465_000 || payroll.CNSSDeclaredDays(row, result.TaxableGross) != 26 {
		t.Fatalf("days %d base %d cnss %d, %v", row.DaysWorked, result.BaseProrated, payroll.CNSSDeclaredDays(row, result.TaxableGross), err)
	}
}
