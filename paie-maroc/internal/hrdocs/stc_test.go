package hrdocs_test

import (
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
)

func TestComputeSTCDismissalAfterSevenYears(t *testing.T) {
	t.Parallel()
	result, err := hrdocs.ComputeSTC(hrdocs.STCInput{
		HireDate: "2019-01-01", ExitDate: "2026-01-01", Reason: hrdocs.ReasonDismissal,
		MonthlyGrossCentimes: 600_000, DaysWorkedLastMonth: 13, RemainingLeaveDays: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	// 5 years × 96 h + 2 years × 144 h = 768 h ; 6 000 / 191 × 768 = 24 125,65
	if result.SeveranceHours != 768 || result.SeveranceIndemnity != 2_412_565 {
		t.Fatalf("severance = %v h / %d", result.SeveranceHours, result.SeveranceIndemnity)
	}
	if result.LastSalary != 300_000 || result.LeaveIndemnity != 230_769 {
		t.Fatalf("salary/leave = %d / %d", result.LastSalary, result.LeaveIndemnity)
	}
	if result.Total != 300_000+230_769+2_412_565 {
		t.Fatalf("total = %d", result.Total)
	}
}

func TestComputeSTCResignationHasNoSeverance(t *testing.T) {
	t.Parallel()
	result, err := hrdocs.ComputeSTC(hrdocs.STCInput{
		HireDate: "2019-01-01", ExitDate: "2026-01-01", Reason: hrdocs.ReasonResignation,
		MonthlyGrossCentimes: 600_000, DaysWorkedLastMonth: 26,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.SeveranceIndemnity != 0 || result.Total != 600_000 {
		t.Fatalf("result = %+v", result)
	}
}

func TestComputeSTCRejectsBadDates(t *testing.T) {
	t.Parallel()
	if _, err := hrdocs.ComputeSTC(hrdocs.STCInput{HireDate: "2026-02-01", ExitDate: "2026-01-01", MonthlyGrossCentimes: 1}); err == nil {
		t.Fatal("expected error")
	}
}

// A fractional leave balance is rounded to the hundredth, not truncated:
// 0.29 × 100 is 28.999… in floating point. 6 000 / 26 × 0,29 = 66,92.
func TestComputeSTCLeaveFractionRounded(t *testing.T) {
	t.Parallel()
	result, err := hrdocs.ComputeSTC(hrdocs.STCInput{
		HireDate: "2025-01-01", ExitDate: "2026-01-01", Reason: hrdocs.ReasonResignation,
		MonthlyGrossCentimes: 600_000, RemainingLeaveDays: 0.29,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.LeaveIndemnity != 6_692 {
		t.Fatalf("leave indemnity = %d, want 6 692", result.LeaveIndemnity)
	}
}
