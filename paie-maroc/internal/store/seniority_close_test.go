package store_test

import (
	"context"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// A month whose items reached the database without « soumis ancienneté »
// (older client, CSV import, MCP): they stay out of the seniority base, and
// the open, closed, reopened and edited month all pay the same bonus.
func TestSeniorityUnchangedAcrossCloseAndReopen(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	e := validEmployee("EMP-001", "168764720")
	e.GrossCentimes, e.BaseSalaryCentimes, e.HireDate = 0, 500_000, "2018-02-01" // 8 years → 10 %
	if err := database.Upsert(ctx, e); err != nil {
		t.Fatal(err)
	}
	const period = "2027-01" // after the « soumis ancienneté » cut-over (first start of this version)
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: period}); err != nil {
		t.Fatal(err)
	}
	month := e
	month.Items = []payroll.PayItem{ // flags unset, as an older client or an import sends them
		{Code: "3010", Label: "Prime de rendement", Kind: payroll.ItemGain, AmountCentimes: 60_000, Taxable: true},
		{Code: "3040", Label: "Gratification", Kind: payroll.ItemGain, AmountCentimes: 40_000, Taxable: true},
		{Code: "5010", Label: "Transport", Kind: payroll.ItemGain, AmountCentimes: 20_000},
	}
	if err := database.SavePeriodEmployee(ctx, period, month); err != nil {
		t.Fatal(err)
	}
	bonus := func(stage string) payroll.Result {
		t.Helper()
		result, err := payroll.Calculate(qaPeriodEmployee(t, database, period, "EMP-001"))
		if err != nil {
			t.Fatalf("%s: %v", stage, err)
		}
		return result
	}
	open := bonus("open")
	if open.SeniorityBonus != 50_000 { // 10 % of 5 000: unset flags stay out of the base
		t.Fatalf("open month bonus %d, want 50 000", open.SeniorityBonus)
	}
	if err := database.ClosePeriod(ctx, period); err != nil {
		t.Fatal(err)
	}
	if closed := bonus("closed"); closed.SeniorityBonus != open.SeniorityBonus || closed.NetPay != open.NetPay {
		t.Fatalf("closing changed the payslip: %d/%d → %d/%d", open.SeniorityBonus, open.NetPay, closed.SeniorityBonus, closed.NetPay)
	}
	if err := database.ReopenPeriod(ctx, period); err != nil {
		t.Fatal(err)
	}
	reopened := qaPeriodEmployee(t, database, period, "EMP-001")
	if result, _ := payroll.Calculate(reopened); result.SeniorityBonus != open.SeniorityBonus || result.NetPay != open.NetPay {
		t.Fatalf("reopening changed the payslip: %d → %d", open.SeniorityBonus, result.SeniorityBonus)
	}
	// Edited after reopening: recomputed from the month's variables, flags kept.
	if err := database.SavePeriodEmployee(ctx, period, reopened); err != nil {
		t.Fatal(err)
	}
	if edited := bonus("edited"); edited.SeniorityBonus != open.SeniorityBonus || edited.NetPay != open.NetPay {
		t.Fatalf("edit after reopening changed the payslip: %d → %d", open.SeniorityBonus, edited.SeniorityBonus)
	}
}
