package main

import (
	"context"
	"errors"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// A punch deletion travels as a punch.correct whose history record has the
// « delete » action (model v5). A poste of an older version records the
// reason but keeps the punch, so in a sync group the deletion is refused
// until every other poste announced version 5 (the same gate as hourly and
// daily pay, verify.poste_hello).
const punchDeleteSchemaVersion = 5

func errPunchDeleteBlocked(postes []string) error {
	return errors.New("suppression de pointage indisponible tant que ces postes du groupe ne sont pas mis à jour : " +
		strings.Join(postes, ", ") + ".")
}

// punchDeleteBlockers lists the postes of the sync group that would keep a
// deleted punch (none outside a group).
func (app *App) punchDeleteBlockers(ctx context.Context) []string {
	engine := app.relayEngine()
	if engine == nil || app.store == nil {
		return nil
	}
	status := engine.Snapshot()
	postes, err := app.store.RelayPostes(ctx)
	if err != nil {
		postes = store.RelayPostes{}
	}
	return punchDeleteGate(status.Room, status.Kid, postes)
}

// punchDeleteGate: no room, no gate; a member list not read yet for this
// room blocks; otherwise the postes that announced no model v5.
func punchDeleteGate(room, self string, postes store.RelayPostes) []string {
	if room == "" {
		return nil
	}
	if postes.Room != room || len(postes.Members) == 0 {
		return []string{"postes du groupe (liste non encore lue)"}
	}
	if gate := posteBlockers(postes, self, punchDeleteSchemaVersion); gate.Blocked {
		return gate.Postes
	}
	return nil
}

// helloNeeded: the hello requests run while a gate waits for postes, the
// v5 punch-deletion gate included (a missed update hello would otherwise
// keep deletion refused until the next periodic hello).
func helloNeeded(gate HourlyPayStatus, punchDeleteBlockers []string) bool {
	return gateNeedsHellos(gate) || len(punchDeleteBlockers) > 0
}

// DeleteAttendancePunch deletes a punch (manual or from a time clock) from
// the journal with a reason (at least 5 characters) kept in its immutable
// history; the punch stays stored as deleted, never re-imported. Refused in
// a closed month. Same permission as a correction.
func (app *App) DeleteAttendancePunch(id int64, reason string) error {
	user, err := app.requireAdmin()
	if err != nil {
		return err
	}
	before, err := app.store.AttendancePunchByID(app.ctx, id)
	if err != nil {
		return err
	}
	if app.relayEngine() != nil {
		if err := app.relayAllow(relaysync.KindPunchCorrect, app.employeeSiteOf(before.EmployeeID)); err != nil {
			return err
		}
	}
	if blockers := app.punchDeleteBlockers(app.ctx); len(blockers) > 0 {
		app.readMembersOnEvent("suppression de pointage")
		app.requestHellos(app.ctx, posteMembersEvent)
		return errPunchDeleteBlocked(blockers)
	}
	if err := app.store.DeleteAttendancePunch(app.ctx, user.ID, id, reason); err != nil {
		return err
	}
	app.relayEmitPunchCorrection(id)
	return nil
}
