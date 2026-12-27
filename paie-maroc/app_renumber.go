package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// « Réordonner les matricules » (Paramètres › Numérotation des matricules):
// administrators only, on any poste, for the sites both the account and the
// poste cover. In a sync group it travels as employee.renumber (model v5):
// refused until every poste announced version 5, like punch deletion.

// MatriculeRenumberPreview is the confirmation dialog's content.
type MatriculeRenumberPreview struct {
	Groups      []store.RenumberGroup `json:"groups"`
	Skipped     []store.RenumberSkip  `json:"skipped"`
	Changes     int                   `json:"changes"`
	Fingerprint string                `json:"fingerprint"`
	// Blocked lists the postes of the group still on an older version.
	Blocked []string `json:"blocked,omitempty"`
}

// MatriculeRenumberResult reports a renumber.
type MatriculeRenumberResult struct {
	Changes int      `json:"changes"`
	Sites   []string `json:"sites"`
}

// renumberSchemaVersion is the model version that added employee.renumber
// (and Change.RG): the same v5 as punch deletion, so the same gate.
const renumberSchemaVersion = punchDeleteSchemaVersion

// renumberGate lists the postes that block a renumber (see punchDeleteGate).
func renumberGate(room, self string, postes store.RelayPostes) []string {
	return punchDeleteGate(room, self, postes)
}

func (app *App) renumberBlockers(ctx context.Context) []string {
	engine := app.relayEngine()
	if engine == nil || app.store == nil {
		return nil
	}
	status := engine.Snapshot()
	postes, err := app.store.RelayPostes(ctx)
	if err != nil {
		postes = store.RelayPostes{}
	}
	return renumberGate(status.Room, status.Kid, postes)
}

func errRenumberBlocked(postes []string) error {
	return errors.New("réordonnancement des matricules indisponible tant que ces postes du groupe ne sont pas mis à jour : " +
		strings.Join(postes, ", ") + ".")
}

// renumberScope: the sites the account and this poste both cover (nil: all).
func (app *App) renumberScope(ctx context.Context) ([]string, error) {
	user, err := app.requireAdmin()
	if err != nil {
		return nil, err
	}
	scope := allowedSites(user)
	if status, active := app.relayActive(); active && status.Sites != "*" && status.Sites != "" {
		claim := strings.Split(status.Sites, ",")
		if scope == nil {
			scope = claim
		} else {
			var both []string
			for _, site := range scope {
				if relaysync.SitesCover(status.Sites, site) {
					both = append(both, site)
				}
			}
			scope = both
		}
		if scope == nil {
			scope = []string{}
		}
	}
	return scope, nil
}

// PreviewMatriculeRenumber returns what « Réordonner les matricules » would change: per site and prefix, old → new matricule by seniority, the employees left as they are, and the postes that must be updated first.
func (app *App) PreviewMatriculeRenumber() (MatriculeRenumberPreview, error) {
	scope, err := app.renumberScope(app.ctx)
	if err != nil {
		return MatriculeRenumberPreview{}, err
	}
	plan, err := app.store.PlanRenumber(app.ctx, scope)
	if err != nil {
		return MatriculeRenumberPreview{}, err
	}
	return MatriculeRenumberPreview{Groups: plan.Groups, Skipped: plan.Skipped, Changes: plan.Changes,
		Fingerprint: plan.Fingerprint, Blocked: app.renumberBlockers(app.ctx)}, nil
}

// RenumberMatricules renumbers the matricules by seniority exactly as previewed (fingerprint of the preview): snapshot first, one transaction, closed months kept as issued; relayed to the sync group.
func (app *App) RenumberMatricules(fingerprint string) (MatriculeRenumberResult, error) {
	scope, err := app.renumberScope(app.ctx)
	if err != nil {
		return MatriculeRenumberResult{}, err
	}
	user, _ := app.requireAdmin()
	if blockers := app.renumberBlockers(app.ctx); len(blockers) > 0 {
		app.readMembersOnEvent("renumérotation des matricules")
		app.requestHellos(app.ctx, posteMembersEvent)
		return MatriculeRenumberResult{}, errRenumberBlocked(blockers)
	}
	plan, err := app.store.PlanRenumber(app.ctx, scope)
	if err != nil {
		return MatriculeRenumberResult{}, err
	}
	if plan.Changes == 0 {
		return MatriculeRenumberResult{}, store.ErrRenumberNothing
	}
	if plan.Fingerprint != fingerprint {
		return MatriculeRenumberResult{}, store.ErrRenumberStale
	}
	for site := range plan.SitePairs() {
		if err := app.relayAllow(relaysync.KindEmployeeRenumber, site); err != nil {
			return MatriculeRenumberResult{}, err
		}
	}
	if err := app.snapshotBefore("renumerotation-matricules", "Avant réordonnancement des matricules"); err != nil {
		return MatriculeRenumberResult{}, err
	}
	author := user.Username
	if status, active := app.relayActive(); active {
		author = status.Kid
	}
	// Queued in the renumber's own transaction, and no remote change applied
	// meanwhile (edit gate).
	var emit []func(ctx context.Context, op store.RenumberOp) error
	if engine := app.relayEngine(); engine != nil {
		release := engine.BeginLocalEdit()
		defer release()
		emit = append(emit, func(ctx context.Context, op store.RenumberOp) error {
			change, err := relaysync.NewChange(relaysync.KindEmployeeRenumber, op.Site, relaysync.EmployeeRenumber{
				ID: op.ID, Base: op.Base, ClockMS: op.ClockMS, Author: op.Author, Pairs: op.Pairs,
				Group: op.Group, GroupPairs: op.GroupPairs})
			if err != nil {
				return err
			}
			return engine.Enqueue(ctx, change)
		})
	}
	ops, err := app.store.RenumberLocal(app.ctx, scope, fingerprint, author, relaysync.CorrectedNow().UTC().UnixMilli(), newRenumberID, emit...)
	if err != nil {
		log.Printf("RENUMEROTATION refusée : %v", err)
		return MatriculeRenumberResult{}, err
	}
	result := MatriculeRenumberResult{Sites: []string{}}
	for _, op := range ops {
		result.Changes += len(op.Pairs)
		result.Sites = append(result.Sites, op.Site)
	}
	log.Printf("RENUMEROTATION par %s : %d matricule(s), sites %s", user.Username, result.Changes, strings.Join(result.Sites, ", "))
	return result, nil
}

// ResolvePeriodEmployeeID returns the current matricule of the person a line of the month belongs to (a closed month keeps the matricule it was issued with; empty when that person is no longer held here).
func (app *App) ResolvePeriodEmployeeID(period, employeeID string) (string, error) {
	if _, err := app.requireAnyModule(modulesEmployeeData...); err != nil {
		return "", err
	}
	return app.store.PeriodLineOwner(app.ctx, period, employeeID)
}

func newRenumberID() string {
	var raw [8]byte
	_, _ = rand.Read(raw[:])
	return time.Now().UTC().Format("20060102T150405") + "-" + hex.EncodeToString(raw[:])
}
