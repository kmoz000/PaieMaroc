package main

import (
	"context"
	"log"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Emission of month closes, reopenings and deletions, site deletions, leaves
// and attendance punches (relay sync, PROTOCOL.md §8).

// relayEmitPeriodClose publishes a month just closed locally.
func (app *App) relayEmitPeriodClose(ctx context.Context, engine *relaysync.Engine, period string) error {
	if engine == nil {
		return nil
	}
	data, err := app.store.PeriodCloseSnapshots(ctx, period)
	if err != nil {
		return err
	}
	build := relaysync.PeriodCloseChanges
	if engine.Status(ctx).Protocol == relaysync.ProtocolV2 {
		build = relaysync.PeriodCloseChangesV2 // snapshots split by site (V2.4)
	}
	changes, err := build(data)
	if err != nil {
		return err
	}
	if err := engine.Enqueue(ctx, changes...); err != nil {
		return err
	}
	if err := app.store.MarkClosedMonthsOnChain(ctx, engine.Status(ctx).Room, period); err != nil {
		log.Printf("relais: mois clôturés publiés: %v", err)
	}
	return nil
}

// relayEmitPunches publishes punches by group-wide id (device import, link).
func (app *App) relayEmitPunches(ctx context.Context, syncIDs []string) {
	engine := app.relayEngine()
	if engine == nil || len(syncIDs) == 0 {
		return
	}
	punches, err := app.store.PunchesForSync(ctx, syncIDs)
	var changes []relaysync.Change
	if err == nil {
		changes, err = relaysync.PunchChanges(punches)
	}
	if err == nil {
		err = app.relayEmitMany(ctx, engine, changes)
	}
	if err != nil {
		log.Printf("relais: pointages non synchronisés: %v", err)
	}
}

// relayEmitPunchCorrection publishes a manual punch or a correction with its audit record.
func (app *App) relayEmitPunchCorrection(id int64) {
	if app.relayEngine() == nil {
		return
	}
	punch, change, err := app.store.PunchCorrectionForSync(app.ctx, id)
	if err != nil {
		log.Printf("relais: correction de pointage non synchronisée: %v", err)
		return
	}
	if punch.EmployeeID == "" {
		return
	}
	app.relayEmit(relaysync.KindPunchCorrect, punch.SiteID, relaysync.PunchCorrection{Punch: punch, Change: change})
}

// employeeSiteOf returns an employee's site ("" when unknown).
func (app *App) employeeSiteOf(employeeID string) string {
	employee, err := app.store.GetEmployee(app.ctx, employeeID)
	if err != nil {
		return ""
	}
	return employee.SiteID
}

// relayLeaveAndPunchChanges builds the leaves and the linked punches held
// here, for a group seed or a join (data recorded before the group must
// reach the postes that join). keep filters by employee (nil: all). The
// walkers hold their rows open on the store's only connection: everything
// is collected first, then the sites are looked up.
func (app *App) relayLeaveAndPunchChanges(ctx context.Context, keep func(employeeID string) bool) ([]relaysync.Change, error) {
	var leaves []store.LeaveSync
	if err := app.store.WalkLeavesForSync(ctx, func(leave store.LeaveSync) error {
		if keep == nil || keep(leave.EmployeeID) {
			leaves = append(leaves, leave)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	var punches []store.PunchSync
	if err := app.store.WalkPunchesForSync(ctx, "", func(punch store.PunchSync) error {
		if keep == nil || keep(punch.EmployeeID) {
			punches = append(punches, punch)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	siteOf := map[string]string{}
	var changes []relaysync.Change
	for _, leave := range leaves {
		site, ok := siteOf[leave.EmployeeID]
		if !ok {
			site = app.employeeSiteOf(leave.EmployeeID)
			siteOf[leave.EmployeeID] = site
		}
		change, err := relaysync.NewChange(relaysync.KindLeaveSave, relaySite(site), leave)
		if err != nil {
			return nil, err
		}
		changes = append(changes, change)
	}
	punchChanges, err := relaysync.PunchChanges(punches)
	if err != nil {
		return nil, err
	}
	return append(changes, punchChanges...), nil
}

// relayEmployeeDataChanges are an employee's dependent data, on its current
// site: its pays of every open month, its navette of every month, its leaves
// and punches, its documents. Sent after a site change, so that the new site's branch (which
// could not read them on the old site's domain) holds them too.
func (app *App) relayEmployeeDataChanges(ctx context.Context, id string) ([]relaysync.Change, error) {
	only := func(employeeID string) bool { return employeeID == id }
	var changes []relaysync.Change
	periods, err := app.store.ListPeriods(ctx)
	if err != nil {
		return nil, err
	}
	for _, period := range periods {
		if period.Status == store.PeriodDraft {
			if err := app.store.WalkPeriodEmployees(ctx, period.Period, func(employee payroll.Employee) error {
				if !only(employee.ID) {
					return nil
				}
				change, err := relaysync.NewChange(relaysync.KindPeriodEmployeeSave, relaySite(employee.SiteID),
					relaysync.PeriodEmployee{Period: period.Period, Employee: employee})
				changes = append(changes, change)
				return err
			}); err != nil {
				return nil, err
			}
		}
		rows, err := app.store.ListNavette(ctx, "", period.Period)
		if err != nil {
			return nil, err
		}
		var entries []store.NavetteEntry
		for _, row := range rows {
			if !only(row.EmployeeID) {
				continue
			}
			for day, code := range row.Days {
				entries = append(entries, store.NavetteEntry{SiteID: row.SiteID, Month: period.Period, EmployeeID: row.EmployeeID, Day: day, Code: code})
			}
		}
		navette, err := app.navetteChanges(period.Period, entries)
		if err != nil {
			return nil, err
		}
		changes = append(changes, navette...)
	}
	leavesAndPunches, err := app.relayLeaveAndPunchChanges(ctx, only)
	if err != nil {
		return nil, err
	}
	changes = append(changes, leavesAndPunches...)
	documents, err := app.relayEmployeeDocumentChanges(ctx, id)
	if err != nil {
		return nil, err
	}
	return append(changes, documents...), nil
}

// relayEmployeeDocumentChanges are an employee's documents (content
// included, chunked) on its current site.
func (app *App) relayEmployeeDocumentChanges(ctx context.Context, id string) ([]relaysync.Change, error) {
	employee, err := app.store.GetEmployee(ctx, id)
	if err != nil {
		return nil, nil // no longer held here: nothing to send
	}
	docs, err := app.store.ListEmployeeDocuments(ctx, id)
	if err != nil {
		return nil, err
	}
	var changes []relaysync.Change
	for _, listed := range docs {
		doc, err := app.store.GetEmployeeDocument(ctx, listed.ID, true)
		if err != nil {
			return nil, err
		}
		parts, err := relaysync.EmployeeDocumentChanges(relaySite(employee.SiteID), doc)
		if err != nil {
			return nil, err
		}
		changes = append(changes, parts...)
	}
	return changes, nil
}
