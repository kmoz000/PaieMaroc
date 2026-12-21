package rulesref

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

func generatedFile(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..", filepath.FromSlash(GeneratedPath))
}

// The TS file read by the legal tooltips must be exactly what the engine applies.
func TestGeneratedTSUpToDate(t *testing.T) {
	want, err := RenderTS()
	if err != nil {
		t.Fatal(err)
	}
	path := generatedFile(t)
	if os.Getenv("RULESREF_UPDATE") == "1" {
		if err := os.WriteFile(path, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run RULESREF_UPDATE=1 go test ./internal/rulesref)", err)
	}
	// A Windows checkout may convert line endings (core.autocrlf): compare content.
	got = bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n"))
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is stale: run RULESREF_UPDATE=1 go test ./internal/rulesref", GeneratedPath)
	}
}

// Every year outside [FirstYear, LastYear] applies the rules of the nearest bound,
// so the snapshot covers every regime of the engine.
func TestYearRegimesCovered(t *testing.T) {
	for year := 1990; year <= 2100; year++ {
		nearest := min(max(year, FirstYear), LastYear)
		if !reflect.DeepEqual(ForYear(year), ForYear(nearest)) {
			t.Fatalf("year %d differs from %d: widen FirstYear/LastYear", year, nearest)
		}
	}
}

// The year-independent values shown once in the snapshot (taken from the
// latest rules file) are the same in every rules file.
func TestYearIndependentValuesAgree(t *testing.T) {
	sets := payroll.AllRuleSets()
	latest := sets[len(sets)-1]
	for _, set := range sets {
		if set.CNSS != latest.CNSS || set.AMO != latest.AMO || set.FamilyAllowanceRateBP != latest.FamilyAllowanceRateBP ||
			set.TrainingTaxRateBP != latest.TrainingTaxRateBP || set.CIMR != latest.CIMR || set.Overtime != latest.Overtime ||
			set.FamilyRelief.MaxDependants != latest.FamilyRelief.MaxDependants || (set.MinimumWage != nil && *set.MinimumWage != *latest.MinimumWage) ||
			!reflect.DeepEqual(set.Seniority, latest.Seniority) {
			t.Errorf("%s differs from %s in a value the snapshot shows once: add it to YearRules", set.ID, latest.ID)
		}
	}
}

func pct(value, bp int64) int64 { return (value*bp + 5_000) / 10_000 }

// The snapshot values reproduce the engine's results (not only its constants).
func TestSnapshotMatchesCalculation(t *testing.T) {
	s := Build()
	for _, gross := range []int64{450_000, 1_000_000, 3_000_000} {
		employee := payroll.Employee{
			ID: "T1", FirstName: "A", LastName: "B", CIN: "AB123456", RIB: "011780000012345678901393",
			DaysWorked: 26, GrossCentimes: gross, Period: "2026-03", CIMRRateBP: 600,
		}
		r, err := payroll.Calculate(employee)
		if err != nil {
			t.Fatal(err)
		}
		base := min(gross, s.CNSS.MonthlyCeilingCentimes)
		checks := map[string][2]int64{
			"employeeCnss":    {r.EmployeeCNSS, pct(base, s.CNSS.EmployeeRateBP)},
			"employerCnss":    {r.EmployerCNSS, pct(base, s.CNSS.EmployerRateBP)},
			"employeeAmo":     {r.EmployeeAMO, pct(gross, s.AMO.EmployeeRateBP)},
			"employerAmo":     {r.EmployerAMO, pct(gross, s.AMO.EmployerRateBP)},
			"familyAllowance": {r.FamilyAllowance, pct(gross, s.EmployerOnly.FamilyAllowanceRateBP)},
			"trainingTax":     {r.TrainingTax, pct(gross, s.EmployerOnly.TrainingTaxRateBP)},
			"employerCimr":    {r.EmployerCIMR, (gross*600*s.CIMR.EmployerFactorTenths + 50_000) / 100_000},
		}
		year := s.ByYear["2026"]
		annual := gross * 12
		fp := year.ProfessionalExpense
		rate := fp.RateBP
		if fp.HasHighIncomeThreshold && annual > fp.HighIncomeThresholdAnnual {
			rate = fp.HighIncomeRateBP
		}
		checks["professionalExpense"] = [2]int64{r.ProfessionalExpense, (min(pct(annual, rate), fp.CapAnnualCentimes) + 6) / 12}
		taxable := r.NetTaxable * 12
		var ir int64
		for _, b := range year.IncomeTaxBrackets {
			if b.UpToAnnualCentimes == 0 || taxable <= b.UpToAnnualCentimes {
				ir = pct(taxable, b.RateBP) - b.DeductionAnnualCentimes
				break
			}
		}
		checks["incomeTax"] = [2]int64{r.IncomeTax, max(0, (ir+6)/12)}
		for name, pair := range checks {
			if pair[0] != pair[1] {
				t.Errorf("gross %d: %s engine %d, snapshot %d", gross, name, pair[0], pair[1])
			}
		}
	}
	for _, tier := range s.Seniority {
		if got := payroll.SeniorityRateBasisPoints(tier.MinYears); got != tier.RateBP {
			t.Errorf("seniority %d years: engine %d, snapshot %d", tier.MinYears, got, tier.RateBP)
		}
	}
	if got := payroll.AnnualLeaveEntitlementDays(100); got != s.Leave.MaxDaysPerYear {
		t.Errorf("leave cap: engine %v, snapshot %v", got, s.Leave.MaxDaysPerYear)
	}
	if got := payroll.AnnualLeaveEntitlementDays(0); got != s.Leave.BaseDaysPerYear || s.Leave.DaysPerMonth*12 != got {
		t.Errorf("leave base: engine %v, snapshot %v / %v a month", got, s.Leave.BaseDaysPerYear, s.Leave.DaysPerMonth)
	}
	stc, err := hrdocs.ComputeSTC(hrdocs.STCInput{HireDate: "2020-01-01", ExitDate: "2025-01-01", Reason: hrdocs.ReasonDismissal, MonthlyGrossCentimes: 1_000_000})
	if err != nil {
		t.Fatal(err)
	}
	if want := float64(s.Severance.Tiers[0].HoursPerYear * 5); stc.SeveranceHours != want {
		t.Errorf("severance 5 years: engine %v h, snapshot %v h", stc.SeveranceHours, want)
	}
}
