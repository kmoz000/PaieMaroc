package store_test

import (
	"context"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestDashboardAndCumuls(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	employee := validEmployee("EMP-001", "168764720")
	employee.Gender = "F"
	employee.BirthDate = "1990-05-01"
	if err := database.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	for _, period := range []string{"2026-01", "2026-02"} {
		input := store.CreatePeriodInput{Period: period}
		if period == "2026-02" {
			input.CopyFrom = "2026-01"
		}
		if _, err := database.CreatePeriod(ctx, input); err != nil {
			t.Fatal(err)
		}
	}
	dashboard, err := database.Dashboard(ctx, 12)
	if err != nil {
		t.Fatalf("Dashboard: %v", err)
	}
	if dashboard.Headcount != 1 || len(dashboard.Trend) != 2 || dashboard.Trend[1].Headcount != 1 {
		t.Fatalf("dashboard = %+v", dashboard)
	}
	if dashboard.ByGender[0].Label != "Femmes" || dashboard.Trend[0].Net <= 0 {
		t.Fatalf("gender/trend = %+v / %+v", dashboard.ByGender, dashboard.Trend)
	}
	cumuls, err := database.EmployeeCumuls(ctx, "2026-02", "EMP-001")
	if err != nil {
		t.Fatal(err)
	}
	if cumuls.Months != 2 || cumuls.Gross != 2*employee.GrossCentimes {
		t.Fatalf("cumuls = %+v", cumuls)
	}
}

func TestAnnualSummary(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	employee := validEmployee("EMP-009", "168764720")
	if err := database.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"2026-03", "2026-04"} {
		if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: p}); err != nil {
			t.Fatal(err)
		}
		if err := database.ClosePeriod(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := database.AnnualSummary(ctx, "2026")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Months != 2 || rows[0].Gross != 2*employee.GrossCentimes || rows[0].ProfessionalExpense <= 0 {
		t.Fatalf("annual = %+v", rows)
	}
}

func TestLoadDemoData(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	result, err := database.LoadDemoData(ctx, 30, nil)
	if err != nil {
		t.Fatalf("LoadDemoData: %v", err)
	}
	if result.Employees != 30 || len(result.Periods) != 3 || result.Sites != 3 || result.Leaves == 0 {
		t.Fatalf("result = %+v", result)
	}
	periods, err := database.ListPeriods(ctx)
	if err != nil {
		t.Fatal(err)
	}
	closed := 0
	for _, p := range periods {
		if p.Status == "closed" {
			closed++
		}
	}
	if closed != 2 {
		t.Fatalf("closed periods = %d", closed)
	}
	if _, err := database.LoadDemoData(ctx, 30, nil); err == nil {
		t.Fatal("seeding a non-empty base must fail")
	}
	dashboard, err := database.Dashboard(ctx, 12)
	if err != nil || dashboard.Headcount != 30 || len(dashboard.Trend) != 3 || dashboard.Trend[2].Errors != 0 {
		t.Fatalf("dashboard after seed = %+v / %v", dashboard.Trend, err)
	}
}

// Demo hire dates never follow the first seeded month, also for other months
// than the default ones (SavePeriodEmployee refused them).
func TestLoadDemoDataHireDatesPrecedeTheSeededMonths(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	result, err := database.LoadDemoData(context.Background(), 300, []string{"2025-02"})
	if err != nil || result.Employees != 300 {
		t.Fatalf("LoadDemoData = %+v, %v", result, err)
	}
}
