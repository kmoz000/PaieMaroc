package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Module ids match the sidebar routes stored in users.allowedModules.
// Every binding names the screens that legitimately need it; a restricted
// user is refused server-side even if the UI is bypassed.
var (
	// Screens that show salaries, CIN, CNSS and RIB.
	modulesEmployeeData = []string{"employees", "payroll", "periods", "cnss", "exports", "hrdocs"}
	modulesEmployeeEdit = []string{"employees", "payroll"}
	modulesPeriodEdit   = []string{"payroll", "periods"}
	modulesPayrollCalc  = modulesEmployeeData
	modulesExports      = []string{"payroll", "exports", "cnss"}
	modulesCompany      = []string{"settings", "employees", "payroll", "periods", "cnss", "exports", "hrdocs"}
	modulesDashboard    = []string{"overview"}
	modulesHRDocs       = []string{"hrdocs"}
	modulesTemplates    = []string{"hrdocs", "settings"}
	modulesSignature    = []string{"signature"}
	modulesAttendance   = []string{"attendance", "devices"}
	modulesLeaves       = []string{"attendance", "employees", "payroll", "hrdocs"}
)

func (app *App) requireAnyModule(modules ...string) (auth.User, error) {
	user, err := app.requireAuthenticated()
	if err != nil {
		return auth.User{}, err
	}
	if hasAnyModule(user, modules) {
		return user, nil
	}
	return auth.User{}, fmt.Errorf("accès restreint au module %s", modules[0])
}

func hasAnyModule(user auth.User, modules []string) bool {
	for _, module := range modules {
		if user.HasModuleAccess(module) {
			return true
		}
	}
	return false
}

// redactEmployees keeps only the identity fields the attendance and device
// screens need when the user has no payroll-data module.
func redactEmployees(user auth.User, page store.Page) store.Page {
	if hasAnyModule(user, modulesEmployeeData) {
		return page
	}
	items := make([]payroll.Employee, len(page.Items))
	for i, employee := range page.Items {
		items[i] = payroll.Employee{
			ID:           employee.ID,
			FirstName:    employee.FirstName,
			LastName:     employee.LastName,
			HireDate:     employee.HireDate,
			JobTitle:     employee.JobTitle,
			SiteID:       employee.SiteID,
			Department:   employee.Department,
			ContractType: employee.ContractType,
			RestDay:      employee.RestDay,
			Period:       employee.Period,
			// Organisation fields (no identity or personal data).
			Category:   employee.Category,
			CostCenter: employee.CostCenter,
			ExitDate:   employee.ExitDate,
		}
	}
	page.Items = items
	return page
}

func redactPeriods(user auth.User, periods []store.Period) []store.Period {
	// The masse brute is company-wide: hidden from site-limited users too.
	if hasAnyModule(user, modulesEmployeeData) && allowedSites(user) == nil {
		return periods
	}
	for i := range periods {
		periods[i].GrossCentimes = 0
	}
	return periods
}

// allowedSites returns the sites a user is limited to, or nil for every site.
func allowedSites(user auth.User) []string {
	if user.Role == auth.RoleAdmin || len(user.SiteIDs) == 0 {
		return nil
	}
	for _, site := range user.SiteIDs {
		if site == "*" {
			return nil
		}
	}
	return user.SiteIDs
}

func siteAllowed(user auth.User, siteID string) bool {
	sites := allowedSites(user)
	if sites == nil {
		return true
	}
	siteID = strings.TrimSpace(siteID)
	if siteID == "" {
		siteID = "SITE-01" // same default as the store and the UI
	}
	for _, site := range sites {
		if site == siteID {
			return true
		}
	}
	return false
}

var errSiteRestricted = errors.New("accès restreint : ce site n'est pas autorisé pour votre compte")
var errAllSitesRequired = errors.New("accès restreint : opération réservée aux comptes ayant accès à tous les sites")

// requireAnyModuleAllSites guards company-wide operations (period lifecycle,
// exports, declarations, dashboards) that cannot be limited to one site.
func (app *App) requireAnyModuleAllSites(modules ...string) (auth.User, error) {
	user, err := app.requireAnyModule(modules...)
	if err != nil {
		return auth.User{}, err
	}
	if allowedSites(user) != nil {
		return auth.User{}, errAllSitesRequired
	}
	return user, nil
}

// requireSiteScope checks a site-scoped request; "" means every site.
func requireSiteScope(user auth.User, siteID string) error {
	if strings.TrimSpace(siteID) == "" || strings.EqualFold(strings.TrimSpace(siteID), "ALL") {
		if allowedSites(user) != nil {
			return errAllSitesRequired
		}
		return nil
	}
	if !siteAllowed(user, siteID) {
		return errSiteRestricted
	}
	return nil
}

// requireEmployeeSite checks that an existing employee (if any) belongs to an allowed site.
func (app *App) requireEmployeeSite(user auth.User, employeeID string) error {
	if allowedSites(user) == nil {
		return nil
	}
	employee, err := app.store.GetEmployee(app.ctx, employeeID)
	if err != nil {
		return nil // unknown employee: the operation itself reports it
	}
	if !siteAllowed(user, employee.SiteID) {
		return errSiteRestricted
	}
	return nil
}
