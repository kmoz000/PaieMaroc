package store_test

import (
	"context"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestLeaveLifecycleAndMoroccanBalance(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	defer database.Close()

	if err := database.Upsert(ctx, payroll.Employee{
		ID: "EMP-100", FirstName: "Salma", LastName: "Tazi", CIN: "AB123456",
		CNSS: "123456789", RIB: "011780000012345678901296", DaysWorked: 26,
		GrossCentimes: 800_000, HireDate: "2020-01-01", JobTitle: "Comptable",
	}); err != nil {
		t.Fatalf("Upsert() error = %v", err)
	}

	rec, err := database.SaveLeave(ctx, store.LeaveInput{
		EmployeeID: "EMP-100", LeaveType: "conge_paye",
		StartDate: "2026-07-01", EndDate: "2026-07-05", Days: 5,
		Status: "approved", Note: "Congé d'été",
	})
	if err != nil {
		t.Fatalf("SaveLeave() error = %v", err)
	}
	if rec.ID <= 0 || rec.EmployeeName != "Salma Tazi" {
		t.Fatalf("unexpected LeaveRecord: %+v", rec)
	}

	bal, err := database.GetLeaveBalance(ctx, "EMP-100", "2026-12-01")
	if err != nil {
		t.Fatalf("GetLeaveBalance() error = %v", err)
	}
	// 6 years seniority => 18 + 1.5 = 19.5 annual entitlement.
	if bal.AnnualEntitlement != 19.5 || bal.TakenPaidDays != 5 || bal.RemainingDays != 14.5 {
		t.Fatalf("unexpected LeaveBalance: %+v", bal)
	}

	if err := database.DeleteLeave(ctx, rec.ID); err != nil {
		t.Fatalf("DeleteLeave() error = %v", err)
	}
	list, err := database.ListLeaves(ctx, "EMP-100")
	if err != nil || len(list) != 0 {
		t.Fatalf("ListLeaves() after delete = %+v, %v", list, err)
	}
}
