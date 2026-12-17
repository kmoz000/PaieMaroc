package payroll

import (
	"strings"
	"time"
)

// Pay frequency schemes. The employer is paid once a calendar month by default
// (SchemeMonthly); SchemeQuinzaine is an opt-in switch that pays twice a month.
const (
	SchemeMonthly   = "monthly"
	SchemeQuinzaine = "quinzaine"
)

// QuinzaineSplitDay is the boundary between the two half-month periods: days
// 1..15 are the first quinzaine, days 16..end the second.
const QuinzaineSplitDay = 15

// AcompteNetShareBP is the share of the full-month net paid as the first-half
// advance (acompte) when both halves are worked: 50 % (5000 basis points).
// This is the PRODUCT decision flagged for review — see the package model note
// below. It is a flat, profile-stable fraction, NOT a pro rata of first-half
// attendance.
const AcompteNetShareBP = 5000

// Half identifies which period a bulletin covers.
type Half int

const (
	// FullMonth is the ordinary monthly bulletin (quinzaine scheme off).
	FullMonth Half = 0
	// FirstHalf covers days 1..15 (QuinzaineSplitDay).
	FirstHalf Half = 1
	// SecondHalf covers day 16..end of month.
	SecondHalf Half = 2
)

// HalfBulletin is what is actually paid for one half-month period.
//
// Active is false when the employee is not present for that half (hired after
// the 15th, or left before the 16th): no bulletin is produced for it.
//
// IsAcompte marks the first-half payment as a pure salary advance (acompte): it
// carries NO contributions and NO income tax — those are withheld once, on the
// monthly reconciliation that the second half (the "solde") reports. When only
// one half is active the whole month is paid there and IsAcompte is false (it
// is then an ordinary monthly bulletin).
type HalfBulletin struct {
	Half           Half  `json:"half"`
	Active         bool  `json:"active"`
	IsAcompte      bool  `json:"isAcompte"`
	NetPayCentimes int64 `json:"netPayCentimes"`
}

// QuinzaineSplit is the twice-monthly view of a single employee's month.
//
// MODEL (advance + monthly reconciliation — option (a)):
//
// Moroccan social contributions (CNSS, AMO) and income tax (IR) are legally
// computed on the WHOLE calendar month: the CNSS ceiling, the professional-
// expense cap, the net-taxable annualisation (×12) and the per-dependant family
// relief (÷12) are all month-scaled. Splitting the month into two independent
// 15-day runs would under-withhold IR and mis-apply the CNSS ceiling. So this
// engine NEVER computes a half-month in isolation. It computes the full month
// exactly once, with today's unchanged Calculate (so target-net, validation and
// every month rule apply identically), then:
//
//   - First half (days 1..15): an ACOMPTE — a cash advance of AcompteNetShareBP
//     of the full-month net, capped to [0, monthlyNet]. No contributions, no IR.
//   - Second half (days 16..end): the full monthly bulletin, carrying ALL the
//     contributions and IR, with its net reduced by the acompte already paid.
//
// Invariant: First.NetPayCentimes + Second.NetPayCentimes == Monthly.NetPay, to
// the centime, for every employee. CNSS/IR/Sage declarations stay monthly.
//
// LIMITATIONS (flagged for review):
//   - The acompte is a flat 50 % of net, not a pro rata of first-half days.
//   - The first half is DERIVED, not frozen: it is recomputed from the current
//     profile each time until the caller persists the paid amount.
//   - Bank/SIMT exports and payslips are untouched: they still emit the monthly
//     net unless/until the acompte is wired into them.
type QuinzaineSplit struct {
	Period  string       `json:"period"`
	Monthly Result       `json:"monthly"`
	First   HalfBulletin `json:"first"`
	Second  HalfBulletin `json:"second"`
}

// NormalizeScheme maps a stored value to its canonical form. Monthly is the
// canonical OFF value "" (empty), so turning the switch off leaves no trace in
// the settings blob and records saved before the switch existed stay monthly
// byte-for-byte. "quinzaine" normalizes to itself; any other non-empty value is
// only trimmed, so CompanySettings.Validate can reject it.
func NormalizeScheme(scheme string) string {
	switch strings.ToLower(strings.TrimSpace(scheme)) {
	case SchemeQuinzaine:
		return SchemeQuinzaine
	case "", SchemeMonthly:
		return ""
	default:
		return strings.TrimSpace(scheme)
	}
}

// SchemeIsQuinzaine reports whether a stored scheme means twice-monthly pay.
func SchemeIsQuinzaine(scheme string) bool {
	return strings.ToLower(strings.TrimSpace(scheme)) == SchemeQuinzaine
}

// activeHalves reports which half-months the employee is present for, based on
// a hire date or exit date that falls inside the pay month. Both halves are
// active by default (and whenever the period cannot be parsed).
func activeHalves(employee Employee) (first, second bool) {
	first, second = true, true
	month, err := time.Parse("2006-01", strings.TrimSpace(employee.Period))
	if err != nil {
		return first, second
	}
	year, mon := month.Year(), month.Month()
	if hire, err := time.Parse("2006-01-02", strings.TrimSpace(employee.HireDate)); err == nil {
		if hire.Year() == year && hire.Month() == mon && hire.Day() > QuinzaineSplitDay {
			first = false
		}
	}
	if exit, err := time.Parse("2006-01-02", strings.TrimSpace(employee.ExitDate)); err == nil {
		if exit.Year() == year && exit.Month() == mon && exit.Day() <= QuinzaineSplitDay {
			second = false
		}
	}
	if !first && !second {
		// Degenerate (hired after the 15th and gone before the 16th): pay once.
		second = true
	}
	return first, second
}

// CalculateQuinzaine computes the two half-month bulletins for an employee under
// the quinzaine scheme. It is only called when the switch is on; the monthly
// Calculate path is left byte-for-byte unchanged when the switch is off. See
// QuinzaineSplit for the model and its limitations.
func CalculateQuinzaine(employee Employee) (QuinzaineSplit, error) {
	monthly, err := Calculate(employee)
	if err != nil {
		return QuinzaineSplit{}, err
	}
	return SplitQuinzaine(monthly), nil
}

// SplitQuinzaine turns an already-computed monthly Result into its two
// half-month bulletins. It is pure (no validation, no recomputation): callers
// that already ran Calculate or CalculateBatch — and so already enforced the
// duplicate-matricule and duplicate-RIB guards — split the rows with this. The
// period, hire and exit dates are read from the Result's (normalized) employee.
func SplitQuinzaine(monthly Result) QuinzaineSplit {
	employee := monthly.Employee
	split := QuinzaineSplit{Period: strings.TrimSpace(employee.Period), Monthly: monthly}
	monthlyNet := monthly.NetPay
	first, second := activeHalves(employee)
	switch {
	case first && second:
		acompte := percentage(monthlyNet, AcompteNetShareBP)
		if acompte < 0 {
			acompte = 0
		}
		if acompte > monthlyNet {
			acompte = monthlyNet
		}
		split.First = HalfBulletin{Half: FirstHalf, Active: true, IsAcompte: true, NetPayCentimes: acompte}
		split.Second = HalfBulletin{Half: SecondHalf, Active: true, NetPayCentimes: monthlyNet - acompte}
	case first:
		// Left before the 16th: the whole month is paid in the first half.
		split.First = HalfBulletin{Half: FirstHalf, Active: true, NetPayCentimes: monthlyNet}
	default:
		// Hired after the 15th, or the ordinary solde: the whole month at H2.
		split.Second = HalfBulletin{Half: SecondHalf, Active: true, NetPayCentimes: monthlyNet}
	}
	return split
}
