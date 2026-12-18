package main

import (
	"errors"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// QuinzaineLine is one employee's twice-monthly split for a period. FirstNet is
// the acompte (days 1..15) and SecondNet the solde (days 16..end); the two sum
// to MonthlyNet. The contribution columns are the monthly reconciliation that
// the solde carries. Active flags are false when the employee is absent for a
// half (hired after the 15th, or left before the 16th).
type QuinzaineLine struct {
	EmployeeID     string `json:"employeeId"`
	Name           string `json:"name"`
	SiteID         string `json:"siteId"`
	PaymentMethod  string `json:"paymentMethod"`
	FirstActive    bool   `json:"firstActive"`
	FirstIsAcompte bool   `json:"firstIsAcompte"`
	FirstNet       int64  `json:"firstNet"`
	SecondActive   bool   `json:"secondActive"`
	SecondNet      int64  `json:"secondNet"`
	MonthlyNet     int64  `json:"monthlyNet"`
	EmployeeCNSS   int64  `json:"employeeCnss"`
	EmployeeAMO    int64  `json:"employeeAmo"`
	IncomeTax      int64  `json:"incomeTax"`
	Gross          int64  `json:"gross"`
}

// PeriodQuinzaine is a pay month computed as two 15-day bulletins. Scheme is the
// employer's stored pay frequency so the UI can show this view only when the
// quinzaine switch is on; the figures are computed either way. Contributions and
// declarations stay monthly (FirstNetTotal + SecondNetTotal == MonthlyNetTotal).
type PeriodQuinzaine struct {
	Period          string               `json:"period"`
	SiteID          string               `json:"siteId"`
	Scheme          string               `json:"scheme"`
	EmployeeCount   int                  `json:"employeeCount"`
	FirstNetTotal   int64                `json:"firstNetTotal"`
	SecondNetTotal  int64                `json:"secondNetTotal"`
	MonthlyNetTotal int64                `json:"monthlyNetTotal"`
	GrossTotal      int64                `json:"grossTotal"`
	IncomeTaxTotal  int64                `json:"incomeTaxTotal"`
	RulesVersion    string               `json:"rulesVersion"`
	Lines           []QuinzaineLine      `json:"lines"`
	Issues          []PeriodPayrollIssue `json:"issues"`
}

// CalculateQuinzainePeriod computes a pay month as two 15-day bulletins (acompte
// + solde). It mirrors CalculatePeriod's selection and permissions; nothing is
// saved. See payroll.CalculateQuinzaine for the model and its limitations.
func (app *App) CalculateQuinzainePeriod(period, siteID string) (PeriodQuinzaine, error) {
	user, err := app.requireAnyModule(modulesPayrollCalc...)
	if err != nil {
		return PeriodQuinzaine{}, err
	}
	period = strings.TrimSpace(period)
	if err := app.store.RequirePeriod(app.ctx, period); err != nil {
		return PeriodQuinzaine{}, err
	}
	site := strings.ToUpper(strings.TrimSpace(siteID))
	if site == "ALL" {
		site = ""
	}
	if site != "" && !siteAllowed(user, site) {
		return PeriodQuinzaine{}, errSiteRestricted
	}
	scheme := payroll.SchemeMonthly
	if settings, err := app.store.GetCompanySettings(app.ctx); err == nil && payroll.SchemeIsQuinzaine(settings.PayFrequency) {
		scheme = payroll.SchemeQuinzaine
	}
	result := PeriodQuinzaine{Period: period, SiteID: site, Scheme: scheme, Lines: []QuinzaineLine{}, Issues: []PeriodPayrollIssue{}, RulesVersion: payroll.RulesVersion}

	// Same selection, validation and duplicate guards as the monthly view:
	// contributions are computed once per employee by CalculateBatch, then each
	// row is split into its two half-month bulletins (see payroll.SplitQuinzaine).
	valid := []payroll.Employee{}
	err = app.store.WalkPeriodEmployees(app.ctx, period, func(employee payroll.Employee) error {
		employeeSite := strings.ToUpper(strings.TrimSpace(employee.SiteID))
		if employeeSite == "" {
			employeeSite = "SITE-01"
		}
		if (site != "" && employeeSite != site) || !siteAllowed(user, employee.SiteID) {
			return nil
		}
		if issues := payroll.Validate(employee); len(issues) > 0 {
			for _, issue := range issues {
				result.Issues = append(result.Issues, PeriodPayrollIssue{EmployeeID: employee.ID, Field: issue.Field, Message: issue.Message})
			}
			return nil
		}
		valid = append(valid, employee)
		return nil
	})
	if err != nil {
		return PeriodQuinzaine{}, err
	}
	if len(valid) == 0 {
		if len(result.Issues) > 0 {
			return result, nil
		}
		return PeriodQuinzaine{}, errors.New("aucun salarié dans cette sélection")
	}
	batch, issues := payroll.CalculateBatch(valid)
	for _, issue := range issues {
		result.Issues = append(result.Issues, PeriodPayrollIssue{EmployeeID: issue.EmployeeID, Field: issue.Field, Message: issue.Message})
	}
	result.RulesVersion = batch.RulesVersion
	for _, row := range batch.Rows {
		split := payroll.SplitQuinzaine(row)
		e := row.Employee
		result.Lines = append(result.Lines, QuinzaineLine{
			EmployeeID: e.ID, Name: strings.TrimSpace(e.FirstName + " " + e.LastName), SiteID: e.SiteID, PaymentMethod: e.PaymentMethod,
			FirstActive: split.First.Active, FirstIsAcompte: split.First.IsAcompte, FirstNet: split.First.NetPayCentimes,
			SecondActive: split.Second.Active, SecondNet: split.Second.NetPayCentimes, MonthlyNet: row.NetPay,
			EmployeeCNSS: row.EmployeeCNSS, EmployeeAMO: row.EmployeeAMO, IncomeTax: row.IncomeTax,
			Gross: row.TaxableGross + row.ExemptGains,
		})
		result.EmployeeCount++
		result.FirstNetTotal += split.First.NetPayCentimes
		result.SecondNetTotal += split.Second.NetPayCentimes
		result.MonthlyNetTotal += row.NetPay
		result.GrossTotal += row.TaxableGross + row.ExemptGains
		result.IncomeTaxTotal += row.IncomeTax
	}
	return result, nil
}
