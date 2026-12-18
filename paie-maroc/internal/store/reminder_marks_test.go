package store_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func reminderEmployee(t *testing.T, db *store.Store, employee payroll.Employee) {
	t.Helper()
	employee.FirstName, employee.LastName, employee.CIN = "Salma", "Tazi", "AB"+employee.ID[len(employee.ID)-3:]+"456"
	employee.DaysWorked, employee.GrossCentimes = 26, 800_000
	if err := db.Upsert(context.Background(), employee); err != nil {
		t.Fatal(err)
	}
}

// « Fait » persists and clears the occurrence until next year; « Reporter »
// hides it until the snooze date; the medical visit date lives on the fiche.
func TestReminderMarksPersistAndClearUntilNextYear(t *testing.T) {
	ctx := context.Background()
	db := openStore(t)
	reminderEmployee(t, db, payroll.Employee{ID: "EMP-101", HireDate: "2020-12-30", LastMedicalVisit: "2026-01-10", SiteID: "SITE-01"})
	reminderEmployee(t, db, payroll.Employee{ID: "EMP-102", HireDate: "", SiteID: "SITE-02"})

	employees, err := db.ReminderEmployees(ctx, nil)
	if err != nil || len(employees) != 1 || employees[0].ID != "EMP-101" || employees[0].LastMedicalVisit != "2026-01-10" {
		t.Fatalf("reminder employees: %+v %v", employees, err)
	}
	if only, _ := db.ReminderEmployees(ctx, func(site string) bool { return site == "SITE-02" }); len(only) != 0 {
		t.Fatalf("site filter: %+v", only)
	}

	today := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	due := func(at time.Time) map[string]payroll.Reminder {
		t.Helper()
		marks, err := db.ListReminderMarks(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]payroll.Reminder{}
		for _, reminder := range payroll.DueReminders(employees[0], at, marks, payroll.DefaultReminderWindow) {
			out[reminder.Kind] = reminder
		}
		return out
	}
	before := due(today)
	if _, ok := before[payroll.ReminderSalaryReview]; !ok {
		t.Fatalf("salary review not due: %+v", before)
	}

	stored, err := db.SaveReminderMark(ctx, payroll.ReminderMark{EmployeeID: "EMP-101", Kind: payroll.ReminderSalaryReview,
		Year: 2026, DueDate: "2026-12-30", DoneOn: "2026-12-18"})
	if err != nil || stored.DoneOn != "2026-12-18" || stored.UpdatedAt == "" {
		t.Fatalf("save done: %+v %v", stored, err)
	}
	if _, err := db.SaveReminderMark(ctx, payroll.ReminderMark{EmployeeID: "EMP-101", Kind: payroll.ReminderAnnualReview,
		Year: 2026, DueDate: "2026-12-30", SnoozedUntil: "2027-01-17"}); err != nil {
		t.Fatal(err)
	}
	after := due(today)
	if _, ok := after[payroll.ReminderSalaryReview]; ok {
		t.Fatal("done reminder still due")
	}
	if _, ok := after[payroll.ReminderAnnualReview]; ok {
		t.Fatal("snoozed reminder still due")
	}
	if _, ok := due(time.Date(2027, 1, 17, 0, 0, 0, 0, time.UTC))[payroll.ReminderAnnualReview]; !ok {
		t.Fatal("snooze did not end")
	}
	if next := due(time.Date(2027, 12, 1, 0, 0, 0, 0, time.UTC)); next[payroll.ReminderSalaryReview].DueDate != "2027-12-30" {
		t.Fatalf("next year not due again: %+v", next)
	}

	// Invalid marks are refused.
	for _, bad := range []payroll.ReminderMark{
		{EmployeeID: "", Kind: payroll.ReminderSalaryReview, Year: 2026},
		{EmployeeID: "EMP-101", Kind: "other", Year: 2026},
		{EmployeeID: "EMP-101", Kind: payroll.ReminderSalaryReview, Year: 2026, DoneOn: "18/12/2026"},
	} {
		if _, err := db.SaveReminderMark(ctx, bad); err == nil {
			t.Fatalf("invalid mark saved: %+v", bad)
		}
	}

	// Backed up and restored with the database.
	path := filepath.Join(t.TempDir(), "marks.paiebak")
	if err := db.Backup(ctx, path); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SaveReminderMark(ctx, payroll.ReminderMark{EmployeeID: "EMP-101", Kind: payroll.ReminderSalaryReview,
		Year: 2026, DueDate: "2026-12-30"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Restore(ctx, path); err != nil {
		t.Fatal(err)
	}
	if mark, err := db.GetReminderMark(ctx, "EMP-101", payroll.ReminderSalaryReview, 2026); err != nil || mark.DoneOn != "2026-12-18" {
		t.Fatalf("mark not restored: %+v %v", mark, err)
	}
}

// Remote marks: last writer wins on the origin UTC time (kept as is), then
// rank, then kid; a later local save wins over an older remote one.
func TestReminderMarkApplyLastWriterWins(t *testing.T) {
	ctx := context.Background()
	db := openStore(t)
	self := store.SyncWriter{Rank: 1, Kid: "kid-self"}
	apply := func(writer store.SyncWriter, done, at string) bool {
		t.Helper()
		changed, err := db.ApplyRemoteReminderMark(ctx, payroll.ReminderMark{EmployeeID: "EMP-1", Kind: payroll.ReminderMedicalVisit,
			Year: 2027, DueDate: "2027-01-10", DoneOn: done, UpdatedAt: at}, writer, self)
		if err != nil {
			t.Fatal(err)
		}
		return changed
	}
	main, clone, branch := store.SyncWriter{Rank: 0, Kid: "kid-main"}, store.SyncWriter{Rank: 1, Kid: "kid-b"}, store.SyncWriter{Rank: 2, Kid: "kid-a"}
	doneOn := func() string {
		t.Helper()
		mark, err := db.GetReminderMark(ctx, "EMP-1", payroll.ReminderMedicalVisit, 2027)
		if err != nil {
			t.Fatal(err)
		}
		return mark.DoneOn
	}
	if !apply(clone, "2026-12-18", "2026-12-18 10:00:05") {
		t.Fatal("first apply not stored")
	}
	if apply(main, "", "2026-12-18 10:00:04") || doneOn() != "2026-12-18" {
		t.Fatal("older write applied")
	}
	if apply(branch, "", "2026-12-18T11:00:05+01:00") || doneOn() != "2026-12-18" {
		t.Fatal("lower-rank tie applied")
	}
	if !apply(main, "2026-12-17", "2026-12-18 10:00:05") || doneOn() != "2026-12-17" {
		t.Fatal("main did not win the tie")
	}
	if mark, _ := db.GetReminderMark(ctx, "EMP-1", payroll.ReminderMedicalVisit, 2027); mark.UpdatedAt != "2026-12-18 10:00:05" {
		t.Fatalf("origin time re-stamped: %+v", mark)
	}
	if _, err := db.ApplyRemoteReminderMark(ctx, payroll.ReminderMark{EmployeeID: "EMP-1", Kind: payroll.ReminderMedicalVisit, Year: 2027},
		main, self); err == nil {
		t.Fatal("mark without origin time accepted")
	}
	// A local save (stamped now) beats the old remote write.
	if _, err := db.SaveReminderMark(ctx, payroll.ReminderMark{EmployeeID: "EMP-1", Kind: payroll.ReminderMedicalVisit,
		Year: 2027, DueDate: "2027-01-10", SnoozedUntil: "2027-01-17"}); err != nil {
		t.Fatal(err)
	}
	if apply(main, "2026-12-01", "2026-01-01 00:00:00") || doneOn() != "" {
		t.Fatal("older remote write beat a newer local save")
	}
}
