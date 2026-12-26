package payroll

import (
	"testing"
)

func hourlyEmployee() Employee {
	return Employee{ID: "H1", FirstName: "Sara", LastName: "Amrani", Period: "2026-06", DaysWorked: 26,
		HourlyPaid: true, HourlyRateCentimes: 2000}
}

func hasIssue(issues []ValidationIssue, field, severity string) bool {
	for _, issue := range issues {
		if issue.Field == field && (severity == "" || issue.Severity == severity) {
			return true
		}
	}
	return false
}

// Half days prorate the base exactly: 25,5 days of 5 200 MAD = 5 100 MAD.
func TestHalfDayProrata(t *testing.T) {
	e := Employee{ID: "E1", FirstName: "A", LastName: "B", Period: "2026-06", BaseSalaryCentimes: 520_000, DaysWorked: 25, HalfDay: true}
	result, err := Calculate(e)
	if err != nil {
		t.Fatal(err)
	}
	if result.BaseProrated != 510_000 {
		t.Fatalf("25,5 days: base %d, want 510000", result.BaseProrated)
	}
	e.HalfDay = false
	if result, _ := Calculate(e); result.BaseProrated != 500_000 {
		t.Fatalf("25 days: base %d, want 500000", result.BaseProrated)
	}
	if got := e.WithDaysHalves(51); got.DaysWorked != 25 || !got.HalfDay || got.DaysWorkedHalves() != 51 {
		t.Fatalf("WithDaysHalves(51) = %d, %v", got.DaysWorked, got.HalfDay)
	}
}

// Whole days compute exactly as before the half-day change (base × days / 26).
func TestWholeDaysProrataUnchanged(t *testing.T) {
	for _, base := range []int64{912_345, 342_272, 1_000_001} {
		for days := 0; days <= MaxDaysWorked; days++ {
			e := Employee{BaseSalaryCentimes: base, DaysWorked: days}
			comp := compose(e, periodRules(e), 0)
			want := roundDiv(base*int64(min(days, StandardMonthlyDays)), StandardMonthlyDays)
			if comp.BaseProrated != want {
				t.Fatalf("base %d, %d days: %d, want %d", base, days, comp.BaseProrated, want)
			}
		}
	}
}

// Hourly gross = hours × rate; hours default to the days on the 191-hour month.
func TestHourlyGross(t *testing.T) {
	e := hourlyEmployee()
	result, err := Calculate(e)
	if err != nil {
		t.Fatal(err)
	}
	if result.BaseProrated != 382_000 || result.HoursHundredths != 19_100 || result.Employee.GrossCentimes != 382_000 {
		t.Fatalf("full month: base %d, hours %d, gross %d; want 382000, 19100", result.BaseProrated, result.HoursHundredths, result.Employee.GrossCentimes)
	}
	e.HoursWorked = 100.5
	if result, _ := Calculate(e); result.BaseProrated != 201_000 {
		t.Fatalf("100,5 h: base %d, want 201000", result.BaseProrated)
	}
	e.HoursWorked = 0
	e.DaysWorked, e.HalfDay = 13, true // 27 halves × 191 / 52 = 99,17 h
	if got := e.HoursHundredths(); got != 9_917 {
		t.Fatalf("13,5 days: hours %d, want 9917", got)
	}
	// Items still apply on top.
	e = hourlyEmployee()
	e.Items = []PayItem{{Code: "3010", Label: "Prime", Kind: ItemGain, AmountCentimes: 10_000, Taxable: true}}
	if result, _ := Calculate(e); result.Employee.GrossCentimes != 392_000 {
		t.Fatalf("with a prime: gross %d, want 392000", result.Employee.GrossCentimes)
	}
	// A base salary left on the record is ignored in hourly mode.
	e = hourlyEmployee()
	e.BaseSalaryCentimes = 900_000
	if result, _ := Calculate(e); result.BaseProrated != 382_000 {
		t.Fatalf("hourly with a stale base: %d", result.BaseProrated)
	}
}

// Overtime of an hourly employee is paid on the hourly rate.
func TestHourlyOvertimeBase(t *testing.T) {
	e := hourlyEmployee()
	e.OvertimeHours25 = 10
	e.OvertimeHours100 = 2
	result, err := Calculate(e)
	if err != nil {
		t.Fatal(err)
	}
	// 10 h × 20 × 1,25 + 2 h × 20 × 2 = 250 + 80 MAD.
	if result.OvertimePay != 33_000 {
		t.Fatalf("overtime %d, want 33000", result.OvertimePay)
	}
}

func TestCNSSDeclaredDays(t *testing.T) {
	cases := []struct {
		name string
		e    Employee
		want int
	}{
		{"a typed half day counts a day", Employee{DaysWorked: 25, HalfDay: true}, 26},
		{"half a day only", Employee{HalfDay: true}, 1},
		{"capped at 26", Employee{DaysWorked: 30}, 26},
		{"hourly: days of presence, not hours", Employee{HourlyPaid: true, DaysWorked: 26, HoursWorked: 100}, 26},
		{"hourly typed half day counts a day", Employee{HourlyPaid: true, DaysWorked: 12, HalfDay: true, HoursWorked: 300}, 13},
		{"hourly capped", Employee{HourlyPaid: true, DaysWorked: 30}, 26},
		{"navette: 24 full + 2 half days = 26", Employee{DaysWorked: 25, CNSSDays: 26}, 26},
		{"navette: 20 full + 3 half days = 23", Employee{DaysWorked: 21, HalfDay: true, CNSSDays: 23}, 23},
		{"navette count beyond the days (retyped) ignored", Employee{DaysWorked: 10, CNSSDays: 23}, 10},
		{"closed before the rule: rounded down", Employee{DaysWorked: 25, HalfDay: true, CNSSLegacy: true}, 25},
	}
	for _, c := range cases {
		if got := CNSSDeclaredDays(c.e, 100_000); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

func TestHourlyValidation(t *testing.T) {
	e := hourlyEmployee()
	if issues := Validate(e); len(issues) > 0 {
		t.Fatalf("valid hourly employee refused: %+v", issues)
	}
	noRate := e
	noRate.HourlyRateCentimes = 0
	if !hasIssue(Validate(noRate), "hourlyRateCentimes", "") {
		t.Fatal("hourly without a rate accepted")
	}
	withNet := e
	withNet.TargetNetCentimes = 300_000
	if !hasIssue(Validate(withNet), "hourlyRateCentimes", "") {
		t.Fatal("hourly with a net cible accepted")
	}
	tooMany := e
	tooMany.HoursWorked = 301
	if !hasIssue(Validate(tooMany), "hoursWorked", "") {
		t.Fatal("301 hours accepted")
	}
	half := Employee{ID: "E1", FirstName: "A", LastName: "B", GrossCentimes: 500_000, DaysWorked: 30, HalfDay: true}
	if !hasIssue(Validate(half), "daysWorked", "") {
		t.Fatal("30,5 days accepted")
	}
	half.DaysWorked = 26
	if !hasIssue(ValidateForSave(half), "daysWorked", SeverityWarning) {
		t.Fatal("26,5 days: no advisory")
	}
	if hasIssue(ValidateForSave(half), "daysWorked", SeverityError) {
		t.Fatal("26,5 days blocked")
	}
}

// Under the hourly SMIG warns, never blocks.
func TestHourlySMIGWarning(t *testing.T) {
	e := hourlyEmployee()
	e.HourlyRateCentimes = SMIGHourlyCentimes - 1
	issues := ValidateForSave(e)
	if !hasIssue(issues, "hourlyRateCentimes", SeverityWarning) {
		t.Fatalf("no SMIG warning: %+v", issues)
	}
	if len(BlockingIssues(issues)) > 0 {
		t.Fatalf("SMIG blocks: %+v", BlockingIssues(issues))
	}
	e.HourlyRateCentimes = SMIGHourlyCentimes
	if hasIssue(ValidateForSave(e), "hourlyRateCentimes", "") {
		t.Fatal("SMIG rate warned")
	}
}
