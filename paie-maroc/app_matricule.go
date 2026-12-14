package main

import (
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// GetMatriculeScheme returns the matricule numbering of this installation.
func (app *App) GetMatriculeScheme() (store.MatriculeScheme, error) {
	if _, err := app.requireAnyModule(modulesCompany...); err != nil {
		return store.MatriculeScheme{}, err
	}
	return app.store.GetMatriculeScheme(app.ctx)
}

// PeekMatricule proposes the matricule of a new employee (not reserved: the
// number is taken when the employee is created).
func (app *App) PeekMatricule(siteID, hireDate string) (store.MatriculePreview, error) {
	user, err := app.requireAnyModule(modulesEmployeeEdit...)
	if err != nil {
		return store.MatriculePreview{}, err
	}
	if !siteAllowed(user, siteID) {
		return store.MatriculePreview{}, errSiteRestricted
	}
	return app.store.PeekMatricule(app.ctx, siteID, hireDate)
}

// CreateEmployee adds a new employee and returns it with its matricule. An
// empty ID is numbered server-side; an existing ID is refused (a creation
// never overwrites another record, unlike SaveEmployee).
func (app *App) CreateEmployee(employee payroll.Employee) (payroll.Employee, error) {
	user, err := app.requireAnyModule(modulesEmployeeEdit...)
	if err != nil {
		return payroll.Employee{}, err
	}
	if !siteAllowed(user, employee.SiteID) {
		return payroll.Employee{}, errSiteRestricted
	}
	check := employee
	if strings.TrimSpace(check.ID) == "" {
		check.ID = "AUTO"
	}
	if err := checkEmployeeForSave("", check); err != nil {
		return payroll.Employee{}, err
	}
	if err := app.relayAllow(relaysync.KindEmployeeSave, employee.SiteID); err != nil {
		return payroll.Employee{}, err
	}
	created, err := app.store.CreateEmployee(app.actorContext(user), employee)
	if err != nil {
		return payroll.Employee{}, err
	}
	app.relayEmit(relaysync.KindEmployeeSave, created.SiteID, created)
	return created, nil
}

// SuggestValues returns values already used for a free-text field (most
// frequent first), restricted to the caller's sites and to the data the
// caller may read.
func (app *App) SuggestValues(kind, query string, limit int) ([]string, error) {
	user, err := app.requireAuthenticated()
	if err != nil {
		return nil, err
	}
	if !store.IsSuggestionKind(kind) {
		return []string{}, nil
	}
	var modules []string
	switch kind {
	case store.SuggestBankName, store.SuggestPayItemLabel, store.SuggestCity, store.SuggestNationality:
		modules = modulesEmployeeData
	case store.SuggestLeaveNote:
		modules = modulesLeaves
	case store.SuggestSignatoryName, store.SuggestSignatoryTitle:
		modules = modulesHRDocs
	}
	if modules != nil && !hasAnyModule(user, modules) {
		return []string{}, nil
	}
	return app.store.SuggestValues(app.ctx, kind, query, limit, allowedSites(user))
}
