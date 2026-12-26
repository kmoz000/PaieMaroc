package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// EmployeeNavette is one employee's navette month for the Fiche collaborateur
// « Journal »: the row the navette grid shows for him (his own site's cells),
// the pay month's status and, when he is on that month, the days it holds
// (what ApplyNavetteToPeriod writes). No amounts.
type EmployeeNavette struct {
	Row NavetteRow `json:"row"`
	// PeriodStatus is "" (no pay month), PeriodDraft or PeriodClosed.
	PeriodStatus string `json:"periodStatus"`
	// PayrollRead: the pay month exists and its days were read (payroll module).
	PayrollRead bool `json:"payrollRead"`
	// InPeriod: the employee has a payslip row in that pay month.
	InPeriod bool `json:"inPeriod"`
	// PayrollHalves: the month's days worked in half-days (days × 2 + half day).
	PayrollHalves int  `json:"payrollHalves"`
	HourlyPaid    bool `json:"hourlyPaid"`
	// HoursHundredths: the normal hours paid to an hourly employee × 100
	// (payroll.Employee.HoursHundredths on the month's row).
	HoursHundredths int64 `json:"hoursHundredths"`
	// HoursTyped: the hours were typed on the month (not derived from the days).
	HoursTyped bool `json:"hoursTyped"`
}

// ErrNavetteEmployeeNotFound: no employee with that ID.
var ErrNavetteEmployeeNotFound = errors.New("salarié introuvable")

// GetEmployeeNavette reads one employee's navette month without listing the
// whole site (ListNavette). withPayroll adds the pay month's days and hours.
func (store *Store) GetEmployeeNavette(ctx context.Context, employeeID, month string, withPayroll bool) (EmployeeNavette, error) {
	month, _, err := navetteMonth(month)
	if err != nil {
		return EmployeeNavette{}, err
	}
	employeeID = strings.TrimSpace(employeeID)
	var name, site, profileJSON string
	err = store.q().QueryRowContext(ctx, `SELECT TRIM(first_name || ' ' || last_name), site_id, profile_json FROM employees WHERE id = ?`, employeeID).
		Scan(&name, &site, &profileJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return EmployeeNavette{}, ErrNavetteEmployeeNotFound
	}
	if err != nil {
		return EmployeeNavette{}, fmt.Errorf("lecture salarié navette: %w", err)
	}
	var profile struct {
		RestDay   string `json:"restDay"`
		DailyPaid bool   `json:"dailyPaid"`
	}
	_ = decodeJSONString(profileJSON, &profile)
	row := NavetteRow{EmployeeID: employeeID, EmployeeName: name, SiteID: site, RestDay: normalizeRestDay(profile.RestDay),
		DailyPaid: profile.DailyPaid, Days: map[int]string{}}

	// Same cells as the site's navette: the ones stored under his own site.
	rows, err := store.q().QueryContext(ctx, `SELECT day, code FROM navette_entries WHERE month = ? AND employee_id = ? AND site_id = ?`, month, employeeID, site)
	if err != nil {
		return EmployeeNavette{}, fmt.Errorf("lecture codes navette: %w", err)
	}
	for rows.Next() {
		var day int
		var code string
		if err := rows.Scan(&day, &code); err != nil {
			_ = rows.Close()
			return EmployeeNavette{}, err
		}
		if code != "" {
			row.Days[day] = code
		}
	}
	if err := rows.Close(); err != nil {
		return EmployeeNavette{}, err
	}
	if err := rows.Err(); err != nil {
		return EmployeeNavette{}, err
	}
	row.NavetteCounts = SummarizeNavetteDaysFor(row.Days, row.DailyPaid)
	result := EmployeeNavette{Row: row}

	err = store.q().QueryRowContext(ctx, `SELECT status FROM payroll_periods WHERE period = ?`, month).Scan(&result.PeriodStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return result, nil
	}
	if err != nil {
		return EmployeeNavette{}, fmt.Errorf("lecture période: %w", err)
	}
	if !withPayroll {
		return result, nil
	}
	result.PayrollRead = true
	var held int
	if err := store.q().QueryRowContext(ctx, `SELECT COUNT(*) FROM payroll_entries WHERE period = ? AND employee_id = ?`, month, employeeID).Scan(&held); err != nil {
		return EmployeeNavette{}, fmt.Errorf("lecture du bulletin: %w", err)
	}
	if held == 0 {
		return result, nil
	}
	employee, err := store.GetPeriodEmployee(ctx, month, employeeID)
	if err != nil {
		return EmployeeNavette{}, err
	}
	result.InPeriod = true
	result.PayrollHalves = employee.DaysWorkedHalves()
	result.HourlyPaid = employee.HourlyPaid
	if employee.HourlyPaid {
		result.HoursHundredths = employee.HoursHundredths()
		result.HoursTyped = employee.HoursWorked > 0
	}
	return result, nil
}
