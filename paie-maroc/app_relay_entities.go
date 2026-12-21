package main

import (
	"context"
	"log"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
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
