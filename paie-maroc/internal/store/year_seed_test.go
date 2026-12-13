package store_test

import (
	"context"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/demo"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// The one-year simulation runs through the real store APIs; every closed month
// must stay balanced, leavers must stop being paid, closed months must not move
// after later raises, and the annual summary must equal the twelve months.
func TestLoadYearSimulationInvariants(t *testing.T) {
	if testing.Short() {
		t.Skip("simulation annuelle: test long")
	}
	t.Parallel()
	ctx := context.Background()
	database := openStore(t)
	result, err := database.LoadYearSimulation(ctx, 2026)
	if err != nil {
		t.Fatalf("LoadYearSimulation: %v", err)
	}
	if len(result.Months) != 12 || result.Hires != 14 || result.Exits != 10 || result.Leaves == 0 {
		t.Fatalf("result = %+v", result)
	}
	if _, err := database.LoadYearSimulation(ctx, 2026); err == nil {
		t.Fatal("a non-empty base must be refused")
	}
	periods, err := database.ListPeriods(ctx)
	if err != nil || len(periods) != 12 {
		t.Fatalf("periods = %d, %v", len(periods), err)
	}
	for _, p := range periods {
		if p.Status != store.PeriodClosed {
			t.Fatalf("period %s is %s", p.Period, p.Status)
		}
	}

	plan := demo.NewYearPlan(2026)
	var sumGross, sumNet, sumIR, sumSocial, sumCNSSBase int64
	monthsPaid := map[string]int{}
	for m := 1; m <= 12; m++ {
		lines := plan.Month(m)
		facts := result.Months[m-1]
		period := plan.Period(m)
		if facts.Headcount != len(lines) || facts.Snapshots != facts.Headcount {
			t.Fatalf("%s: headcount %d, snapshots %d, plan %d", period, facts.Headcount, facts.Snapshots, len(lines))
		}
		expected := map[string]demo.MonthLine{}
		for _, line := range lines {
			expected[line.Employee.ID] = line
		}
		employees := []payroll.Employee{}
		if err := database.WalkPeriodEmployees(ctx, period, func(e payroll.Employee) error {
			employees = append(employees, e)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		for _, e := range employees {
			line, ok := expected[e.ID]
			if !ok {
				t.Fatalf("%s: %s is paid but is not employed this month (hire/exit)", period, e.ID)
			}
			if e.Itemized() && e.TargetNetCentimes == 0 && e.BaseSalaryCentimes < demo.YearSalaryFloorCentimes {
				t.Fatalf("%s: %s base %d below the dataset floor", period, e.ID, e.BaseSalaryCentimes)
			}
			for _, absence := range line.Absences {
				if absence.Code == "MAL" && e.DaysWorked >= payroll.StandardMonthlyDays {
					t.Fatalf("%s: %s sick %v but paid %d days (navette not applied)", period, e.ID, absence.Days, e.DaysWorked)
				}
			}
			if line.Leaving {
				items := map[string]int64{}
				for _, item := range e.Items {
					items[item.Code] = item.AmountCentimes
				}
				if items["5110"] != line.STC.LeaveIndemnity || items["5130"] != line.STC.SeveranceIndemnity || items["5120"] != line.STC.NoticeIndemnity {
					t.Fatalf("%s: %s STC items %v differ from ComputeSTC %+v", period, e.ID, items, *line.STC)
				}
			}
			monthsPaid[e.ID]++
		}
		batch, issues := payroll.CalculateBatch(employees)
		if len(issues) > 0 {
			t.Fatalf("%s: %+v", period, issues[0])
		}
		// Closed months never move (July raises rewrote the master records).
		if batch.GrossTotalCentimes != facts.GrossCentimes || batch.NetTotalCentimes != facts.NetCentimes || batch.IncomeTaxTotal != facts.IncomeTaxCentimes {
			t.Fatalf("%s moved after closing: gross %d/%d net %d/%d", period, batch.GrossTotalCentimes, facts.GrossCentimes, batch.NetTotalCentimes, facts.NetCentimes)
		}
		// Balanced month: gross = net + employee contributions + IR + advances + other deductions.
		var advances, deductions int64
		for _, row := range batch.Rows {
			advances += row.Employee.AdvanceCentimes
			deductions += row.OtherDeductions
			sumCNSSBase += min(row.TaxableGross, int64(600_000))
		}
		if left, right := batch.GrossTotalCentimes, batch.NetTotalCentimes+batch.EmployeeSocialTotal+batch.IncomeTaxTotal+advances+deductions; left != right {
			t.Fatalf("%s unbalanced: gross %d vs net+retenues %d", period, left, right)
		}
		sumGross += batch.GrossTotalCentimes
		sumNet += batch.NetTotalCentimes
		sumIR += batch.IncomeTaxTotal
		sumSocial += batch.EmployeeSocialTotal
	}
	annual, err := database.AnnualSummary(ctx, "2026")
	if err != nil {
		t.Fatal(err)
	}
	var aGross, aNet, aIR, aSocial, aCNSSBase int64
	for _, row := range annual {
		if row.Months != monthsPaid[row.EmployeeID] {
			t.Fatalf("annual %s: %d months, paid %d", row.EmployeeID, row.Months, monthsPaid[row.EmployeeID])
		}
		aGross += row.Gross
		aNet += row.NetPay
		aIR += row.IncomeTax
		aSocial += row.EmployeeSocial
		aCNSSBase += row.CNSSBase
	}
	if len(annual) != len(monthsPaid) || aGross != sumGross || aNet != sumNet || aIR != sumIR || aSocial != sumSocial || aCNSSBase != sumCNSSBase {
		t.Fatalf("annual summary %d rows gross %d net %d IR %d social %d cnss %d; months %d rows gross %d net %d IR %d social %d cnss %d",
			len(annual), aGross, aNet, aIR, aSocial, aCNSSBase, len(monthsPaid), sumGross, sumNet, sumIR, sumSocial, sumCNSSBase)
	}
	for _, id := range plan.Gone(13) {
		if monthsPaid[id] == 0 || monthsPaid[id] >= 12 {
			t.Fatalf("leaver %s paid %d months", id, monthsPaid[id])
		}
	}
}
