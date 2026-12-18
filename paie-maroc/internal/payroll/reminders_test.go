package payroll

import (
	"testing"
	"time"
)

func reminderDay(t *testing.T, value string) time.Time {
	t.Helper()
	day, err := time.Parse("2006-01-02", value)
	if err != nil {
		t.Fatal(err)
	}
	return day
}

func remindersByKind(list []Reminder) map[string]Reminder {
	out := map[string]Reminder{}
	for _, reminder := range list {
		out[reminder.Kind] = reminder
	}
	return out
}

func TestDueRemindersAnniversaryWindow(t *testing.T) {
	employee := Employee{ID: "E1", HireDate: "2023-03-15"}
	// 31 days before: nothing yet; 30 days before: shown.
	if got := DueReminders(employee, reminderDay(t, "2026-02-12"), nil, DefaultReminderWindow); len(got) != 0 {
		t.Fatalf("shown 31 days before: %+v", got)
	}
	got := remindersByKind(DueReminders(employee, reminderDay(t, "2026-02-13"), nil, DefaultReminderWindow))
	for _, kind := range []string{ReminderSalaryReview, ReminderAnnualReview, ReminderMedicalVisit} {
		reminder, ok := got[kind]
		if !ok || reminder.DueDate != "2026-03-15" || reminder.Year != 2026 || reminder.DaysLeft != 30 {
			t.Fatalf("%s: %+v", kind, reminder)
		}
	}
	if _, ok := got[ReminderSeniorityStep]; ok {
		t.Fatal("3 years is not a seniority step")
	}
	// Overdue within the grace period, gone after it.
	late := DueReminders(employee, reminderDay(t, "2026-05-14"), nil, DefaultReminderWindow)
	if len(late) != 3 || late[0].DaysLeft != -60 {
		t.Fatalf("overdue: %+v", late)
	}
	if got := DueReminders(employee, reminderDay(t, "2026-05-15"), nil, DefaultReminderWindow); len(got) != 0 {
		t.Fatalf("past the grace period: %+v", got)
	}
	// Year 0 (hire year) never reminds.
	fresh := Employee{ID: "E2", HireDate: "2026-12-20"}
	if got := DueReminders(fresh, reminderDay(t, "2026-12-01"), nil, DefaultReminderWindow); len(got) != 0 {
		t.Fatalf("hire date itself reminded: %+v", got)
	}
	// No hire date: skipped.
	if got := DueReminders(Employee{ID: "E3"}, reminderDay(t, "2026-12-01"), nil, DefaultReminderWindow); got != nil {
		t.Fatalf("no hire date: %+v", got)
	}
	// Due early January, seen in December of the year before.
	january := DueReminders(Employee{ID: "E4", HireDate: "2020-01-05"}, reminderDay(t, "2026-12-18"), nil, DefaultReminderWindow)
	if len(january) == 0 || january[0].DueDate != "2027-01-05" || january[0].Year != 2027 {
		t.Fatalf("next-year occurrence: %+v", january)
	}
}

func TestDueRemindersLeapDayHire(t *testing.T) {
	employee := Employee{ID: "E1", HireDate: "2024-02-29"}
	got := DueReminders(employee, reminderDay(t, "2027-02-01"), nil, DefaultReminderWindow)
	if len(got) == 0 || got[0].DueDate != "2027-02-28" {
		t.Fatalf("29 Feb hire in a common year: %+v", got)
	}
	got = DueReminders(employee, reminderDay(t, "2028-02-01"), nil, DefaultReminderWindow)
	if len(got) == 0 || got[0].DueDate != "2028-02-29" {
		t.Fatalf("29 Feb hire in a leap year: %+v", got)
	}
	// Same day SeniorityYears completes the year.
	if SeniorityYears("2024-02-29", "2027-02-28") != 3 {
		t.Fatal("seniority and anniversary disagree")
	}
}

func TestDueRemindersSeniorityThresholds(t *testing.T) {
	steps := map[int][2]int{2: {0, 500}, 5: {500, 1000}, 12: {1000, 1500}, 20: {1500, 2000}, 25: {2000, 2500}}
	for years := 1; years <= 30; years++ {
		employee := Employee{ID: "E", HireDate: time.Date(2026-years, 6, 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")}
		got := remindersByKind(DueReminders(employee, reminderDay(t, "2026-05-20"), nil, DefaultReminderWindow))
		step, isStep := steps[years]
		reminder, shown := got[ReminderSeniorityStep]
		if shown != isStep {
			t.Fatalf("%d years: step shown=%v", years, shown)
		}
		if isStep && (reminder.Years != years || reminder.PrevRateBP != step[0] || reminder.RateBP != step[1]) {
			t.Fatalf("%d years: %+v", years, reminder)
		}
	}
}

func TestDueRemindersMedicalVisit(t *testing.T) {
	// With a last visit: due 12 months later, whatever the hire anniversary.
	employee := Employee{ID: "E1", HireDate: "2020-03-15", LastMedicalVisit: "2026-01-10"}
	got := remindersByKind(DueReminders(employee, reminderDay(t, "2026-12-18"), nil, DefaultReminderWindow))
	if got[ReminderMedicalVisit].DueDate != "2027-01-10" {
		t.Fatalf("medical due: %+v", got)
	}
	// Not on the hire anniversary when a visit is recorded.
	got = remindersByKind(DueReminders(employee, reminderDay(t, "2026-03-01"), nil, DefaultReminderWindow))
	if _, ok := got[ReminderMedicalVisit]; ok {
		t.Fatalf("medical shown on the hire anniversary despite a last visit: %+v", got)
	}
	// A recorded visit long overdue stays listed (no grace limit).
	old := Employee{ID: "E2", HireDate: "2020-03-15", LastMedicalVisit: "2023-04-01"}
	got = remindersByKind(DueReminders(old, reminderDay(t, "2026-12-18"), nil, DefaultReminderWindow))
	if got[ReminderMedicalVisit].DueDate != "2024-04-01" || got[ReminderMedicalVisit].DaysLeft >= 0 {
		t.Fatalf("overdue visit: %+v", got)
	}
	// Without a last visit (or unreadable): due on the hire anniversary.
	for _, visit := range []string{"", "10/01/2026"} {
		none := Employee{ID: "E3", HireDate: "2020-12-30", LastMedicalVisit: visit}
		got = remindersByKind(DueReminders(none, reminderDay(t, "2026-12-18"), nil, DefaultReminderWindow))
		if got[ReminderMedicalVisit].DueDate != "2026-12-30" {
			t.Fatalf("visit %q: %+v", visit, got)
		}
	}
}

func TestDueRemindersExitDate(t *testing.T) {
	today := reminderDay(t, "2026-12-18")
	employee := Employee{ID: "E1", HireDate: "2020-12-30", ExitDate: "2026-12-29"}
	if got := DueReminders(employee, today, nil, DefaultReminderWindow); len(got) != 0 {
		t.Fatalf("leaves before the due date: %+v", got)
	}
	employee.ExitDate = "2026-12-30"
	if got := DueReminders(employee, today, nil, DefaultReminderWindow); len(got) == 0 {
		t.Fatal("still employed on the due date: no reminder")
	}
	gone := Employee{ID: "E2", HireDate: "2020-12-01", ExitDate: "2026-12-10"}
	if got := DueReminders(gone, today, nil, DefaultReminderWindow); len(got) != 0 {
		t.Fatalf("already gone: %+v", got)
	}
}

func TestDueRemindersMarks(t *testing.T) {
	employee := Employee{ID: "E1", HireDate: "2020-12-30"}
	today := reminderDay(t, "2026-12-18")
	done := []ReminderMark{{EmployeeID: "E1", Kind: ReminderSalaryReview, Year: 2026, DueDate: "2026-12-30", DoneOn: "2026-12-18"}}
	got := remindersByKind(DueReminders(employee, today, done, DefaultReminderWindow))
	if _, ok := got[ReminderSalaryReview]; ok {
		t.Fatal("done reminder still listed")
	}
	if _, ok := got[ReminderAnnualReview]; !ok {
		t.Fatal("other kinds must stay")
	}
	// Done clears this year only: next year's occurrence comes back.
	next := remindersByKind(DueReminders(employee, reminderDay(t, "2027-12-01"), done, DefaultReminderWindow))
	if next[ReminderSalaryReview].DueDate != "2027-12-30" {
		t.Fatalf("next year: %+v", next)
	}
	// Snooze hides until the date, then the reminder is back.
	snoozed := []ReminderMark{{EmployeeID: "E1", Kind: ReminderAnnualReview, Year: 2026, DueDate: "2026-12-30", SnoozedUntil: "2027-01-17"}}
	if _, ok := remindersByKind(DueReminders(employee, today, snoozed, DefaultReminderWindow))[ReminderAnnualReview]; ok {
		t.Fatal("snoozed reminder listed")
	}
	back := remindersByKind(DueReminders(employee, reminderDay(t, "2027-01-17"), snoozed, DefaultReminderWindow))
	if back[ReminderAnnualReview].DueDate != "2026-12-30" {
		t.Fatalf("snooze over: %+v", back)
	}
	// Medical done early: the next due date falls in the same year and must
	// not be hidden by the mark of the previous occurrence.
	visit := Employee{ID: "E2", HireDate: "2020-03-15", LastMedicalVisit: "2026-12-15"}
	medical := []ReminderMark{{EmployeeID: "E2", Kind: ReminderMedicalVisit, Year: 2027, DueDate: "2027-01-10", DoneOn: "2026-12-15"}}
	later := remindersByKind(DueReminders(visit, reminderDay(t, "2027-11-20"), medical, DefaultReminderWindow))
	if later[ReminderMedicalVisit].DueDate != "2027-12-15" {
		t.Fatalf("medical after an early visit: %+v", later)
	}
}
