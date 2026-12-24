package store_test

import (
	"context"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// A half-day code counts half a day in each of its two codes.
func TestSummarizeNavetteHalfDays(t *testing.T) {
	t.Parallel()
	days := map[int]string{1: "P", 2: "P/ABS", 3: "P/CGE", 4: "P/CGS", 5: "P/MAL", 6: "REPO"}
	counts := store.SummarizeNavetteDays(days)
	if counts.Present != 3 || counts.ABS != 0.5 || counts.CGE != 0.5 || counts.CGS != 0.5 || counts.MAL != 0.5 || counts.Total != 6 {
		t.Fatalf("counts = %+v", counts)
	}
	// Paid: P 1 + 4 × ½ P + ½ CGE = 3,5 days.
	if counts.PaidDays != 3.5 || counts.PaidHalves != 7 {
		t.Fatalf("paid = %v (%d halves), want 3,5", counts.PaidDays, counts.PaidHalves)
	}
	for _, spelling := range []string{"p/abs", "P/A", "1/2 ABS", "½ABS"} {
		if code, ok := store.NormalizeNavetteCode(spelling); !ok || code != "P/ABS" {
			t.Errorf("NormalizeNavetteCode(%q) = %q, %v", spelling, code, ok)
		}
	}
	if err := store.ValidateNavetteEntries("2026-09", []store.NavetteEntry{{EmployeeID: "E", Day: 1, Code: "P/MAL"}}); err != nil {
		t.Fatal(err)
	}
}

// Applying a navette with a half day writes the exact days: whole days in
// days_worked, the half in the month's variables; the prorated base follows.
func TestApplyNavetteHalfDay(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	employee := validEmployee("EMP-001", "168764720")
	employee.BaseSalaryCentimes = 520_000
	if err := database.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-09"}); err != nil {
		t.Fatal(err)
	}
	entries := []store.NavetteEntry{}
	for day := 1; day <= 25; day++ {
		entries = append(entries, store.NavetteEntry{EmployeeID: "EMP-001", Day: day, Code: "P"})
	}
	entries = append(entries, store.NavetteEntry{EmployeeID: "EMP-001", Day: 26, Code: "P/ABS"})
	if _, err := database.SaveNavetteBulk(ctx, "", "2026-09", entries); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ApplyNavetteToPeriod(ctx, "SITE-01", "2026-09"); err != nil {
		t.Fatal(err)
	}
	got, err := database.GetPeriodEmployee(ctx, "2026-09", "EMP-001")
	if err != nil {
		t.Fatal(err)
	}
	if got.DaysWorked != 25 || !got.HalfDay {
		t.Fatalf("days = %d, half %v; want 25,5", got.DaysWorked, got.HalfDay)
	}
	result, err := payroll.Calculate(got)
	if err != nil || result.BaseProrated != 510_000 {
		t.Fatalf("base = %d, %v; want 510000", result.BaseProrated, err)
	}
	// Back to whole days: the half is dropped.
	if _, err := database.SaveNavetteBulk(ctx, "", "2026-09", []store.NavetteEntry{{EmployeeID: "EMP-001", Day: 26, Code: "P"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ApplyNavetteToPeriod(ctx, "SITE-01", "2026-09"); err != nil {
		t.Fatal(err)
	}
	if got, _ := database.GetPeriodEmployee(ctx, "2026-09", "EMP-001"); got.DaysWorked != 26 || got.HalfDay {
		t.Fatalf("days = %d, half %v; want 26", got.DaysWorked, got.HalfDay)
	}
}

// The hourly flag and rate live on the fiche, are frozen in the month and in
// the closing snapshot; the month's hours stay in the month.
func TestHourlyPayPersists(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	employee := validEmployee("EMP-002", "168764722")
	employee.HourlyPaid, employee.HourlyRateCentimes = true, 2_000
	if err := database.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	master, err := database.GetEmployee(ctx, "EMP-002")
	if err != nil || !master.HourlyPaid || master.HourlyRateCentimes != 2_000 {
		t.Fatalf("fiche = %+v, %v", master, err)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-09"}); err != nil {
		t.Fatal(err)
	}
	month, err := database.GetPeriodEmployee(ctx, "2026-09", "EMP-002")
	if err != nil || !month.HourlyPaid {
		t.Fatalf("month = %+v, %v", month, err)
	}
	month.HoursWorked = 150
	if err := database.SavePeriodEmployee(ctx, "2026-09", month); err != nil {
		t.Fatal(err)
	}
	month, _ = database.GetPeriodEmployee(ctx, "2026-09", "EMP-002")
	if month.HoursWorked != 150 || month.GrossCentimes != 300_000 {
		t.Fatalf("hours %v, gross %d; want 150 h, 300000", month.HoursWorked, month.GrossCentimes)
	}
	if master, _ := database.GetEmployee(ctx, "EMP-002"); master.HoursWorked != 0 {
		t.Fatalf("the month's hours reached the fiche: %v", master.HoursWorked)
	}
	if err := database.ClosePeriod(ctx, "2026-09"); err != nil {
		t.Fatal(err)
	}
	// Changing the fiche never changes the closed month.
	master, _ = database.GetEmployee(ctx, "EMP-002")
	master.HourlyRateCentimes = 3_000
	if err := database.Upsert(ctx, master); err != nil {
		t.Fatal(err)
	}
	closed, _ := database.GetPeriodEmployee(ctx, "2026-09", "EMP-002")
	if !closed.HourlyPaid || closed.HourlyRateCentimes != 2_000 || closed.HoursWorked != 150 {
		t.Fatalf("closed month = rate %d, hours %v", closed.HourlyRateCentimes, closed.HoursWorked)
	}
}

// The hours entered on a new hourly fiche reach the month it is added to
// (« Ajouter au mois »); a month's own hours (and half day) never reach the
// fiche nor the next month, which restarts from the fiche's hours.
func TestHourlyHoursReachAddedMonth(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-09"}); err != nil {
		t.Fatal(err)
	}
	employee := validEmployee("EMP-003", "168764723")
	employee.HourlyPaid, employee.HourlyRateCentimes, employee.HoursWorked = true, 2_000, 120
	if err := database.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	if added, err := database.AddEmployeesToPeriod(ctx, "2026-09", []string{"EMP-003"}); err != nil || len(added) != 1 {
		t.Fatalf("added %v, %v", added, err)
	}
	month, err := database.GetPeriodEmployee(ctx, "2026-09", "EMP-003")
	if err != nil || month.HoursWorked != 120 || month.GrossCentimes != 240_000 {
		t.Fatalf("added month: hours %v, gross %d, %v; want 120 h, 240000", month.HoursWorked, month.GrossCentimes, err)
	}
	month.HoursWorked, month.DaysWorked, month.HalfDay = 100, 20, true
	if err := database.SavePeriodEmployee(ctx, "2026-09", month); err != nil {
		t.Fatal(err)
	}
	if master, _ := database.GetEmployee(ctx, "EMP-003"); master.HoursWorked != 120 {
		t.Fatalf("fiche hours %v after a month edit, want 120", master.HoursWorked)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-10", CopyFrom: "2026-09"}); err != nil {
		t.Fatal(err)
	}
	next, _ := database.GetPeriodEmployee(ctx, "2026-10", "EMP-003")
	if next.HoursWorked != 120 || next.HalfDay {
		t.Fatalf("copied month: hours %v, half day %v; want the fiche's 120 h, no half day", next.HoursWorked, next.HalfDay)
	}
	// A monthly-paid fiche keeps no hours.
	employee.HourlyPaid, employee.HourlyRateCentimes = false, 0
	if err := database.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	if master, _ := database.GetEmployee(ctx, "EMP-003"); master.HoursWorked != 0 {
		t.Fatalf("monthly fiche kept hours %v", master.HoursWorked)
	}
}

// The employee CSV carries the hourly rate both ways.
func TestEmployeeCSVHourlyRate(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	csv := "matricule;prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad;taux_horaire_mad\n" +
		"EMP-010;Sara;Amrani;AB123456;;;26;0;0;20,50\n"
	if _, err := database.ImportCSV(ctx, strings.NewReader(csv)); err != nil {
		t.Fatal(err)
	}
	got, err := database.GetEmployee(ctx, "EMP-010")
	if err != nil || !got.HourlyPaid || got.HourlyRateCentimes != 2_050 {
		t.Fatalf("imported = %+v, %v", got, err)
	}
	var out strings.Builder
	if _, err := database.WriteEmployeesCSV(ctx, &out, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Taux horaire MAD") || !strings.Contains(out.String(), ";20,50") {
		t.Fatalf("export lacks the rate:\n%s", out.String())
	}
}

// Year cumuls and the annual summary count half days exactly.
func TestCumulsCountHalfDays(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	employee := validEmployee("EMP-003", "168764724")
	employee.BaseSalaryCentimes = 520_000
	if err := database.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	for _, period := range []string{"2026-01", "2026-02"} {
		if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: period}); err != nil {
			t.Fatal(err)
		}
		month, err := database.GetPeriodEmployee(ctx, period, "EMP-003")
		if err != nil {
			t.Fatal(err)
		}
		month = month.WithDaysHalves(51) // 25,5 days
		if err := database.SavePeriodEmployee(ctx, period, month); err != nil {
			t.Fatal(err)
		}
		if err := database.ClosePeriod(ctx, period); err != nil {
			t.Fatal(err)
		}
	}
	cumuls, err := database.EmployeeCumuls(ctx, "2026-02", "EMP-003")
	if err != nil || cumuls.Months != 2 || cumuls.DaysWorked != 51 {
		t.Fatalf("cumuls = %d months, %v days, %v; want 2, 51", cumuls.Months, cumuls.DaysWorked, err)
	}
	if first, _ := database.EmployeeCumuls(ctx, "2026-01", "EMP-003"); first.DaysWorked != 25.5 {
		t.Fatalf("January cumul = %v days, want 25,5", first.DaysWorked)
	}
	rows, err := database.AnnualSummary(ctx, "2026")
	if err != nil || len(rows) != 1 || rows[0].DaysWorked != 51 {
		t.Fatalf("annual = %+v, %v; want 51 days", rows, err)
	}
}

// While an older poste of the sync group blocks half days, a navette save
// (grid, CSV import) refuses a new half-day cell with the message; a cell
// already holding the same code is kept, other codes save as usual.
func TestNavetteHalfDayRefused(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	if err := database.Upsert(ctx, validEmployee("EMP-004", "168764724")); err != nil {
		t.Fatal(err)
	}
	if _, err := database.SaveNavetteBulk(ctx, "", "2026-09", []store.NavetteEntry{{EmployeeID: "EMP-004", Day: 2, Code: "P/CGE"}}); err != nil {
		t.Fatal(err)
	}
	const message = "demi-journées indisponibles : Fès"
	blocked := store.WithHalfDayRefusal(ctx, message)
	_, err := database.SaveNavetteBulk(blocked, "", "2026-09", []store.NavetteEntry{{EmployeeID: "EMP-004", Day: 3, Code: "P/ABS"}})
	if err == nil || !strings.Contains(err.Error(), message) || !strings.Contains(err.Error(), "EMP-004 jour 3") {
		t.Fatalf("new half day saved while blocked: %v", err)
	}
	if _, err := database.SaveNavetteBulk(blocked, "", "2026-09", []store.NavetteEntry{{EmployeeID: "EMP-004", Day: 2, Code: "P/CGE"}, {EmployeeID: "EMP-004", Day: 4, Code: "P"}}); err != nil {
		t.Fatalf("kept half day or whole day refused: %v", err)
	}
	if _, err := database.SaveNavetteBulk(blocked, "", "2026-09", []store.NavetteEntry{{EmployeeID: "EMP-004", Day: 2, Code: "P/MAL"}}); err == nil {
		t.Fatal("half day changed to another half day while blocked")
	}
	csv, err := database.ExportNavetteCSV(ctx, "", "2026-09")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.ImportNavetteCSV(blocked, "", "2026-09", csv); err != nil {
		t.Fatalf("re-import of the kept cells refused: %v", err)
	}
	if _, err := database.ImportNavetteCSV(blocked, "", "2026-09", strings.Replace(csv, "P/CGE", "P/ABS", 1)); err == nil || !strings.Contains(err.Error(), message) {
		t.Fatalf("CSV import of a new half day while blocked: %v", err)
	}
	if ids, err := database.HalfDayEmployees(ctx, nil); err != nil || len(ids) != 1 || ids[0] != "EMP-004" {
		t.Fatalf("half-day employees = %v, %v", ids, err)
	}
	if _, err := database.SaveNavetteBulk(ctx, "", "2026-09", []store.NavetteEntry{{EmployeeID: "EMP-004", Day: 3, Code: "P/ABS"}}); err != nil {
		t.Fatalf("no group: half day refused: %v", err)
	}
}
