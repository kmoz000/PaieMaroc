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

// GenerateHRDocument renders an HR document (built-in or custom template) as printable HTML.
func (app *App) GenerateHRDocument(input HRDocumentInput) (hrdocs.Document, error) {
	user, err := app.requireAnyModule(modulesHRDocs...)
	if err != nil {
		return hrdocs.Document{}, err
	}
	if err := app.requireEmployeeSite(user, input.EmployeeID); err != nil {
		return hrdocs.Document{}, err
	}
	template, err := app.store.DocumentTemplate(app.ctx, input.Kind)
	if err != nil {
		return hrdocs.Document{}, err
	}
	return app.renderHRDocument(input, template)
}

// PreviewHRDocument renders an unsaved template being edited.
func (app *App) PreviewHRDocument(input HRDocumentInput, template hrdocs.Template) (hrdocs.Document, error) {
	// Renders real employee data through an arbitrary template: HR documents only.
	if _, err := app.requireAnyModule(modulesHRDocs...); err != nil {
		return hrdocs.Document{}, err
	}
	return app.renderHRDocument(input, template)
}

// DocumentTemplateCatalog is what the template editor needs.
type DocumentTemplateCatalog struct {
	Templates    []hrdocs.Template    `json:"templates"`
	Placeholders []hrdocs.Placeholder `json:"placeholders"`
}

// ListDocumentTemplates returns every HR document template and the usable placeholders.
func (app *App) ListDocumentTemplates() (DocumentTemplateCatalog, error) {
	if _, err := app.requireAnyModule(modulesTemplates...); err != nil {
		return DocumentTemplateCatalog{}, err
	}
	templates, err := app.store.ListDocumentTemplates(app.ctx)
	if err != nil {
		return DocumentTemplateCatalog{}, err
	}
	return DocumentTemplateCatalog{Templates: templates, Placeholders: hrdocs.Placeholders()}, nil
}

// SaveDocumentTemplate saves a custom template or an edited built-in (administrators only).
func (app *App) SaveDocumentTemplate(template hrdocs.Template) (hrdocs.Template, error) {
	if _, err := app.requireAdmin(); err != nil {
		return hrdocs.Template{}, err
	}
	return app.store.SaveDocumentTemplate(app.ctx, template)
}

// DeleteDocumentTemplate deletes a custom template or resets a built-in one.
func (app *App) DeleteDocumentTemplate(id string) error {
	if _, err := app.requireAdmin(); err != nil {
		return err
	}
	return app.store.DeleteDocumentTemplate(app.ctx, id)
}

func (app *App) renderHRDocument(input HRDocumentInput, template hrdocs.Template) (hrdocs.Document, error) {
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
	request.Template = &template
	return hrdocs.Render(request)
}

// ComputeSTC previews the solde de tout compte amounts.
func (app *App) ComputeSTC(input hrdocs.STCInput) (hrdocs.STCResult, error) {
	if _, err := app.requireAnyModule(modulesHRDocs...); err != nil {
		return hrdocs.STCResult{}, err
	}
	return hrdocs.ComputeSTC(input)
}
