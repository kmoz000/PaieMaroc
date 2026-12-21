package payroll

import (
	"strings"
	"time"
)

// Yearly reminders per collaborateur (« Rappels annuels »): salary review,
// seniority step (Code du travail art. 350, SeniorityTiers), annual interview
// and medical visit. DueReminders is pure: the caller passes the day, the
// employee and the stored « Fait » / « Reporter » marks.

// Reminder kinds.
const (
	ReminderSalaryReview  = "salary_review"
	ReminderSeniorityStep = "seniority_step"
	ReminderAnnualReview  = "annual_review"
	ReminderMedicalVisit  = "medical_visit"
)

// ReminderKinds lists every kind in display order.
var ReminderKinds = []string{ReminderSalaryReview, ReminderSeniorityStep, ReminderAnnualReview, ReminderMedicalVisit}

// ValidReminderKind reports whether kind is a known reminder kind.
func ValidReminderKind(kind string) bool {
	for _, known := range ReminderKinds {
		if kind == known {
			return true
		}
	}
	return false
}

// Default reminder window: shown ReminderLeadDays before the due date and
// kept ReminderGraceDays after it when not marked done.
const (
	ReminderLeadDays  = 30
	ReminderGraceDays = 60
	// ReminderSnoozeDays is the « Reporter » delay.
	ReminderSnoozeDays = 30
)

// ReminderMark is a stored « Fait » / « Reporter » for one occurrence
// (employee, kind, year of the due date). DueDate is the occurrence's due date
// when marked: a mark only applies while the computed due date is the same
// (a medical visit done early moves the next due date into the same year).
type ReminderMark struct {
	EmployeeID   string `json:"employeeId"`
	Kind         string `json:"kind"`
	Year         int    `json:"year"`
	DueDate      string `json:"dueDate"`
	DoneOn       string `json:"doneOn,omitempty"`
	SnoozedUntil string `json:"snoozedUntil,omitempty"`
	UpdatedAt    string `json:"updatedAt,omitempty"`
}

// Reminder is one due (or soon due) yearly reminder.
type Reminder struct {
	EmployeeID string `json:"employeeId"`
	Kind       string `json:"kind"`
	Year       int    `json:"year"`
	DueDate    string `json:"dueDate"`
	// DaysLeft is negative once the due date has passed.
	DaysLeft int `json:"daysLeft"`
	// Seniority step only: completed years at the due date and the rates.
	Years      int `json:"years,omitempty"`
	RateBP     int `json:"rateBp,omitempty"`
	PrevRateBP int `json:"prevRateBp,omitempty"`
	// SnoozedUntil is set when a snooze has expired (informational).
	SnoozedUntil string `json:"snoozedUntil,omitempty"`
}

// ReminderWindow bounds when a reminder is listed around its due date.
type ReminderWindow struct {
	LeadDays  int
	GraceDays int
}

// DefaultReminderWindow is 30 days before, 60 days after.
var DefaultReminderWindow = ReminderWindow{LeadDays: ReminderLeadDays, GraceDays: ReminderGraceDays}

// AnniversaryIn returns the hire anniversary in year (29 February falls on
// 28 February in common years, as SeniorityYears counts it).
func AnniversaryIn(hire time.Time, year int) time.Time {
	day := hire.Day()
	if hire.Month() == time.February && day == 29 && !isLeapYear(year) {
		day = 28
	}
	return time.Date(year, hire.Month(), day, 0, 0, 0, 0, time.UTC)
}

func parseDay(value string) (time.Time, bool) {
	day, err := time.Parse("2006-01-02", strings.TrimSpace(value))
	return day, err == nil
}

func dayOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// DueReminders returns the reminders of one employee listed on today: due
// within window.LeadDays, or past due by at most window.GraceDays, not marked
// done and not snoozed. A medical visit with a recorded last visit stays
// listed until it is done (no grace limit). Employees without a valid hire
// date, and those with an exit date before the due date (or already gone),
// get none.
func DueReminders(employee Employee, today time.Time, marks []ReminderMark, window ReminderWindow) []Reminder {
	hire, ok := parseDay(employee.HireDate)
	if !ok {
		return nil
	}
	today = dayOf(today)
	exit, hasExit := parseDay(employee.ExitDate)
	if hasExit && exit.Before(today) {
		return nil
	}
	var result []Reminder
	add := func(reminder Reminder, due time.Time, unbounded bool) {
		if hasExit && exit.Before(due) {
			return
		}
		days := int(due.Sub(today).Hours() / 24)
		if days > window.LeadDays || (!unbounded && -days > window.GraceDays) {
			return
		}
		reminder.EmployeeID = employee.ID
		reminder.Year = due.Year()
		reminder.DueDate = due.Format("2006-01-02")
		reminder.DaysLeft = days
		for _, mark := range marks {
			if mark.EmployeeID != employee.ID || mark.Kind != reminder.Kind || mark.Year != reminder.Year {
				continue
			}
			if mark.DueDate != "" && mark.DueDate != reminder.DueDate {
				continue // an older occurrence of the same year (medical visit moved)
			}
			if strings.TrimSpace(mark.DoneOn) != "" {
				return
			}
			if until, ok := parseDay(mark.SnoozedUntil); ok {
				if today.Before(until) {
					return
				}
				reminder.SnoozedUntil = mark.SnoozedUntil
			}
		}
		result = append(result, reminder)
	}
	// The anniversary occurrence in view: this year's, or next year's once
	// inside its lead window, or last year's while still within its grace.
	for _, year := range []int{today.Year() - 1, today.Year(), today.Year() + 1} {
		if year <= hire.Year() {
			continue
		}
		due := AnniversaryIn(hire, year)
		add(Reminder{Kind: ReminderSalaryReview}, due, false)
		years := year - hire.Year()
		// The step is valued with the rules in force on its due date.
		if rate, prev := SeniorityRateBasisPointsOn(due, years), SeniorityRateBasisPointsOn(due, years-1); rate > prev {
			add(Reminder{Kind: ReminderSeniorityStep, Years: years, RateBP: rate, PrevRateBP: prev}, due, false)
		}
		add(Reminder{Kind: ReminderAnnualReview}, due, false)
		if _, ok := parseDay(employee.LastMedicalVisit); !ok {
			add(Reminder{Kind: ReminderMedicalVisit}, due, false)
		}
	}
	if visit, ok := parseDay(employee.LastMedicalVisit); ok {
		add(Reminder{Kind: ReminderMedicalVisit}, AnniversaryIn(visit, visit.Year()+1), true)
	}
	return result
}
