package payroll

import (
	"strings"
	"testing"
	"time"
)

// Schema of every rules file: barème ascending with one open last bracket,
// sommes à déduire continuous (the tax is the same on both sides of every
// bound), rates and amounts in plausible ranges, a cited source.
func TestRulesFilesSchema(t *testing.T) {
	if len(ruleSets) < 3 {
		t.Fatalf("only %d rules files", len(ruleSets))
	}
	inRange := func(id, name string, value, low, high int64) {
		if value < low || value > high {
			t.Errorf("%s: %s = %d outside [%d, %d]", id, name, value, low, high)
		}
	}
	for i, set := range ruleSets {
		id := set.ID
		if i > 0 && !set.effective.After(ruleSets[i-1].effective) {
			t.Errorf("%s: effective dates not increasing", id)
		}
		if strings.TrimSpace(set.Source) == "" || strings.TrimSpace(set.Citations.IncomeTax) == "" ||
			strings.TrimSpace(set.Citations.ProfessionalExpense) == "" || strings.TrimSpace(set.Citations.FamilyRelief) == "" {
			t.Errorf("%s: no source or citation", id)
		}
		if set.Definitive && i != len(ruleSets)-1 {
			t.Errorf("%s: only the latest file may be definitive", id)
		}
		brackets := set.IncomeTaxBrackets
		if len(brackets) < 2 {
			t.Fatalf("%s: barème has %d brackets", id, len(brackets))
		}
		if brackets[0].RateBP != 0 || brackets[0].DeductionAnnualCentimes != 0 {
			t.Errorf("%s: first bracket must be exempt (0 %%, no deduction)", id)
		}
		for j, bracket := range brackets {
			last := j == len(brackets)-1
			if last != (bracket.UpToAnnualCentimes == 0) {
				t.Errorf("%s: bracket %d: only the last bracket is open", id, j)
			}
			inRange(id, "IR rate", bracket.RateBP, 0, 5_000)
			if j == 0 {
				continue
			}
			prev := brackets[j-1]
			if !last && bracket.UpToAnnualCentimes <= prev.UpToAnnualCentimes {
				t.Errorf("%s: bracket %d not ascending", id, j)
			}
			if bracket.RateBP <= prev.RateBP {
				t.Errorf("%s: bracket %d rate not increasing", id, j)
			}
			// Continuity at the lower bound B: rate×B − deduction = prevRate×B − prevDeduction.
			bound := prev.UpToAnnualCentimes
			want := prev.DeductionAnnualCentimes + bound*(bracket.RateBP-prev.RateBP)/10_000
			if bound*(bracket.RateBP-prev.RateBP)%10_000 != 0 || bracket.DeductionAnnualCentimes != want {
				t.Errorf("%s: bracket %d deduction %d, continuity needs %d", id, j, bracket.DeductionAnnualCentimes, want)
			}
		}
		fp := set.ProfessionalExpense
		inRange(id, "frais pro rate", fp.RateBP, 1_000, 5_000)
		inRange(id, "frais pro high-income rate", fp.HighIncomeRateBP, 1_000, 5_000)
		inRange(id, "frais pro cap", fp.CapAnnualCentimes, 1_000_000, 10_000_000)
		if fp.HasHighIncomeThreshold != (fp.HighIncomeThresholdAnnual > 0) {
			t.Errorf("%s: frais pro threshold flag and amount disagree", id)
		}
		if !fp.HasHighIncomeThreshold && fp.HighIncomeRateBP != fp.RateBP {
			t.Errorf("%s: single-rate frais pro must repeat its rate", id)
		}
		inRange(id, "family relief", set.FamilyRelief.PerDependantAnnualCentimes, 10_000, 200_000)
		inRange(id, "family relief dependants", int64(set.FamilyRelief.MaxDependants), 1, 10)
		inRange(id, "CNSS employee", set.CNSS.EmployeeRateBP, 1, 1_000)
		inRange(id, "CNSS employer", set.CNSS.EmployerRateBP, 1, 2_000)
		inRange(id, "CNSS ceiling", set.CNSS.MonthlyCeilingCentimes, 100_000, 10_000_000)
		inRange(id, "AMO employee", set.AMO.EmployeeRateBP, 1, 1_000)
		inRange(id, "AMO participation", set.AMO.EmployerParticipationRateBP, 0, 1_000)
		inRange(id, "allocations familiales", set.FamilyAllowanceRateBP, 1, 1_500)
		inRange(id, "TFP", set.TrainingTaxRateBP, 1, 500)
		inRange(id, "CIMR factor", set.CIMR.EmployerFactorTenths, 10, 20)
		inRange(id, "CIMR max", int64(set.CIMR.MaxEmployeeRateBP), 100, 2_000)
		inRange(id, "overtime 25", set.Overtime.Majoration25BP, 2_500, 2_500)
		inRange(id, "overtime 50", set.Overtime.Majoration50BP, 5_000, 5_000)
		inRange(id, "overtime 100", set.Overtime.Majoration100BP, 10_000, 10_000)
		if len(set.Seniority) == 0 {
			t.Errorf("%s: no seniority steps", id)
		}
		for j, tier := range set.Seniority {
			inRange(id, "seniority rate", int64(tier.RateBP), 1, 5_000)
			if j > 0 && (tier.MinYears <= set.Seniority[j-1].MinYears || tier.RateBP <= set.Seniority[j-1].RateBP) {
				t.Errorf("%s: seniority step %d not ascending", id, j)
			}
		}
		wage := set.MinimumWage
		if wage == nil {
			if set.effective.Year() >= 2026 {
				t.Errorf("%s: no minimum wage", id)
			}
			continue
		}
		if strings.TrimSpace(wage.SMIGSource) == "" || strings.TrimSpace(wage.SMAGSource) == "" {
			t.Errorf("%s: minimum wage without its décret", id)
		}
		inRange(id, "SMIG", wage.SMIGHourlyCentimes, 1_000, 5_000)
		inRange(id, "SMAG", wage.SMAGDailyCentimes, 5_000, 30_000)
		for _, from := range []string{wage.SMIGFrom, wage.SMAGFrom} {
			if _, err := time.Parse("2006-01-02", from); err != nil {
				t.Errorf("%s: minimum wage date %q", id, from)
			}
		}
	}
}

func TestRulesForPicksLatestFileOnOrBeforePeriod(t *testing.T) {
	for _, tc := range []struct {
		period, id string
		warns      bool
	}{
		{"2019-06", "MA-2020-01-01", true}, // before the first file: oldest file, unconfirmed
		{"2020-01", "MA-2020-01-01", false},
		{"2022-12", "MA-2022-01-01", false},
		{"2023-12", "MA-2023-01-01", false},
		{"2024-01", "MA-2024-01-01", false},
		{"2024-12", "MA-2024-01-01", false},
		{"2025-07", "MA-2025-01-01", false},
		{"2026-11", "MA-2026-01-01", false},
		{"2027-01", "MA-2027-01-01", false},
		{"2030-12", "MA-2030-01-01", false},
		{"2031-01", "MA-2031-01-01", false},
		{"2035-03", "MA-2031-01-01", false}, // definitive regime stays in force
	} {
		set, warning := RulesFor(tc.period)
		if set.ID != tc.id || (warning != "") != tc.warns {
			t.Errorf("%s: got %s %q, want %s warns=%v", tc.period, set.ID, warning, tc.id, tc.warns)
		}
	}
}

// Fail closed: a year with no rules file of its own (and no definitive regime)
// is computed with the latest rules and flagged, never blocked.
func TestUnconfirmedYearWarnsButComputes(t *testing.T) {
	if got := RulesWarning(2027, "MA-2026-01-01"); got != "Barème 2027 non confirmé : règles de MA-2026-01-01 appliquées" {
		t.Fatalf("message %q", got)
	}
	// Without the 2027+ files, 2027 would fall back to 2026 with the warning.
	saved := ruleSets
	t.Cleanup(func() { ruleSets = saved })
	for i, set := range saved {
		if set.ID == "MA-2026-01-01" {
			ruleSets = saved[:i+1]
		}
	}
	set, warning := rulesAt(time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC))
	if set.ID != "MA-2026-01-01" || warning != "Barème 2027 non confirmé : règles de MA-2026-01-01 appliquées" {
		t.Fatalf("got %s %q", set.ID, warning)
	}
	employee := Employee{ID: "W", FirstName: "A", LastName: "B", DaysWorked: 26, GrossCentimes: 800_000, Period: "2027-03"}
	result, err := Calculate(employee)
	if err != nil {
		t.Fatal(err)
	}
	if result.RulesID != "MA-2026-01-01" || result.RulesWarning != warning {
		t.Fatalf("result stamped %s %q", result.RulesID, result.RulesWarning)
	}
	batch, issues := CalculateBatch([]Employee{employee})
	if len(issues) != 0 || len(batch.RulesWarnings) != 1 || batch.RulesWarnings[0] != warning || batch.RulesIDs[0] != "MA-2026-01-01" {
		t.Fatalf("batch %v %v %v", batch.RulesIDs, batch.RulesWarnings, issues)
	}
	saveWarnings := 0
	for _, issue := range ValidateForSave(employee) {
		if issue.Field == "period" {
			saveWarnings++
			if issue.Severity != SeverityWarning || issue.Message != warning+"." {
				t.Fatalf("save issue %+v", issue)
			}
		}
	}
	if saveWarnings != 1 {
		t.Fatalf("%d save warnings for the unconfirmed year", saveWarnings)
	}
	employee.Period = "2026-12"
	if result, _ := Calculate(employee); result.RulesWarning != "" || result.RulesID != "MA-2026-01-01" {
		t.Fatalf("2026 flagged: %+v", result.RulesWarning)
	}
	for _, issue := range ValidateForSave(employee) {
		if issue.Field == "period" {
			t.Fatalf("2026 save flagged: %+v", issue)
		}
	}
}

// The copy handed out by RulesFor cannot change what the engine applies.
func TestRulesForReturnsACopy(t *testing.T) {
	set, _ := RulesFor("2026-05")
	set.IncomeTaxBrackets[1].RateBP = 9_999
	set.Seniority[0].RateBP = 9_999
	again, _ := RulesFor("2026-05")
	if again.IncomeTaxBrackets[1].RateBP == 9_999 || again.Seniority[0].RateBP == 9_999 {
		t.Fatal("rules mutated through RulesFor")
	}
	IncomeTaxBrackets(2026)[1].RateBP = 9_999
	if rulesForYear(2026).IncomeTaxBrackets[1].RateBP == 9_999 {
		t.Fatal("rules mutated through IncomeTaxBrackets")
	}
}

// The constants other packages still use mirror the current rules file.
func TestCompatConstantsMatchCurrentRules(t *testing.T) {
	latest := ruleSets[len(ruleSets)-1]
	if SMIGHourlyCentimes != latest.MinimumWage.SMIGHourlyCentimes || EmployeeAMORateBP != latest.AMO.EmployeeRateBP {
		t.Fatalf("compat constants out of date: SMIG %d/%d, AMO %d/%d", SMIGHourlyCentimes,
			latest.MinimumWage.SMIGHourlyCentimes, EmployeeAMORateBP, latest.AMO.EmployeeRateBP)
	}
}

// Reference payslip of November 2026 (net cible), checked against the payslip
// of the reference software.
func TestReferenceNovember2026NetTarget(t *testing.T) {
	r, err := Calculate(Employee{ID: "REF", FirstName: "A", LastName: "B", TargetNetCentimes: 320_000, DaysWorked: 26,
		HireDate: "2026-07-01", Dependants: 2, Period: "2026-11"})
	if err != nil {
		t.Fatal(err)
	}
	got := [8]int64{r.Employee.GrossCentimes, r.EmployeeCNSS, r.EmployerCNSS, r.EmployeeAMO, r.ProfessionalExpense, r.NetTaxable, r.IncomeTax, r.NetPay}
	if want := [8]int64{343_127, 15_372, 30_813, 7_755, 120_094, 199_906, 0, 320_000}; got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
	if r.RulesID != "MA-2026-01-01" {
		t.Fatalf("rules %s", r.RulesID)
	}
}

// LF 60.26 (2027): hand-computed payslips (amounts in centimes).
func TestRules2027HandChecked(t *testing.T) {
	calc := func(gross int64, dependants int) Result {
		r, err := Calculate(Employee{ID: "X", FirstName: "A", LastName: "B", DaysWorked: 26, GrossCentimes: gross, Dependants: dependants, Period: "2027-06"})
		if err != nil {
			t.Fatal(err)
		}
		if r.RulesID != "MA-2027-01-01" || r.RulesWarning != "" {
			t.Fatalf("rules %s %q", r.RulesID, r.RulesWarning)
		}
		return r
	}
	// SBI 5 000: CNSS 224,00, AMO 113,00; frais pro 45 % × 60 000 = 27 000 a
	// year (under the 35 000 cap) = 2 250,00 a month; net imposable 2 413,00
	// (28 956 a year, under 60 000) → IR 0; net 4 663,00.
	if r := calc(500_000, 0); r.ProfessionalExpense != 225_000 || r.NetTaxable != 241_300 || r.IncomeTax != 0 || r.NetPay != 466_300 {
		t.Errorf("SBI 5 000: %+v", r)
	}
	// 10 000, 2 dependants: CNSS 268,80 (ceiling), AMO 226,00, frais pro capped
	// 35 000/12 = 2 916,67; net imposable 6 588,53 → 79 062,36 a year: 10 % −
	// 6 000 = 1 906,24; relief 2 × 700 = 1 400 → IR 506,24/12 = 42,19.
	if r := calc(1_000_000, 2); r.NetTaxable != 658_853 || r.IncomeTax != 4_219 || r.FamilyRelief != 11_666 || r.NetPay != 946_301 {
		t.Errorf("10 000, 2 dependants: %+v", r)
	}
	// 30 000: net imposable 30 000 − 268,80 − 678 − 2 916,67 = 26 136,53 →
	// 313 638,36 a year: 37 % − 33 400 = 82 646,19 → IR 6 887,18.
	if r := calc(3_000_000, 0); r.NetTaxable != 2_613_653 || r.IncomeTax != 688_718 || r.NetPay != 2_216_602 {
		t.Errorf("30 000: %+v", r)
	}
	// 7 dependants: the relief is capped at 6 × 700 = 4 200 a year.
	if r := calc(3_000_000, 7); r.IncomeTax != 688_718-35_000 {
		t.Errorf("relief cap: IR %d", r.IncomeTax)
	}
}

// 2031 (definitive barème, CGI art. 73-I): 30 000 MAD → net imposable 26 136,53
// (as in 2027) → 313 638,36 a year, in the 20 % bracket (≤ 500 000): 62 727,67
// − 21 000 = 41 727,67 → IR 3 477,31 a month.
func TestRules2031TopBracketHandChecked(t *testing.T) {
	r, err := Calculate(Employee{ID: "X", FirstName: "A", LastName: "B", DaysWorked: 26, GrossCentimes: 3_000_000, Period: "2031-06"})
	if err != nil {
		t.Fatal(err)
	}
	if r.RulesID != "MA-2031-01-01" || r.NetTaxable != 2_613_653 || r.IncomeTax != 347_731 {
		t.Fatalf("%s: net imposable %d, IR %d", r.RulesID, r.NetTaxable, r.IncomeTax)
	}
}
