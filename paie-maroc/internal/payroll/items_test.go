package payroll_test

import (
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

func itemizedEmployee() payroll.Employee {
	employee := validEmployee(1)
	employee.GrossCentimes = 0
	employee.Period = "2026-10"
	employee.HireDate = "2019-01-01" // 7 years at 2026-10-31 → 10 %
	employee.BaseSalaryCentimes = 600_000
	employee.DaysWorked = 26
	employee.OvertimeHours25 = 10
	employee.Items = []payroll.PayItem{
		{Code: "PR01", Label: "Prime de rendement", Kind: payroll.ItemGain, AmountCentimes: 50_000, Taxable: true},
		{Code: "IN01", Label: "Indemnité de transport", Kind: payroll.ItemGain, AmountCentimes: 30_000},
		{Code: "RT01", Label: "Remboursement prêt", Kind: payroll.ItemDeduction, AmountCentimes: 20_000},
	}
	employee.MutuelleEmployeeCentimes = 10_000
	employee.MutuelleEmployerCentimes = 12_000
	return employee
}

func TestCalculateItemizedGrossComposition(t *testing.T) {
	t.Parallel()
	result, err := payroll.Calculate(itemizedEmployee())
	if err != nil {
		t.Fatalf("Calculate: %v", err)
	}
	checks := map[string][2]int64{
		"baseProrated": {result.BaseProrated, 600_000},
		"overtimePay":  {result.OvertimePay, 39_267}, // 6000/191 × 10 h × 1.25
		// 10 % of base 6 000 + overtime 392,67 + taxable prime 500 (art. 351;
		// transport is an expense indemnity, outside the base).
		"seniorityBonus": {result.SeniorityBonus, 68_927},
		"taxableGains":   {result.TaxableGains, 50_000},
		"exemptGains":    {result.ExemptGains, 30_000},
		"gross":          {result.Employee.GrossCentimes, 788_194},
		"exempt":         {result.Employee.ExemptCentimes, 30_000},
		"taxableGross":   {result.TaxableGross, 758_194},
		"cnss":           {result.EmployeeCNSS, 26_880},
	}
	for name, pair := range checks {
		if pair[0] != pair[1] {
			t.Errorf("%s = %d, want %d", name, pair[0], pair[1])
		}
	}
	wantNet := result.Employee.GrossCentimes - result.EmployeeCNSS - result.EmployeeAMO - result.EmployeeCIMR -
		result.MutuelleEmployee - result.IncomeTax - result.OtherDeductions
	if result.NetPay != wantNet {
		t.Errorf("net = %d, want %d", result.NetPay, wantNet)
	}
	if result.EmployerCost != result.Employee.GrossCentimes+result.EmployerCNSS+result.EmployerAMO+
		result.MutuelleEmployer+result.FamilyAllowance+result.TrainingTax {
		t.Errorf("employer cost %d does not include mutuelle employer share", result.EmployerCost)
	}
	if result.SeniorityYears != 7 || result.SeniorityRateBP != 1000 {
		t.Errorf("seniority = %d y / %d bp, want 7 y / 1000 bp", result.SeniorityYears, result.SeniorityRateBP)
	}
}

func TestCalculateItemizedProratesAbsences(t *testing.T) {
	t.Parallel()
	employee := itemizedEmployee()
	employee.DaysWorked = 13
	employee.OvertimeHours25 = 0
	employee.Items = nil
	result, err := payroll.Calculate(employee)
	if err != nil {
		t.Fatalf("Calculate: %v", err)
	}
	if result.BaseProrated != 300_000 {
		t.Errorf("baseProrated = %d, want 300000", result.BaseProrated)
	}
}

func TestFamilyReliefDependsOnPeriodYear(t *testing.T) {
	t.Parallel()
	relief := func(period string) int64 {
		employee := validEmployee(1_200_000)
		employee.Dependants = 6
		employee.Period = period
		result, err := payroll.Calculate(employee)
		if err != nil {
			t.Fatalf("Calculate(%s): %v", period, err)
		}
		return result.FamilyRelief
	}
	if got := relief("2025-06"); got != 25_000 { // 6 × 500 / 12
		t.Errorf("2025 relief = %d, want 25000", got)
	}
	if got := relief("2026-06"); got != 30_000 { // 6 × 600 / 12
		t.Errorf("2026 relief = %d, want 30000", got)
	}
}

func TestSeniorityUsesPeriodNotToday(t *testing.T) {
	t.Parallel()
	employee := validEmployee(500_000)
	employee.HireDate = "2020-11-15"
	employee.Period = "2022-10" // < 2 years
	result, err := payroll.Calculate(employee)
	if err != nil {
		t.Fatalf("Calculate: %v", err)
	}
	if result.SeniorityYears != 1 {
		t.Errorf("seniority years = %d, want 1", result.SeniorityYears)
	}
}

func TestValidateRejectsBadItems(t *testing.T) {
	t.Parallel()
	employee := itemizedEmployee()
	employee.Items = append(employee.Items, payroll.PayItem{Label: "", Kind: "bonus", AmountCentimes: -1})
	if issues := payroll.Validate(employee); len(issues) == 0 {
		t.Fatal("expected validation issues for malformed pay item")
	}
}

func TestNonItemizedItemsAddToTypedGross(t *testing.T) {
	t.Parallel()
	employee := validEmployee(500_000)
	employee.Items = []payroll.PayItem{{Label: "Prime", Kind: payroll.ItemGain, AmountCentimes: 10_000, Taxable: true}}
	result, err := payroll.Calculate(employee)
	if err != nil {
		t.Fatalf("Calculate: %v", err)
	}
	if result.Employee.GrossCentimes != 510_000 {
		t.Errorf("gross = %d, want 510000", result.Employee.GrossCentimes)
	}
}

// Mirrors the user's Sage livre de paie (October 2026, matricule 00002):
// net 3 500,00 before a 1 500,00 advance, transport 300,00 exempt → base 3 431,27.
func TestTargetNetSolvesBaseSalary(t *testing.T) {
	t.Parallel()
	employee := validEmployee(1)
	employee.GrossCentimes = 0
	employee.Period = "2026-10"
	employee.HireDate = "2026-01-01"
	employee.DaysWorked = 26
	employee.Dependants = 3
	employee.TargetNetCentimes = 350_000
	employee.AdvanceCentimes = 150_000
	employee.Items = []payroll.PayItem{{Code: "5010", Label: "Indemnité de transport", Kind: payroll.ItemGain, AmountCentimes: 30_000}}
	result, err := payroll.Calculate(employee)
	if err != nil {
		t.Fatalf("Calculate: %v", err)
	}
	if result.BaseProrated != 343_127 {
		t.Errorf("base = %d, want 343127", result.BaseProrated)
	}
	if result.EmployeeCNSS != 15_372 || result.EmployeeAMO != 7_755 {
		t.Errorf("cnss/amo = %d/%d, want 15372/7755", result.EmployeeCNSS, result.EmployeeAMO)
	}
	if result.NetPay != 200_000 {
		t.Errorf("net = %d, want 200000", result.NetPay)
	}
}

func TestTargetNetProratesAbsencesAndPaysOvertime(t *testing.T) {
	t.Parallel()
	full := validEmployee(1)
	full.GrossCentimes = 0
	full.Period = "2026-10"
	full.DaysWorked = 26
	full.TargetNetCentimes = 400_000
	fullResult, err := payroll.Calculate(full)
	if err != nil {
		t.Fatal(err)
	}
	half := full
	half.DaysWorked = 13
	halfResult, err := payroll.Calculate(half)
	if err != nil {
		t.Fatal(err)
	}
	if halfResult.BaseProrated*2 != fullResult.BaseProrated && halfResult.BaseProrated*2 != fullResult.BaseProrated+1 {
		t.Fatalf("13 days base = %d, full = %d", halfResult.BaseProrated, fullResult.BaseProrated)
	}
	if halfResult.NetPay >= fullResult.NetPay {
		t.Fatalf("absences must reduce net: %d >= %d", halfResult.NetPay, fullResult.NetPay)
	}
	overtime := full
	overtime.OvertimeHours25 = 10
	overtimeResult, err := payroll.Calculate(overtime)
	if err != nil {
		t.Fatal(err)
	}
	if overtimeResult.OvertimePay <= 0 || overtimeResult.NetPay <= fullResult.NetPay {
		t.Fatalf("overtime must add to net: %+v", overtimeResult)
	}
}
