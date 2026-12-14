package payroll

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	// StandardMonthlyDays is the Moroccan reference month for daily proration (26 working days).
	StandardMonthlyDays = 26
	// StandardMonthlyHours is the legal monthly hour base (44 h × 52 / 12 ≈ 191 h).
	StandardMonthlyHours = 191
)

// Pay item kinds.
const (
	ItemGain      = "gain"
	ItemDeduction = "deduction"
)

// PayItem is a variable payroll line for one period (prime, indemnité, retenue…).
// Taxable gains enter both the CNSS/AMO base and the IR base; non-taxable gains are
// treated as exempt indemnities (transport, panier, représentation… within legal limits).
// Deductions are withheld from net pay after tax (prêt, retenue diverse…).
type PayItem struct {
	Code           string `json:"code"`
	Label          string `json:"label"`
	Kind           string `json:"kind"`
	AmountCentimes int64  `json:"amountCentimes"`
	Taxable        bool   `json:"taxable"`
}

// Itemized reports whether gross pay is built from base salary and rubrics
// instead of being typed directly as a single gross amount.
func (employee Employee) Itemized() bool {
	return employee.BaseSalaryCentimes > 0 || employee.TargetNetCentimes > 0
}

// solveTargetNet finds the smallest base salary whose full-month net pay (before
// advances and other deductions) reaches the contractual net, then computes the
// actual month with that base. Net is monotonic in base salary.
func solveTargetNet(employee Employee) (Result, error) {
	target := employee.TargetNetCentimes
	netBefore := func(r Result) int64 {
		return r.NetPay + r.Employee.AdvanceCentimes + r.OtherDeductions
	}
	// The contractual net is defined for a full month (26 days) without overtime;
	// absences and overtime then apply to the solved base like any salaried employee.
	try := func(base int64) (Result, error) {
		candidate := employee
		candidate.TargetNetCentimes = 0
		candidate.BaseSalaryCentimes = base
		candidate.DaysWorked = StandardMonthlyDays
		candidate.OvertimeHours25, candidate.OvertimeHours50, candidate.OvertimeHours100 = 0, 0, 0
		candidate.AdvanceCentimes = 0
		candidate.Items = nil
		for _, item := range employee.Items {
			if item.Kind != ItemDeduction {
				candidate.Items = append(candidate.Items, item)
			}
		}
		return calculate(candidate)
	}
	low, high := int64(1), max(target*4, int64(100))
	if r, err := try(high); err != nil || netBefore(r) < target {
		return Result{}, errors.New("net cible inatteignable")
	}
	if r, err := try(low); err == nil && netBefore(r) > target {
		return Result{}, errors.New("net cible inatteignable : les gains du mois dépassent déjà ce net")
	}
	for low < high {
		mid := low + (high-low)/2
		r, err := try(mid)
		if err == nil && netBefore(r) >= target {
			high = mid
		} else {
			low = mid + 1
		}
	}
	solved := employee
	solved.TargetNetCentimes = 0
	solved.BaseSalaryCentimes = low
	result, err := calculate(solved)
	if err != nil {
		return Result{}, err
	}
	result.Employee.TargetNetCentimes = target
	return result, nil
}

// Composition details how gross pay was built.
type Composition struct {
	BaseProrated    int64
	OvertimePay     int64
	SeniorityBonus  int64
	TaxableGains    int64
	ExemptGains     int64
	OtherDeductions int64
	Gross           int64
	Exempt          int64
}

// PeriodReferenceDate returns the last day of the employee's payroll period, or today.
func (employee Employee) PeriodReferenceDate() time.Time {
	if t, err := time.Parse("2006-01", strings.TrimSpace(employee.Period)); err == nil {
		return t.AddDate(0, 1, -1)
	}
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

func hundredths(hours float64) int64 {
	return int64(math.Round(hours * 100))
}

// compose builds gross pay from rubrics. For non-itemized employees it only
// collects pay items on top of the typed gross amount.
// ComposedGross returns the gross pay the engine computes for one month (typed
// gross plus pay items, or base salary, overtime, seniority and items), without
// validating the employee. ok is false for the net → brut mode, whose base
// salary is solved by Calculate: callers then use the gross stored at save.
func ComposedGross(employee Employee) (gross int64, ok bool) {
	if employee.TargetNetCentimes > 0 {
		return 0, false
	}
	refDate := employee.PeriodReferenceDate().Format("2006-01-02")
	rate := SeniorityRateBasisPoints(SeniorityYears(employee.HireDate, refDate))
	return compose(employee, rate).Gross, true
}

func compose(employee Employee, seniorityRateBP int) Composition {
	var c Composition
	for _, item := range employee.Items {
		switch item.Kind {
		case ItemDeduction:
			c.OtherDeductions += item.AmountCentimes
		default:
			if item.Taxable {
				c.TaxableGains += item.AmountCentimes
			} else {
				c.ExemptGains += item.AmountCentimes
			}
		}
	}
	if !employee.Itemized() {
		c.Gross = employee.GrossCentimes + c.TaxableGains + c.ExemptGains
		c.Exempt = employee.ExemptCentimes + c.ExemptGains
		return c
	}
	base := employee.BaseSalaryCentimes
	days := int64(min(max(employee.DaysWorked, 0), StandardMonthlyDays))
	c.BaseProrated = roundDiv(base*days, StandardMonthlyDays)
	// Overtime: hourly rate = base / 191 h, majorations 25 %, 50 %, 100 % (Code du travail art. 201).
	overtimeUnits := hundredths(employee.OvertimeHours25)*overtimeMultiplierPercent(OvertimeMajoration25BP) +
		hundredths(employee.OvertimeHours50)*overtimeMultiplierPercent(OvertimeMajoration50BP) +
		hundredths(employee.OvertimeHours100)*overtimeMultiplierPercent(OvertimeMajoration100BP)
	c.OvertimePay = roundDiv(base*overtimeUnits, StandardMonthlyHours*100*100)
	// Prime d'ancienneté (art. 350): rate applied to base salary and overtime.
	c.SeniorityBonus = percentage(c.BaseProrated+c.OvertimePay, int64(seniorityRateBP))
	c.Gross = c.BaseProrated + c.OvertimePay + c.SeniorityBonus + c.TaxableGains + c.ExemptGains + employee.ExemptCentimes
	c.Exempt = c.ExemptGains + employee.ExemptCentimes
	return c
}

// familyReliefPerDependantAnnual returns the annual IR reduction per dependant
// (CGI art. 74): 360 MAD before 2025, 500 MAD in 2025 (LF 60-24), 600 MAD from 2026 (LF 50-25).
func familyReliefPerDependantAnnual(year int) int64 {
	switch {
	case year <= 2024:
		return 36_000
	case year == 2025:
		return 50_000
	default:
		return 60_000
	}
}

func validateItems(employee Employee, add func(field, message string)) {
	for i, item := range employee.Items {
		field := fmt.Sprintf("items[%d]", i)
		if strings.TrimSpace(item.Label) == "" {
			add(field, "Chaque rubrique doit avoir un libellé.")
		}
		if item.Kind != ItemGain && item.Kind != ItemDeduction {
			add(field, "Le type de rubrique doit être « gain » ou « deduction ».")
		}
		if item.AmountCentimes <= 0 {
			add(field, "Le montant d'une rubrique doit être supérieur à zéro.")
		}
	}
	for field, hours := range map[string]float64{
		"overtimeHours25":  employee.OvertimeHours25,
		"overtimeHours50":  employee.OvertimeHours50,
		"overtimeHours100": employee.OvertimeHours100,
	} {
		if hours < 0 || hours > MaxOvertimeHours {
			add(field, "Les heures supplémentaires doivent être comprises entre 0 et 200.")
		}
	}
	if employee.TargetNetCentimes < 0 {
		add("targetNetCentimes", "Le net cible ne peut pas être négatif.")
	}
	if employee.BaseSalaryCentimes < 0 {
		add("baseSalaryCentimes", "Le salaire de base ne peut pas être négatif.")
	}
	if employee.MutuelleEmployeeCentimes < 0 || employee.MutuelleEmployerCentimes < 0 {
		add("mutuelle", "Les cotisations mutuelle ne peuvent pas être négatives.")
	}
}
