package main

import (
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// List, « Fait » (medical: also the last visit on the fiche) and « Reporter ».
func TestAnnualRemindersListDoneAndSnooze(t *testing.T) {
	app := newTalentTestApp(t)
	previous := reminderToday
	reminderToday = func() time.Time { return time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { reminderToday = previous })
	if err := app.store.Upsert(app.ctx, payroll.Employee{ID: "EMP-0200", FirstName: "Salma", LastName: "Tazi", CIN: "AB200456",
		DaysWorked: 26, GrossCentimes: 800_000, HireDate: "2021-12-30"}); err != nil {
		t.Fatal(err)
	}
	kinds := func() map[string]AnnualReminder {
		t.Helper()
		list, err := app.ListAnnualReminders("ALL")
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]AnnualReminder{}
		for _, item := range list.Items {
			out[item.Kind] = item
		}
		return out
	}
	got := kinds()
	if len(got) != 4 || got[payroll.ReminderSeniorityStep].RateBP != 1000 || got[payroll.ReminderMedicalVisit].DueDate != "2026-12-30" ||
		got[payroll.ReminderSalaryReview].FirstName != "Salma" {
		t.Fatalf("reminders: %+v", got)
	}

	medical := got[payroll.ReminderMedicalVisit]
	if err := app.MarkAnnualReminderDone(medical.EmployeeID, medical.Kind, medical.Year, medical.DueDate); err != nil {
		t.Fatal(err)
	}
	if employee, err := app.store.GetEmployee(app.ctx, "EMP-0200"); err != nil || employee.LastMedicalVisit != "2026-12-18" {
		t.Fatalf("last medical visit not set: %+v %v", employee.LastMedicalVisit, err)
	}
	// Journaled like a fiche save (field history).
	rows, err := app.store.EmployeeTimeline(app.ctx, "EMP-0200", []string{store.TimelineChange}, nil, 20)
	journaled := false
	for _, row := range rows {
		journaled = journaled || strings.Contains(row.A, `"field":"lastMedicalVisit","before":"","after":"2026-12-18"`)
	}
	if err != nil || !journaled {
		t.Fatalf("history: %+v %v", rows, err)
	}
	salary := got[payroll.ReminderSalaryReview]
	if err := app.SnoozeAnnualReminder(salary.EmployeeID, salary.Kind, salary.Year, salary.DueDate); err != nil {
		t.Fatal(err)
	}
	after := kinds()
	if _, ok := after[payroll.ReminderMedicalVisit]; ok {
		t.Fatalf("medical visit still due: %+v", after)
	}
	if _, ok := after[payroll.ReminderSalaryReview]; ok {
		t.Fatalf("snoozed salary review listed: %+v", after)
	}
	if len(after) != 2 {
		t.Fatalf("other reminders lost: %+v", after)
	}
	if mark, err := app.store.GetReminderMark(app.ctx, "EMP-0200", payroll.ReminderSalaryReview, 2026); err != nil || mark.SnoozedUntil != "2027-01-17" {
		t.Fatalf("snooze mark: %+v %v", mark, err)
	}
	if err := app.MarkAnnualReminderDone("EMP-0200", "unknown", 2026, ""); err == nil {
		t.Fatal("unknown kind accepted")
	}
}

// An overdue medical visit years old (no grace limit) can still be snoozed.
func TestAnnualRemindersOldMedicalVisitSnooze(t *testing.T) {
	app := newTalentTestApp(t)
	previous := reminderToday
	reminderToday = func() time.Time { return time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { reminderToday = previous })
	if err := app.store.Upsert(app.ctx, payroll.Employee{ID: "EMP-0300", FirstName: "Omar", LastName: "Alami", CIN: "AB300456",
		DaysWorked: 26, GrossCentimes: 800_000, HireDate: "2019-06-01", LastMedicalVisit: "2022-05-01"}); err != nil {
		t.Fatal(err)
	}
	list, err := app.ListAnnualReminders("")
	if err != nil || len(list.Items) != 1 || list.Items[0].Kind != payroll.ReminderMedicalVisit || list.Items[0].Year != 2023 {
		t.Fatalf("old visit: %+v %v", list.Items, err)
	}
	item := list.Items[0]
	if err := app.SnoozeAnnualReminder(item.EmployeeID, item.Kind, item.Year, item.DueDate); err != nil {
		t.Fatal(err)
	}
	if list, err := app.ListAnnualReminders(""); err != nil || len(list.Items) != 0 {
		t.Fatalf("snoozed old visit still listed: %+v %v", list.Items, err)
	}
}
