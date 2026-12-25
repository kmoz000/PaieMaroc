package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestGetEmployeeNavette(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	seedNavetteEmployee(t, database, "EMP-001", "168764720", "SAM")
	seedNavetteEmployee(t, database, "EMP-002", "168764722", "DIM")

	if _, err := database.GetEmployeeNavette(ctx, "EMP-404", "2026-09", true); !errors.Is(err, store.ErrNavetteEmployeeNotFound) {
		t.Fatalf("unknown employee: %v", err)
	}
	if _, err := database.GetEmployeeNavette(ctx, "EMP-001", "2026-9", true); err == nil {
		t.Fatal("accepted an invalid month")
	}
	entries := []store.NavetteEntry{
		{EmployeeID: "EMP-001", Day: 1, Code: "P"},
		{EmployeeID: "EMP-001", Day: 2, Code: "P/ABS"},
		{EmployeeID: "EMP-001", Day: 3, Code: "CGE"},
		{EmployeeID: "EMP-002", Day: 1, Code: "ABS"},
	}
	if _, err := database.SaveNavetteBulk(ctx, "", "2026-09", entries); err != nil {
		t.Fatal(err)
	}

	// No pay month yet: the row only, his cells alone.
	got, err := database.GetEmployeeNavette(ctx, "EMP-001", "2026-09", true)
	if err != nil {
		t.Fatal(err)
	}
	if got.PeriodStatus != "" || got.InPeriod {
		t.Fatalf("no pay month: %+v", got)
	}
	if got.Row.RestDay != "SAM" || len(got.Row.Days) != 3 || got.Row.Days[2] != "P/ABS" || got.Row.PaidHalves != 5 {
		t.Fatalf("row = %+v", got.Row)
	}

	// Same row as the site's navette.
	list, err := database.ListNavette(ctx, got.Row.SiteID, "2026-09")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range list {
		if row.EmployeeID == "EMP-001" && (row.PaidHalves != got.Row.PaidHalves || row.Total != got.Row.Total) {
			t.Fatalf("site row %+v, employee row %+v", row, got.Row)
		}
	}

	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-09"}); err != nil {
		t.Fatal(err)
	}
	got, err = database.GetEmployeeNavette(ctx, "EMP-001", "2026-09", true)
	if err != nil {
		t.Fatal(err)
	}
	if got.PeriodStatus != store.PeriodDraft || !got.InPeriod || got.PayrollHalves == got.Row.PaidHalves {
		t.Fatalf("before apply: %+v", got)
	}
	if _, err := database.ApplyNavetteToPeriod(ctx, "", "2026-09"); err != nil {
		t.Fatal(err)
	}
	got, err = database.GetEmployeeNavette(ctx, "EMP-001", "2026-09", true)
	if err != nil {
		t.Fatal(err)
	}
	if got.PayrollHalves != got.Row.PaidHalves {
		t.Fatalf("after apply: payroll %d halves, navette %d", got.PayrollHalves, got.Row.PaidHalves)
	}
	// Without the payroll module: the month's status only.
	got, err = database.GetEmployeeNavette(ctx, "EMP-001", "2026-09", false)
	if err != nil || got.InPeriod || got.PayrollHalves != 0 || got.PeriodStatus != store.PeriodDraft {
		t.Fatalf("without payroll: %+v, %v", got, err)
	}

	if err := database.ClosePeriod(ctx, "2026-09"); err != nil {
		t.Fatal(err)
	}
	got, err = database.GetEmployeeNavette(ctx, "EMP-001", "2026-09", true)
	if err != nil || got.PeriodStatus != store.PeriodClosed {
		t.Fatalf("closed: %+v, %v", got, err)
	}
}
