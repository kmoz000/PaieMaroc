package main

import (
	"errors"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// PeriodPayrollLine is one employee's computed month (amounts in centimes).
type PeriodPayrollLine struct {
	EmployeeID    string `json:"employeeId"`
	Name          string `json:"name"`
	SiteID        string `json:"siteId"`
	PaymentMethod string `json:"paymentMethod"`
	DaysWorked    int    `json:"daysWorked"`
	Gross         int64  `json:"gross"`
	EmployeeCNSS  int64  `json:"employeeCnss"`
	EmployeeAMO   int64  `json:"employeeAmo"`
	IncomeTax     int64  `json:"incomeTax"`
	Advance       int64  `json:"advance"`
	NetPay        int64  `json:"netPay"`
	EmployerCost  int64  `json:"employerCost"`
}

// PeriodPayrollIssue is a field that blocks an employee's calculation.
type PeriodPayrollIssue struct {
	EmployeeID string `json:"employeeId"`
	Field      string `json:"field"`
	Message    string `json:"message"`
}

// PeriodPayroll is a pay month computed on the server.
type PeriodPayroll struct {
	Period               string               `json:"period"`
	SiteID               string               `json:"siteId"`
	EmployeeCount        int                  `json:"employeeCount"`
	GrossTotal           int64                `json:"grossTotal"`
	NetTotal             int64                `json:"netTotal"`
	EmployeeSocialTotal  int64                `json:"employeeSocialTotal"`
	IncomeTaxTotal       int64                `json:"incomeTaxTotal"`
	EmployerChargesTotal int64                `json:"employerChargesTotal"`
	EmployerCostTotal    int64                `json:"employerCostTotal"`
	TransferNetTotal     int64                `json:"transferNetTotal"`
	CashNetTotal         int64                `json:"cashNetTotal"`
	RulesVersion         string               `json:"rulesVersion"`
	Lines                []PeriodPayrollLine  `json:"lines"`
	Issues               []PeriodPayrollIssue `json:"issues"`
}

// CalculatePeriod computes a pay month on the server (siteID "" or "ALL" =
// every site the user may see): totals, one line per employee, and the
// issues that block some employees (those are left out of the totals).
// Nothing is saved. Amounts in centimes; net split between bank transfer and
// cash / cheque.
func (app *App) CalculatePeriod(period, siteID string) (PeriodPayroll, error) {
	user, err := app.requireAnyModule(modulesPayrollCalc...)
	if err != nil {
		return PeriodPayroll{}, err
	}
	period = strings.TrimSpace(period)
	if err := app.store.RequirePeriod(app.ctx, period); err != nil {
		return PeriodPayroll{}, err
	}
	site := strings.ToUpper(strings.TrimSpace(siteID))
	if site == "ALL" {
		site = ""
	}
	if site != "" && !siteAllowed(user, site) {
		return PeriodPayroll{}, errSiteRestricted
	}
	valid := []payroll.Employee{}
	result := PeriodPayroll{Period: period, SiteID: site, Lines: []PeriodPayrollLine{}, Issues: []PeriodPayrollIssue{}}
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
		return PeriodPayroll{}, err
	}
	if len(valid) == 0 {
		if len(result.Issues) > 0 {
			return result, nil
		}
		return PeriodPayroll{}, errors.New("aucun salarié dans cette sélection")
	}
	batch, issues := payroll.CalculateBatch(valid)
	for _, issue := range issues {
		result.Issues = append(result.Issues, PeriodPayrollIssue{EmployeeID: issue.EmployeeID, Field: issue.Field, Message: issue.Message})
	}
	result.EmployeeCount = len(batch.Rows)
	result.GrossTotal, result.NetTotal = batch.GrossTotalCentimes, batch.NetTotalCentimes
	result.EmployeeSocialTotal, result.IncomeTaxTotal = batch.EmployeeSocialTotal, batch.IncomeTaxTotal
	result.EmployerChargesTotal, result.EmployerCostTotal = batch.EmployerChargesTotal, batch.EmployerCostCentimes
	result.RulesVersion = batch.RulesVersion
	for _, row := range batch.Rows {
		e := row.Employee
		result.Lines = append(result.Lines, PeriodPayrollLine{
			EmployeeID: e.ID, Name: strings.TrimSpace(e.FirstName + " " + e.LastName), SiteID: e.SiteID, PaymentMethod: e.PaymentMethod,
			DaysWorked: e.DaysWorked, Gross: row.TaxableGross + row.ExemptGains, EmployeeCNSS: row.EmployeeCNSS, EmployeeAMO: row.EmployeeAMO,
			IncomeTax: row.IncomeTax, Advance: e.AdvanceCentimes, NetPay: row.NetPay, EmployerCost: row.EmployerCost,
		})
		if e.PaidByTransfer() {
			result.TransferNetTotal += row.NetPay
		} else {
			result.CashNetTotal += row.NetPay
		}
	}
	return result, nil
}
