package payroll

import "testing"

func hasIssueSev(issues []ValidationIssue, field, message string, severity string) bool {
	for _, issue := range issues {
		if issue.Field == field && issue.Message == message && string(issue.Severity) == severity {
			return true
		}
	}
	return false
}

// A daily-paid employee may be paid every day of the month (31 in December),
// other modes stay at 30; more than the month minus 4 rest days warns (art.
// 205) without blocking; the CNSS still declares 26.
func TestDailyPaidUpToMonthDays(t *testing.T) {
	e := dailyEmployee()
	e.Period, e.DaysWorked = "2026-12", 31
	if issues := Validate(e); len(issues) > 0 {
		t.Fatalf("daily, 31 days in December refused: %+v", issues)
	}
	r, err := Calculate(e)
	if err != nil || r.BaseProrated != 465_000 || CNSSDeclaredDays(e, r.TaxableGross) != 26 {
		t.Fatalf("31 days: base %d, CNSS %d, %v", r.BaseProrated, CNSSDeclaredDays(e, r.TaxableGross), err)
	}
	if !hasIssueSev(ValidateForSave(e), "daysWorked", WeeklyRestMessage, string(SeverityWarning)) {
		t.Fatal("31 paid days: no weekly-rest warning")
	}
	e.DaysWorked = 27 // = 31 - 4
	if hasIssueSev(ValidateForSave(e), "daysWorked", WeeklyRestMessage, string(SeverityWarning)) {
		t.Fatal("27 days in December warned")
	}
	e.HalfDay = true // 27,5
	if !hasIssueSev(ValidateForSave(e), "daysWorked", WeeklyRestMessage, string(SeverityWarning)) {
		t.Fatal("27,5 days in December: no warning")
	}
	november := dailyEmployee()
	november.Period, november.DaysWorked = "2026-11", 31
	if len(Validate(november)) == 0 {
		t.Fatal("31 days in a 30-day month accepted")
	}
	monthly := Employee{ID: "M1", FirstName: "A", LastName: "B", Period: "2026-12", DaysWorked: 31, BaseSalaryCentimes: 400_000}
	if len(Validate(monthly)) == 0 {
		t.Fatal("monthly employee with 31 days accepted (max 30)")
	}
}
