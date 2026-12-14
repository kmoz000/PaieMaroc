package main

import (
	"errors"
	"log"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
)

// AddEmployeesToPeriod adds existing collaborateurs to a draft month
// (« Préparer la paie » › « Ajouter des collaborateurs »). Creating an
// employee stays in Collaborateurs: unknown ids are never created here.
// It returns the number of collaborateurs added.
func (app *App) AddEmployeesToPeriod(period string, employeeIDs []string) (int, error) {
	user, err := app.requireAnyModule(modulesEmployeeEdit...)
	if err != nil {
		return 0, err
	}
	period = strings.TrimSpace(period)
	sites := map[string]bool{}
	for _, id := range employeeIDs {
		employee, err := app.store.GetEmployee(app.ctx, strings.TrimSpace(id))
		if err != nil {
			continue // unknown: ignored by the store as well
		}
		if !siteAllowed(user, employee.SiteID) {
			return 0, errSiteRestricted
		}
		sites[employee.SiteID] = true
	}
	if len(sites) == 0 && len(employeeIDs) > 0 {
		return 0, errors.New("aucun des collaborateurs sélectionnés n'existe (créez-les dans Collaborateurs)")
	}
	for site := range sites {
		if err := app.relayAllow(relaysync.KindPeriodEmployeeSave, site); err != nil {
			return 0, err
		}
	}
	added, err := app.store.AddEmployeesToPeriod(app.actorContext(user), period, employeeIDs)
	if err != nil {
		return 0, err
	}
	if len(added) > 0 {
		app.relayEmitPeriodEmployeesByID(period, added)
	}
	return len(added), nil
}

// relayEmitPeriodEmployeesByID publishes the month values of some
// collaborateurs (period_employee.save, as a month edit would).
func (app *App) relayEmitPeriodEmployeesByID(period string, ids []string) {
	engine := app.relayEngine()
	if engine == nil {
		return
	}
	wanted := make(map[string]bool, len(ids))
	for _, id := range ids {
		wanted[id] = true
	}
	var changes []relaysync.Change
	err := app.store.WalkPeriodEmployees(app.ctx, period, func(employee payroll.Employee) error {
		if !wanted[employee.ID] {
			return nil
		}
		change, err := relaysync.NewChange(relaysync.KindPeriodEmployeeSave, employee.SiteID, relaysync.PeriodEmployee{Period: period, Employee: employee})
		changes = append(changes, change)
		return err
	})
	if err == nil {
		err = app.relayEmitMany(app.ctx, engine, changes)
	}
	if err != nil {
		log.Printf("relais: ajout à la paie %s non synchronisé: %v", period, err)
	}
}
