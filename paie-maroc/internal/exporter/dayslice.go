package exporter

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// A day slice (Request.StartDay / Request.EndDay) restricts a bank transfer
// file to part of the pay month, e.g. the 1st to the 15th. 0/0 means the whole
// month and leaves every format byte-for-byte unchanged; a slice covering the
// whole month is treated the same way.
//
// Each employee receives
//
//	net to pay × employment days in the slice / employment days in the month
//
// in calendar days, rounded half-up to the centime. Employment days respect a
// hire date and an exit date (inclusive) that fall inside the month. Employees
// with no employment day in the slice are left out.
//
// A partial transfer is an advance: nothing records it as paid, so a later
// whole-month export pays these days again.

// IsBankTransfer reports whether the format is a bank transfer file (the only
// formats that accept a day slice).
func IsBankTransfer(format Format) bool {
	return format == FormatSIMT500 || format == FormatISO20022
}

// hasDaySlice reports whether the request carries any slice value.
func (request Request) hasDaySlice() bool {
	return request.StartDay != 0 || request.EndDay != 0
}

// partialSlice reports whether the request exports less than the whole month.
// It assumes validateDaySlice passed.
func (request Request) partialSlice() bool {
	if !request.hasDaySlice() {
		return false
	}
	month, _ := time.Parse("2006-01", request.Period)
	return request.StartDay != 1 || request.EndDay != daysIn(month)
}

// ValidateDaySlice checks a slice against the pay month (AAAA-MM). 0/0 (whole
// month) is always valid; a slice is refused for non bank-transfer formats.
func ValidateDaySlice(format Format, period string, startDay, endDay int) error {
	if startDay == 0 && endDay == 0 {
		return nil
	}
	if !IsBankTransfer(format) {
		return errors.New("startDay: une partie du mois n'est possible que pour les virements SIMT 500 et ISO 20022 ; les autres exports restent mensuels")
	}
	month, err := time.Parse("2006-01", period)
	if err != nil {
		return errors.New("period: la période de paie doit respecter AAAA-MM")
	}
	last := daysIn(month)
	if startDay < 1 || startDay > last {
		return fmt.Errorf("startDay: le jour de début doit être compris entre 1 et %d (%s)", last, period)
	}
	if endDay < 1 || endDay > last {
		return fmt.Errorf("endDay: le jour de fin doit être compris entre 1 et %d (%s)", last, period)
	}
	if startDay > endDay {
		return fmt.Errorf("startDay: le jour de début (%d) est après le jour de fin (%d)", startDay, endDay)
	}
	return nil
}

func daysIn(month time.Time) int {
	return time.Date(month.Year(), month.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// employmentRange is the first and last day (inclusive) the employee is employed
// in the month; ok is false when the employee has no employment day in it.
// Empty or unreadable hire/exit dates do not bound the range.
func employmentRange(employee payroll.Employee, month time.Time) (first, last int, ok bool) {
	first, last = 1, daysIn(month)
	monthStart := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.UTC)
	monthEnd := time.Date(month.Year(), month.Month(), last, 0, 0, 0, 0, time.UTC)
	if hire, err := time.Parse("2006-01-02", strings.TrimSpace(employee.HireDate)); err == nil {
		if hire.After(monthEnd) {
			return 0, 0, false
		}
		if !hire.Before(monthStart) {
			first = hire.Day()
		}
	}
	if exit, err := time.Parse("2006-01-02", strings.TrimSpace(employee.ExitDate)); err == nil {
		if exit.Before(monthStart) {
			return 0, 0, false
		}
		if !exit.After(monthEnd) {
			last = exit.Day()
		}
	}
	if first > last {
		return 0, 0, false
	}
	return first, last, true
}

// SliceAmount prorates a monthly net to pay (centimes) to the slice, rounded
// half-up to the centime. included is false when the employee has no
// employment day in the slice (or none in the month).
func SliceAmount(net int64, employee payroll.Employee, month time.Time, startDay, endDay int) (amount int64, included bool) {
	first, last, ok := employmentRange(employee, month)
	if !ok {
		return 0, false
	}
	from, to := max(first, startDay), min(last, endDay)
	if from > to {
		return 0, false
	}
	sliceDays, monthDays := int64(to-from+1), int64(last-first+1)
	return roundHalfUp(net*sliceDays, monthDays), true
}

// roundHalfUp divides and rounds half away from zero.
func roundHalfUp(numerator, denominator int64) int64 {
	if numerator < 0 {
		return -roundHalfUp(-numerator, denominator)
	}
	return (2*numerator + denominator) / (2 * denominator)
}

// applyDaySlice replaces each row's net by its slice amount; employees outside
// the slice, and amounts that round to zero, are left out. The control total is
// recomputed. It always builds a fresh rows slice.
func applyDaySlice(request Request) (Request, error) {
	month, _ := time.Parse("2006-01", request.Period)
	rows := make([]payroll.Result, 0, len(request.Payroll.Rows))
	var total int64
	for _, row := range request.Payroll.Rows {
		amount, included := SliceAmount(row.NetPay, row.Employee, month, request.StartDay, request.EndDay)
		if !included || amount == 0 {
			continue
		}
		row.NetPay = amount
		rows = append(rows, row)
		total += amount
	}
	if len(rows) == 0 {
		return request, fmt.Errorf("startDay: aucun salarié payé par virement n'a de jour d'emploi du %02d au %02d %s", request.StartDay, request.EndDay, request.Period)
	}
	request.Payroll.Rows = rows
	request.Payroll.NetTotalCentimes = total
	return request, nil
}

// sliceTag returns the label suffix (" du 01 au 15") and the reference / file
// name suffix ("-J01A15") of a partial slice, or "" for the whole month.
func (request Request) sliceTag() (label, ref string) {
	if !request.partialSlice() {
		return "", ""
	}
	return fmt.Sprintf(" du %02d au %02d", request.StartDay, request.EndDay),
		fmt.Sprintf("-J%02dA%02d", request.StartDay, request.EndDay)
}
