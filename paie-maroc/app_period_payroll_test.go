package main

import (
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestCalculatePeriodSplitsTransferAndCash(t *testing.T) {
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.calc", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []payroll.Employee{
		{FirstName: "Amine", LastName: "Alaoui", CIN: "AB123456", RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000, HireDate: "2024-01-01"},
		{FirstName: "Sara", LastName: "Bennani", CIN: "BE654321", DaysWorked: 26, GrossCentimes: 400_000, HireDate: "2024-01-01", PaymentMethod: "Espèces"},
	} {
		if _, err := app.CreateEmployee(e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := app.CreatePeriod(store.CreatePeriodInput{Period: "2026-12"}); err != nil {
		t.Fatal(err)
	}
	result, err := app.CalculatePeriod("2026-12", "ALL")
	if err != nil {
		t.Fatal(err)
	}
	if result.EmployeeCount != 2 || len(result.Lines) != 2 || len(result.Issues) != 0 {
		t.Fatalf("result: %+v", result)
	}
	if result.TransferNetTotal+result.CashNetTotal != result.NetTotal || result.CashNetTotal <= 0 || result.TransferNetTotal <= result.CashNetTotal {
		t.Fatalf("split: transfer %d cash %d net %d", result.TransferNetTotal, result.CashNetTotal, result.NetTotal)
	}
	if _, err := app.CalculatePeriod("2030-01", ""); err == nil {
		t.Fatal("unknown period accepted")
	}
	if _, err := app.CalculatePeriod("2026-12", "SITE-99"); err == nil {
		t.Fatal("empty site accepted")
	}
}
