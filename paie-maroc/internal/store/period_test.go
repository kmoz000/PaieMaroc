package store_test

import (
	"context"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestStorePeriodLifecycleAndCopy(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	employee := validEmployee("EMP-001", "168764720")
	if err := database.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	period, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-09"})
	if err != nil {
		t.Fatalf("CreatePeriod() error = %v", err)
	}
	if period.EmployeeCount != 1 {
		t.Fatalf("EmployeeCount = %d", period.EmployeeCount)
	}
	employee.GrossCentimes = 925_000
	employee.AdvanceCentimes = 50_000
	if err := database.SavePeriodEmployee(ctx, period.Period, employee); err != nil {
		t.Fatalf("SavePeriodEmployee() error = %v", err)
	}
	if err := database.ClosePeriod(ctx, period.Period); err != nil {
		t.Fatalf("ClosePeriod() error = %v", err)
	}
	if err := database.SavePeriodEmployee(ctx, period.Period, employee); err == nil {
		t.Fatal("SavePeriodEmployee() modified a closed period")
	}
	if err := database.ReopenPeriod(ctx, period.Period); err != nil {
		t.Fatalf("ReopenPeriod() error = %v", err)
	}
	copied, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-10", CopyFrom: "2026-09"})
	if err != nil {
		t.Fatalf("CreatePeriod(copy) error = %v", err)
	}
	page, err := database.ListPeriodEmployees(ctx, copied.Period, "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].GrossCentimes != 925_000 || page.Items[0].AdvanceCentimes != 0 {
		t.Fatalf("copied payroll = %+v", page.Items)
	}
	if err := database.DeletePeriod(ctx, "2026-09"); err != nil {
		t.Fatalf("DeletePeriod() error = %v", err)
	}
	remaining, err := database.GetPeriod(ctx, "2026-10")
	if err != nil || remaining.CopiedFrom != "" {
		t.Fatalf("remaining period = %+v, %v", remaining, err)
	}
}

func TestWalkPeriodEmployeesUsesSelectedMonthValues(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	employee := validEmployee("EMP-001", "168764720")
	if err := database.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-09"}); err != nil {
		t.Fatal(err)
	}
	employee.GrossCentimes = 900_000
	if err := database.SavePeriodEmployee(ctx, "2026-09", employee); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-10", CopyFrom: "2026-09"}); err != nil {
		t.Fatal(err)
	}
	employee.GrossCentimes = 1_000_000
	if err := database.SavePeriodEmployee(ctx, "2026-10", employee); err != nil {
		t.Fatal(err)
	}
	var september []payroll.Employee
	if err := database.WalkPeriodEmployees(ctx, "2026-09", func(item payroll.Employee) error {
		september = append(september, item)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(september) != 1 || september[0].GrossCentimes != 900_000 {
		t.Fatalf("September payroll = %+v", september)
	}
}

// The masse brute listed in « Mois & clôtures » must equal the payroll engine's
// gross in every pay mode, including gross-entered employees with pay items
// (whose stored gross_centimes is the typed amount, items excluded).
func TestPeriodGrossMatchesEngineForEveryPayMode(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	prime := []payroll.PayItem{{Code: "PR01", Label: "Prime", Kind: payroll.ItemGain, AmountCentimes: 75_000, Taxable: true}}
	transport := payroll.PayItem{Code: "IT01", Label: "Transport", Kind: payroll.ItemGain, AmountCentimes: 30_000}

	typed := validEmployee("EMP-001", "168764720")
	salaried := validEmployee("EMP-002", "")
	salaried.BaseSalaryCentimes, salaried.OvertimeHours25, salaried.HireDate = 700_000, 4, "2015-03-01"
	netToGross := validEmployee("EMP-003", "")
	netToGross.TargetNetCentimes = 600_000
	for _, e := range []payroll.Employee{typed, salaried, netToGross} {
		if err := database.Upsert(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	typed.Items = append(prime, transport)
	salaried.Items = prime
	netToGross.Items = prime
	// Saving twice must not compound the items into the stored gross.
	for range 2 {
		for _, e := range []payroll.Employee{typed, salaried, netToGross} {
			if err := database.SavePeriodEmployee(ctx, "2026-10", e); err != nil {
				t.Fatalf("SavePeriodEmployee(%s): %v", e.ID, err)
			}
		}
	}
	check := func(label string) {
		t.Helper()
		page, err := database.ListPeriodEmployees(ctx, "2026-10", "", "", 50)
		if err != nil {
			t.Fatal(err)
		}
		batch, issues := payroll.CalculateBatch(page.Items)
		if len(issues) != 0 {
			t.Fatalf("%s: %+v", label, issues)
		}
		periods, err := database.ListPeriods(ctx)
		if err != nil {
			t.Fatal(err)
		}
		one, err := database.GetPeriod(ctx, "2026-10")
		if err != nil {
			t.Fatal(err)
		}
		if periods[0].GrossCentimes != batch.GrossTotalCentimes || one.GrossCentimes != batch.GrossTotalCentimes {
			t.Fatalf("%s: listed gross %d / %d, engine gross %d", label, periods[0].GrossCentimes, one.GrossCentimes, batch.GrossTotalCentimes)
		}
		for _, e := range page.Items {
			if e.ID == "EMP-001" && e.GrossCentimes != 800_000 {
				t.Fatalf("%s: typed gross input changed to %d", label, e.GrossCentimes)
			}
		}
	}
	check("draft")
	if err := database.ClosePeriod(ctx, "2026-10"); err != nil {
		t.Fatal(err)
	}
	check("closed")
}
