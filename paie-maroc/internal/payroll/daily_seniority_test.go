package payroll

import "testing"

func dailyEmployee() Employee {
	return Employee{ID: "D1", FirstName: "Nadia", LastName: "Idrissi", Period: "2026-06", DaysWorked: 20,
		DailyPaid: true, DailyRateCentimes: 15_000}
}

// Daily gross = paid days × daily rate; a half day pays half; days are not
// capped at 26 (every paid day is paid).
func TestDailyGross(t *testing.T) {
	e := dailyEmployee()
	result, err := Calculate(e)
	if err != nil {
		t.Fatal(err)
	}
	if result.BaseProrated != 300_000 || result.Employee.GrossCentimes != 300_000 {
		t.Fatalf("20 days × 150: base %d, gross %d; want 300000", result.BaseProrated, result.Employee.GrossCentimes)
	}
	e.HalfDay = true // 20,5 days
	if result, _ := Calculate(e); result.BaseProrated != 307_500 {
		t.Fatalf("20,5 days: base %d, want 307500", result.BaseProrated)
	}
	e.DaysWorked, e.HalfDay = 27, false
	if result, _ := Calculate(e); result.BaseProrated != 405_000 {
		t.Fatalf("27 days: base %d, want 405000 (not capped)", result.BaseProrated)
	}
	// A base salary left on the record is ignored in daily mode; items apply on top.
	e = dailyEmployee()
	e.BaseSalaryCentimes = 900_000
	e.Items = []PayItem{{Code: "3010", Label: "Prime", Kind: ItemGain, AmountCentimes: 10_000, Taxable: true}}
	if result, _ := Calculate(e); result.Employee.GrossCentimes != 310_000 {
		t.Fatalf("daily with a prime: gross %d, want 310000", result.Employee.GrossCentimes)
	}
	if gross, ok := ComposedGross(dailyEmployee()); !ok || gross != 300_000 {
		t.Fatalf("ComposedGross = %d, %v", gross, ok)
	}
}

// Overtime of a daily employee: hourly rate = daily rate × 26 / 191 h (the
// monthly convention), with the same majorations.
func TestDailyOvertime(t *testing.T) {
	e := dailyEmployee()
	e.OvertimeHours25 = 10
	result, err := Calculate(e)
	if err != nil {
		t.Fatal(err)
	}
	// 150 × 26 / 191 = 20,4188 MAD/h; 10 h × 125 % = 255,24 MAD.
	want := roundDiv(15_000*26*1000*125, 191*100*100)
	if result.OvertimePay != want || want != 25_524 {
		t.Fatalf("overtime %d, want %d (25524)", result.OvertimePay, want)
	}
	// Same as a monthly employee whose base is the daily rate × 26.
	monthly := Employee{ID: "M1", FirstName: "A", LastName: "B", Period: "2026-06", DaysWorked: 26, BaseSalaryCentimes: 15_000 * 26, OvertimeHours25: 10}
	if m, _ := Calculate(monthly); m.OvertimePay != result.OvertimePay {
		t.Fatalf("monthly overtime %d != daily %d", m.OvertimePay, result.OvertimePay)
	}
}

// CNSS declared days are the days with a paid presence (a half day counts
// a day), 26 at most; a paid month declares at least 1 day.
func TestDailyCNSSDays(t *testing.T) {
	e := dailyEmployee()
	e.HalfDay = true
	if got := CNSSDeclaredDays(e, 307_500); got != 21 {
		t.Fatalf("20,5 days: CNSS %d, want 21", got)
	}
	half := dailyEmployee()
	half.DaysWorked, half.HalfDay = 0, true // one half day: 75,00 MAD
	if r, _ := Calculate(half); r.TaxableGross != 7_500 || CNSSDeclaredDays(half, r.TaxableGross) != 1 {
		t.Fatalf("one half day: salary %d, CNSS %d; want 7500 / 1", r.TaxableGross, CNSSDeclaredDays(half, r.TaxableGross))
	}
	zero := dailyEmployee()
	zero.DaysWorked = 0
	if got := CNSSDeclaredDays(zero, 0); got != 0 {
		t.Fatalf("no day, no salary: CNSS %d, want 0", got)
	}
	overtimeOnly := zero
	overtimeOnly.OvertimeHours25 = 4
	if r, _ := Calculate(overtimeOnly); CNSSDeclaredDays(overtimeOnly, r.TaxableGross) != 1 {
		t.Fatalf("salary without days: CNSS %d, want 1", CNSSDeclaredDays(overtimeOnly, r.TaxableGross))
	}
	e.DaysWorked = 28
	if got := CNSSDeclaredDays(e, 420_000); got != 26 {
		t.Fatalf("28 days: CNSS %d, want 26", got)
	}
}

// Under the daily SMIG (monthly SMIG / 26) is a warning, never a block; the
// rate is required and the mode excludes hourly pay and the net cible.
func TestDailyValidation(t *testing.T) {
	e := dailyEmployee()
	smig, ok := periodRules(e).SMIGDailyOn(periodStart(e.Period))
	if !ok || smig != 342_272/26 {
		t.Fatalf("daily SMIG %d, %v; want %d", smig, ok, 342_272/26)
	}
	e.DailyRateCentimes = smig - 1
	issues := ValidateForSave(e)
	if !hasIssue(issues, "dailyRateCentimes", SeverityWarning) || hasIssue(issues, "dailyRateCentimes", SeverityError) {
		t.Fatalf("under SMIG: %+v", issues)
	}
	e.DailyRateCentimes = smig
	if hasIssue(ValidateForSave(e), "dailyRateCentimes", "") {
		t.Fatal("at the SMIG: no warning expected")
	}
	for name, bad := range map[string]Employee{
		"no rate":    {ID: "D", FirstName: "A", LastName: "B", DaysWorked: 20, DailyPaid: true},
		"and hourly": {ID: "D", FirstName: "A", LastName: "B", DaysWorked: 20, DailyPaid: true, DailyRateCentimes: 15_000, HourlyPaid: true, HourlyRateCentimes: 2000},
		"and net":    {ID: "D", FirstName: "A", LastName: "B", DaysWorked: 20, DailyPaid: true, DailyRateCentimes: 15_000, TargetNetCentimes: 300_000},
	} {
		if !hasIssue(Validate(bad), "dailyRateCentimes", "") {
			t.Fatalf("%s: expected a blocking issue", name)
		}
	}
}

func seniorEmployee() Employee {
	// 6 years of service in June 2026: 10 %.
	return Employee{ID: "S1", FirstName: "Omar", LastName: "Alaoui", Period: "2026-06", DaysWorked: 26,
		HireDate: "2020-01-01", BaseSalaryCentimes: 500_000}
}

// Seniority bonus: computed by default (inherit or on); set aside when off,
// with the warning and the legal rate reported as waived.
func TestSeniorityToggle(t *testing.T) {
	on, err := Calculate(seniorEmployee())
	if err != nil {
		t.Fatal(err)
	}
	if on.SeniorityBonus != 50_000 || on.SeniorityRateBP != 1000 || on.SeniorityWaivedBP != 0 {
		t.Fatalf("inherit: bonus %d rate %d waived %d", on.SeniorityBonus, on.SeniorityRateBP, on.SeniorityWaivedBP)
	}
	explicit := seniorEmployee()
	explicit.SeniorityMode = SeniorityOn
	if r, _ := Calculate(explicit); r.SeniorityBonus != on.SeniorityBonus {
		t.Fatalf("on: bonus %d", r.SeniorityBonus)
	}
	if hasIssue(ValidateForSave(explicit), "seniorityMode", "") {
		t.Fatal("on: no warning expected")
	}
	for name, e := range map[string]Employee{
		"fiche off":    func() Employee { e := seniorEmployee(); e.SeniorityMode = SeniorityOff; return e }(),
		"resolved off": func() Employee { e := seniorEmployee(); e.SeniorityOff = true; return e }(),
	} {
		r, err := Calculate(e)
		if err != nil {
			t.Fatal(err)
		}
		if r.SeniorityBonus != 0 || r.SeniorityRateBP != 0 || r.SeniorityWaivedBP != 1000 || r.Employee.GrossCentimes != 500_000 {
			t.Fatalf("%s: bonus %d rate %d waived %d gross %d", name, r.SeniorityBonus, r.SeniorityRateBP, r.SeniorityWaivedBP, r.Employee.GrossCentimes)
		}
		issues := ValidateForSave(e)
		if !hasIssue(issues, "seniorityMode", SeverityWarning) || len(BlockingIssues(issues)) > 0 {
			t.Fatalf("%s: issues %+v", name, issues)
		}
		if gross, _ := ComposedGross(e); gross != 500_000 {
			t.Fatalf("%s: ComposedGross %d", name, gross)
		}
	}
	// Off with less than 2 years: no legal rate, no warning.
	young := seniorEmployee()
	young.HireDate, young.SeniorityMode = "2025-06-01", SeniorityOff
	if hasIssue(ValidateForSave(young), "seniorityMode", "") {
		t.Fatal("no legal rate: no warning expected")
	}
	// Typed gross with the bonus off: no « incluez-la dans le brut » warning.
	typed := Employee{ID: "G1", FirstName: "A", LastName: "B", Period: "2026-06", DaysWorked: 26, HireDate: "2020-01-01",
		GrossCentimes: 500_000, SeniorityMode: SeniorityOff}
	if hasIssue(ValidateForSave(typed), "grossCentimes", "") {
		t.Fatal("typed gross, bonus off: the « incluez-la » warning must not show")
	}
	// Daily pay with seniority: the rate applies to the daily base.
	daily := dailyEmployee()
	daily.HireDate = "2020-01-01"
	if r, _ := Calculate(daily); r.SeniorityBonus != 30_000 {
		t.Fatalf("daily seniority %d, want 30000", r.SeniorityBonus)
	}
}
