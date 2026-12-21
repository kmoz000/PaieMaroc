package payroll

import (
	"testing"
	"time"
)

// A seniority-step reminder quotes the rate of the rules in force on its due
// date, not this month's: here a later rules file with another 2-year rate.
func TestSeniorityReminderUsesRulesOfDueDate(t *testing.T) {
	saved := ruleSets
	t.Cleanup(func() { ruleSets = saved })
	changed := saved[len(saved)-1].clone()
	changed.Seniority = []SeniorityTier{{MinYears: 2, RateBP: 700}, {MinYears: 5, RateBP: 1000}}
	changed.effective = time.Date(2099, 3, 1, 0, 0, 0, 0, time.UTC)
	changed.ID, changed.Effective = "MA-2099-03-01", "2099-03-01"
	ruleSets = append(append([]*RuleSet(nil), saved...), &changed)

	if got := SeniorityRateBasisPointsOn(time.Date(2099, 3, 1, 0, 0, 0, 0, time.UTC), 2); got != 700 {
		t.Fatalf("rate on the due date %d, want 700", got)
	}
	if got := SeniorityRateBasisPointsOn(time.Date(2099, 2, 28, 0, 0, 0, 0, time.UTC), 2); got != 500 {
		t.Fatalf("rate before the new file %d, want 500", got)
	}
	employee := Employee{ID: "R1", FirstName: "A", LastName: "B", HireDate: "2097-03-01"}
	today := time.Date(2099, 2, 15, 0, 0, 0, 0, time.UTC) // today's month still has 500 bp
	found := false
	for _, reminder := range DueReminders(employee, today, nil, DefaultReminderWindow) {
		if reminder.Kind == ReminderSeniorityStep {
			found = true
			if reminder.Years != 2 || reminder.RateBP != 700 || reminder.PrevRateBP != 0 {
				t.Fatalf("reminder %+v, want 2 years at 700 bp", reminder)
			}
		}
	}
	if !found {
		t.Fatal("no seniority-step reminder")
	}
}
