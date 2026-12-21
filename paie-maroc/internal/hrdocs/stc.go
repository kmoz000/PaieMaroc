// Package hrdocs computes end-of-contract amounts and renders the printable HR
// documents a Moroccan employer issues (attestations, certificat, solde de tout compte).
package hrdocs

import (
	"errors"
	"math"
	"strings"
	"time"
)

// Exit reasons.
const (
	ReasonResignation = "demission"
	ReasonDismissal   = "licenciement"
	ReasonEndOfCDD    = "fin_cdd"
	ReasonAgreement   = "rupture_conventionnelle"
	ReasonRetirement  = "retraite"
)

// STCInput describes an employee leaving the company.
type STCInput struct {
	HireDate             string  `json:"hireDate"`
	ExitDate             string  `json:"exitDate"`
	Reason               string  `json:"reason"`
	MonthlyGrossCentimes int64   `json:"monthlyGrossCentimes"` // average monthly gross of the last 52 weeks
	DaysWorkedLastMonth  int     `json:"daysWorkedLastMonth"`
	RemainingLeaveDays   float64 `json:"remainingLeaveDays"`
	NoticeDaysPaid       int     `json:"noticeDaysPaid"` // préavis non effectué payé par l'employeur
	OtherCentimes        int64   `json:"otherCentimes"`  // primes dues, 13e mois prorata…
	AdvancesCentimes     int64   `json:"advancesCentimes"`
}

// STCResult details the solde de tout compte.
type STCResult struct {
	SeniorityYears     int     `json:"seniorityYears"`
	SeniorityMonths    int     `json:"seniorityMonths"`
	DailyRate          int64   `json:"dailyRate"`
	HourlyRate         int64   `json:"hourlyRate"`
	LastSalary         int64   `json:"lastSalary"`
	LeaveIndemnity     int64   `json:"leaveIndemnity"`
	NoticeIndemnity    int64   `json:"noticeIndemnity"`
	SeveranceHours     float64 `json:"severanceHours"`
	SeveranceIndemnity int64   `json:"severanceIndemnity"`
	Other              int64   `json:"other"`
	Advances           int64   `json:"advances"`
	Total              int64   `json:"total"`
}

func roundDiv(value, divisor int64) int64 {
	if value < 0 {
		return -roundDiv(-value, divisor)
	}
	return (value + divisor/2) / divisor
}

// severanceHours returns the Code du travail art. 53 hours per year of service:
// 96 h (years 1-5), 144 h (6-10), 192 h (11-15), 240 h (beyond 15). Fractions of a
// year are counted pro rata by month.
func severanceHours(totalMonths int) float64 {
	hours := 0.0
	months := totalMonths
	for _, tier := range SeveranceTiers {
		if months <= 0 {
			break
		}
		used := months
		if tier.Months > 0 {
			used = min(months, tier.Months)
		}
		hours += float64(used) / 12 * float64(tier.HoursPerYear)
		months -= used
	}
	return hours
}

// SeveranceTier is a band of service years and its hours of salary per year
// (Code du travail art. 53). Months == 0 marks the last, open band.
type SeveranceTier struct {
	Months       int `json:"months"`
	HoursPerYear int `json:"hoursPerYear"`
}

// SeveranceTiers: 96 h (years 1-5), 144 h (6-10), 192 h (11-15), 240 h beyond.
var SeveranceTiers = []SeveranceTier{{60, 96}, {60, 144}, {60, 192}, {0, 240}}

// SeveranceMinMonths is the service required before severance is due (art. 52).
const SeveranceMinMonths = 6

func monthsBetween(from, to time.Time) int {
	months := (to.Year()-from.Year())*12 + int(to.Month()) - int(from.Month())
	if to.Day() < from.Day() {
		months--
	}
	return max(0, months)
}

// ComputeSTC computes the solde de tout compte. Severance applies to dismissals
// (excluding faute grave, decided by the user) after 6 months of service (art. 52-53).
func ComputeSTC(input STCInput) (STCResult, error) {
	hire, err := time.Parse("2006-01-02", strings.TrimSpace(input.HireDate))
	if err != nil {
		return STCResult{}, errors.New("date d'embauche invalide (AAAA-MM-JJ)")
	}
	exit, err := time.Parse("2006-01-02", strings.TrimSpace(input.ExitDate))
	if err != nil {
		return STCResult{}, errors.New("date de sortie invalide (AAAA-MM-JJ)")
	}
	if exit.Before(hire) {
		return STCResult{}, errors.New("la date de sortie précède la date d'embauche")
	}
	if input.MonthlyGrossCentimes <= 0 {
		return STCResult{}, errors.New("le salaire mensuel de référence est obligatoire")
	}
	if input.RemainingLeaveDays < 0 || input.NoticeDaysPaid < 0 || input.DaysWorkedLastMonth < 0 || input.DaysWorkedLastMonth > 26 {
		return STCResult{}, errors.New("jours de congé, préavis ou jours travaillés invalides")
	}
	months := monthsBetween(hire, exit)
	result := STCResult{
		SeniorityYears:  months / 12,
		SeniorityMonths: months % 12,
		DailyRate:       roundDiv(input.MonthlyGrossCentimes, 26),
		HourlyRate:      roundDiv(input.MonthlyGrossCentimes, 191),
		Other:           input.OtherCentimes,
		Advances:        input.AdvancesCentimes,
	}
	result.LastSalary = roundDiv(input.MonthlyGrossCentimes*int64(input.DaysWorkedLastMonth), 26)
	// Fractions of days/hours are rounded to the hundredth, not truncated
	// (0.29 × 100 is 28.999… in floating point).
	result.LeaveIndemnity = roundDiv(input.MonthlyGrossCentimes*int64(math.Round(input.RemainingLeaveDays*100)), 26*100)
	result.NoticeIndemnity = roundDiv(input.MonthlyGrossCentimes*int64(input.NoticeDaysPaid), 26)
	if (input.Reason == ReasonDismissal || input.Reason == ReasonAgreement) && months >= SeveranceMinMonths {
		result.SeveranceHours = severanceHours(months)
		result.SeveranceIndemnity = roundDiv(input.MonthlyGrossCentimes*int64(math.Round(result.SeveranceHours*100)), 191*100)
	}
	result.Total = result.LastSalary + result.LeaveIndemnity + result.NoticeIndemnity +
		result.SeveranceIndemnity + result.Other - result.Advances
	return result, nil
}
