package main

import (
	"errors"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// HRDocumentInput is what the UI sends to generate an HR document.
type HRDocumentInput struct {
	Kind           string           `json:"kind"`
	EmployeeID     string           `json:"employeeId"`
	IssueDate      string           `json:"issueDate"`
	ExitDate       string           `json:"exitDate"`
	SignatoryName  string           `json:"signatoryName"`
	SignatoryTitle string           `json:"signatoryTitle"`
	STC            *hrdocs.STCInput `json:"stc,omitempty"`
}

// GenerateHRDocument renders an attestation, certificat de travail or solde de tout compte as printable HTML.
func (app *App) GenerateHRDocument(input HRDocumentInput) (hrdocs.Document, error) {
	if _, err := app.requireAuthenticated(); err != nil {
		return hrdocs.Document{}, err
	}
	employee, err := app.store.GetEmployee(app.ctx, input.EmployeeID)
	if err != nil {
		return hrdocs.Document{}, err
	}
	settings, err := app.store.GetCompanySettings(app.ctx)
	if err != nil {
		return hrdocs.Document{}, err
	}
	employee.Period = time.Now().Format("2006-01")
	if employee.DaysWorked == 0 {
		employee.DaysWorked = payroll.StandardMonthlyDays
	}
	monthly, calcErr := payroll.Calculate(employee)
	request := hrdocs.Request{
		Kind: input.Kind,
		Company: hrdocs.Company{
			Name: settings.Name, Address: settings.Address, City: settings.City,
			ICE: settings.ICE, IF: settings.IF, RC: settings.RC, AffiliateCNSS: settings.AffiliateCNSS,
		},
		Employee:       employee,
		IssueDate:      input.IssueDate,
		ExitDate:       input.ExitDate,
		SignatoryName:  input.SignatoryName,
		SignatoryTitle: input.SignatoryTitle,
		STC:            input.STC,
	}
	if calcErr == nil {
		request.MonthlyGross = monthly.Employee.GrossCentimes
		request.MonthlyNet = monthly.NetPay + monthly.Employee.AdvanceCentimes + monthly.OtherDeductions
	} else if input.Kind == hrdocs.KindAttestationSalaire {
		return hrdocs.Document{}, errors.New("salaire non calculable : " + calcErr.Error())
	}
	if request.STC != nil && request.STC.MonthlyGrossCentimes == 0 {
		request.STC.MonthlyGrossCentimes = request.MonthlyGross
	}
	if input.Kind == hrdocs.KindSoldeToutCompte && request.STC != nil && request.STC.RemainingLeaveDays == 0 {
		if balance, err := app.store.GetLeaveBalance(app.ctx, employee.ID, input.ExitDate); err == nil && balance.RemainingDays > 0 {
			request.STC.RemainingLeaveDays = balance.RemainingDays
		}
	}
	return hrdocs.Render(request)
}

// ComputeSTC previews the solde de tout compte amounts.
func (app *App) ComputeSTC(input hrdocs.STCInput) (hrdocs.STCResult, error) {
	if _, err := app.requireAuthenticated(); err != nil {
		return hrdocs.STCResult{}, err
	}
	return hrdocs.ComputeSTC(input)
}
