package store_test

import (
	"context"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestPeriodVariablesSnapshotAndCopy(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	employee := validEmployee("EMP-001", "168764721")
	employee.BaseSalaryCentimes = 600_000
	employee.MutuelleEmployeeCentimes = 10_000
	if err := database.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-09"}); err != nil {
		t.Fatal(err)
	}
	employee.OvertimeHours25 = 8
	employee.Items = []payroll.PayItem{{Code: "PR01", Label: "Prime", Kind: payroll.ItemGain, AmountCentimes: 40_000, Taxable: true}}
	if err := database.SavePeriodEmployee(ctx, "2026-09", employee); err != nil {
		t.Fatalf("SavePeriodEmployee: %v", err)
	}
	if err := database.ClosePeriod(ctx, "2026-09"); err != nil {
		t.Fatalf("ClosePeriod: %v", err)
	}

	// Editing the master record after closing must not change the closed month.
	changed := employee
	changed.BaseSalaryCentimes = 900_000
	changed.Items = nil
	changed.OvertimeHours25 = 0
	if err := database.Upsert(ctx, changed); err != nil {
		t.Fatal(err)
	}
	page, err := database.ListPeriodEmployees(ctx, "2026-09", "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	got := page.Items[0]
	if got.BaseSalaryCentimes != 600_000 || got.OvertimeHours25 != 8 || len(got.Items) != 1 || got.Period != "2026-09" {
		t.Fatalf("closed period lost its snapshot: %+v", got)
	}

	// Copying carries recurring pay items but resets overtime and advances.
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-10", CopyFrom: "2026-09"}); err != nil {
		t.Fatal(err)
	}
	page, err = database.ListPeriodEmployees(ctx, "2026-10", "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	got = page.Items[0]
	if len(got.Items) != 1 || got.OvertimeHours25 != 0 || got.BaseSalaryCentimes != 900_000 {
		t.Fatalf("copied period = %+v", got)
	}

	// Reopening drops the snapshot so the current master data applies again.
	if err := database.ReopenPeriod(ctx, "2026-09"); err != nil {
		t.Fatal(err)
	}
	page, err = database.ListPeriodEmployees(ctx, "2026-09", "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if page.Items[0].BaseSalaryCentimes != 900_000 {
		t.Fatalf("reopened period still frozen: %+v", page.Items[0])
	}
}

func TestTargetNetPersistsAndPayModeCanBeCleared(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	employee := validEmployee("EMP-002", "168764721")
	employee.TargetNetCentimes = 350_000
	if err := database.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	page, err := database.ListPeriodEmployees(ctx, "2026-10", "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if page.Items[0].TargetNetCentimes != 350_000 {
		t.Fatalf("target net not persisted: %+v", page.Items[0])
	}
	if err := database.ClosePeriod(ctx, "2026-10"); err != nil {
		t.Fatal(err)
	}
	if err := database.ReopenPeriod(ctx, "2026-10"); err != nil {
		t.Fatal(err)
	}
	// Back to "brut saisi": the profile becomes empty and must still be saved.
	cleared := page.Items[0]
	cleared.TargetNetCentimes = 0
	if err := database.SavePeriodEmployee(ctx, "2026-10", cleared); err != nil {
		t.Fatal(err)
	}
	page, err = database.ListPeriodEmployees(ctx, "2026-10", "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if page.Items[0].TargetNetCentimes != 0 {
		t.Fatalf("pay mode could not be cleared: %+v", page.Items[0])
	}
}

func TestItemizedSaveUpdatesPeriodGross(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	employee := validEmployee("EMP-003", "168764721")
	if err := database.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	employee.BaseSalaryCentimes = 700_000
	employee.HireDate = ""
	employee.DaysWorked = 26
	if err := database.SavePeriodEmployee(ctx, "2026-10", employee); err != nil {
		t.Fatal(err)
	}
	period, err := database.GetPeriod(ctx, "2026-10")
	if err != nil {
		t.Fatal(err)
	}
	if period.GrossCentimes != 700_000 {
		t.Fatalf("masse brute = %d, want 700000", period.GrossCentimes)
	}
}
