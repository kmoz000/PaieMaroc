package hrdocs

import (
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// An itemized employee with no base this month (0 days) shows a 0 base:
// overtime is printed once (line 110), never again as line 30.
func TestPayslipZeroBaseNotOvertime(t *testing.T) {
	for name, e := range map[string]payroll.Employee{
		"daily":  {DailyPaid: true, DailyRateCentimes: 15_000},
		"base":   {BaseSalaryCentimes: 390_000},
		"hourly": {HourlyPaid: true, HourlyRateCentimes: 2_042, HoursWorked: 0.01},
	} {
		e.ID, e.FirstName, e.LastName, e.Period, e.DaysWorked, e.OvertimeHours25 = "Z1", "A", "B", "2026-06", 0, 4
		result, err := payroll.Calculate(e)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var base *PayslipLine
		lines := PayslipLines(result)
		for i := range lines {
			if lines[i].Code == "30" {
				base = &lines[i]
			}
		}
		if base != nil && base.Gain != result.BaseProrated {
			t.Fatalf("%s: line 30 gain %d, want the prorated base %d (overtime %d)", name, base.Gain, result.BaseProrated, result.OvertimePay)
		}
		if name == "daily" && base != nil && base.Gain != 0 {
			t.Fatalf("daily 0 days: line 30 %+v", *base)
		}
	}
}
