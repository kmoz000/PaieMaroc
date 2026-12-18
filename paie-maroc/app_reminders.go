package main

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
)

// Annual reminders (« Rappels annuels »): salary review, seniority step,
// annual interview and medical visit, computed per collaborateur
// (payroll.DueReminders); « Fait » and « Reporter » are stored marks, synced
// (reminder_mark.save) and backed up.

// AnnualReminder is one reminder with the employee it concerns.
type AnnualReminder struct {
	EmployeeID   string `json:"employeeId"`
	FirstName    string `json:"firstName"`
	LastName     string `json:"lastName"`
	SiteID       string `json:"siteId"`
	Kind         string `json:"kind"`
	Year         int    `json:"year"`
	DueDate      string `json:"dueDate"`
	DaysLeft     int    `json:"daysLeft"`
	Years        int    `json:"years,omitempty"`
	RateBP       int    `json:"rateBp,omitempty"`
	PrevRateBP   int    `json:"prevRateBp,omitempty"`
	SnoozedUntil string `json:"snoozedUntil,omitempty"`
}

// AnnualReminderList is the reminders due on Today, soonest first.
type AnnualReminderList struct {
	Today string           `json:"today"`
	Items []AnnualReminder `json:"items"`
}

// reminderToday is the local calendar day (tests override it).
var reminderToday = func() time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

// ListAnnualReminders lists the yearly reminders of the active collaborateurs
// shown today (30 days before the due date), for one site or all ("" / "ALL").
func (app *App) ListAnnualReminders(siteID string) (AnnualReminderList, error) {
	user, err := app.requireAuthenticated()
	if err != nil {
		return AnnualReminderList{}, err
	}
	today := reminderToday()
	result := AnnualReminderList{Today: today.Format("2006-01-02"), Items: []AnnualReminder{}}
	if !hasAnyModule(user, modulesEmployeeData) {
		return result, nil
	}
	siteID = strings.TrimSpace(siteID)
	if siteID == "ALL" {
		siteID = ""
	}
	if siteID != "" {
		if err := requireSiteScope(user, siteID); err != nil {
			return AnnualReminderList{}, err
		}
	}
	allowed := func(site string) bool {
		if siteID != "" && normalizedSiteID(site) != normalizedSiteID(siteID) {
			return false
		}
		return siteAllowed(user, site)
	}
	employees, err := app.store.ReminderEmployees(app.ctx, allowed)
	if err != nil {
		return AnnualReminderList{}, err
	}
	// Every mark: an overdue medical visit can be several years old.
	marks, err := app.store.ListReminderMarks(app.ctx, 0)
	if err != nil {
		return AnnualReminderList{}, err
	}
	byEmployee := map[string][]payroll.ReminderMark{}
	for _, mark := range marks {
		byEmployee[mark.EmployeeID] = append(byEmployee[mark.EmployeeID], mark)
	}
	for _, employee := range employees {
		for _, reminder := range payroll.DueReminders(employee, today, byEmployee[employee.ID], payroll.DefaultReminderWindow) {
			result.Items = append(result.Items, AnnualReminder{
				EmployeeID: employee.ID, FirstName: employee.FirstName, LastName: employee.LastName, SiteID: employee.SiteID,
				Kind: reminder.Kind, Year: reminder.Year, DueDate: reminder.DueDate, DaysLeft: reminder.DaysLeft,
				Years: reminder.Years, RateBP: reminder.RateBP, PrevRateBP: reminder.PrevRateBP, SnoozedUntil: reminder.SnoozedUntil,
			})
		}
	}
	slices.SortStableFunc(result.Items, func(a, b AnnualReminder) int {
		if a.DueDate != b.DueDate {
			return strings.Compare(a.DueDate, b.DueDate)
		}
		if a.EmployeeID != b.EmployeeID {
			return strings.Compare(a.EmployeeID, b.EmployeeID)
		}
		return slices.Index(payroll.ReminderKinds, a.Kind) - slices.Index(payroll.ReminderKinds, b.Kind)
	})
	return result, nil
}

// MarkAnnualReminderDone records « Fait » today for one occurrence; for the
// medical visit it also sets « Dernière visite médicale » to today.
func (app *App) MarkAnnualReminderDone(employeeID, kind string, year int, dueDate string) error {
	return app.saveReminderMark(employeeID, kind, year, dueDate, true)
}

// SnoozeAnnualReminder hides one occurrence for 30 days (« Reporter »).
func (app *App) SnoozeAnnualReminder(employeeID, kind string, year int, dueDate string) error {
	return app.saveReminderMark(employeeID, kind, year, dueDate, false)
}

func (app *App) saveReminderMark(employeeID, kind string, year int, dueDate string, done bool) error {
	user, err := app.requireAnyModule(modulesEmployeeEdit...)
	if err != nil {
		return err
	}
	employee, err := app.store.GetEmployee(app.ctx, strings.TrimSpace(employeeID))
	if err != nil {
		return errors.New("salarié introuvable")
	}
	if !siteAllowed(user, employee.SiteID) {
		return errSiteRestricted
	}
	if err := app.relayAllow(relaysync.KindReminderMarkSave, employee.SiteID); err != nil {
		return err
	}
	today := reminderToday().Format("2006-01-02")
	mark := payroll.ReminderMark{EmployeeID: employee.ID, Kind: kind, Year: year, DueDate: dueDate}
	if done {
		mark.DoneOn = today
	} else {
		mark.SnoozedUntil = reminderToday().AddDate(0, 0, payroll.ReminderSnoozeDays).Format("2006-01-02")
		// A snooze keeps an earlier « Fait » of the same occurrence, if any.
		if previous, err := app.store.GetReminderMark(app.ctx, employee.ID, kind, year); err == nil && previous.DueDate == dueDate {
			mark.DoneOn = previous.DoneOn
		} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	if done && kind == payroll.ReminderMedicalVisit {
		// The fiche first: a failed save leaves the reminder open.
		if err := app.relayAllow(relaysync.KindEmployeeSave, employee.SiteID); err != nil {
			return err
		}
		if err := app.store.SetLastMedicalVisit(app.actorContext(user), employee.ID, today); err != nil {
			return err
		}
		if fresh, err := app.store.GetEmployee(app.ctx, employee.ID); err == nil {
			employee = fresh
		}
		app.relayEmit(relaysync.KindEmployeeSave, employee.SiteID, employee)
	}
	stored, err := app.store.SaveReminderMark(app.ctx, mark)
	if err != nil {
		return err
	}
	app.relayEmit(relaysync.KindReminderMarkSave, employee.SiteID, stored)
	return nil
}

// relayReminderMarkChanges republishes the recent marks (group seed), each
// with its stored updatedAt, on its employee's site.
func (app *App) relayReminderMarkChanges() ([]relaysync.Change, error) {
	marks, err := app.store.ListReminderMarks(app.ctx, 0)
	if err != nil {
		return nil, err
	}
	employees, err := app.store.ReminderEmployees(app.ctx, nil)
	if err != nil {
		return nil, err
	}
	siteOf := make(map[string]string, len(employees))
	for _, employee := range employees {
		siteOf[employee.ID] = normalizedSiteID(employee.SiteID)
	}
	var changes []relaysync.Change
	for _, mark := range marks {
		site, ok := siteOf[mark.EmployeeID]
		if !ok {
			continue // employee gone (or no hire date): the mark stays local
		}
		change, err := relaysync.ReminderMarkChange(mark, relaySite(site))
		if err != nil {
			return nil, err
		}
		changes = append(changes, change)
	}
	return changes, nil
}
