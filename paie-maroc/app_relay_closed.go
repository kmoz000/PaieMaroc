package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Closed months for the postes that join later. A joiner replays the whole
// chain, so a closed month reaches it when the chain holds it: months closed
// while in the group are there (period.close); the months closed before the
// group existed are added by the group seed (relaySeed) and, for groups
// created by an older version, by the first invitation issued by an all-sites
// administrator (relayBackfillClosedMonths). They travel compressed and
// chunked per site (relaysync.PeriodArchiveChanges); a closed month received
// stays closed and read-only.

// relayEmitClosedMonths queues the archive of every closed month accepted by
// keep (nil: all). Only an all-sites poste publishes them (the close marker
// covers every site). It returns the months queued.
func (app *App) relayEmitClosedMonths(ctx context.Context, engine *relaysync.Engine, keep func(period string) bool) ([]string, error) {
	if engine == nil {
		return nil, nil
	}
	status := engine.Status(ctx)
	if status.Sites != "*" || !relaysync.RoleAllows(status.Role, relaysync.ScopePayroll) {
		return nil, nil
	}
	periods, err := app.store.ListPeriods(ctx)
	if err != nil {
		return nil, err
	}
	var sent []string
	for _, period := range periods {
		if period.Status != store.PeriodClosed || (keep != nil && !keep(period.Period)) {
			continue
		}
		data, err := app.store.PeriodCloseSnapshots(ctx, period.Period)
		if err != nil {
			return sent, err
		}
		changes, err := relaysync.PeriodArchiveChanges(data)
		if err != nil {
			return sent, err
		}
		if len(changes) == 0 {
			continue
		}
		// The pays first, the close marker after them (relayEmitMany sorts
		// one call by key domain: the marker's "*" would come first).
		if err := app.relayEmitMany(ctx, engine, changes[:len(changes)-1]); err != nil {
			return sent, err
		}
		if err := app.relayEmitMany(ctx, engine, changes[len(changes)-1:]); err != nil {
			return sent, err
		}
		sent = append(sent, period.Period)
	}
	if err := app.store.MarkClosedMonthsOnChain(ctx, status.Room, sent...); err != nil {
		log.Printf("relais: mois clôturés publiés: %v", err)
	}
	return sent, nil
}

// closedBackfillMu makes the invitation backfill single-flight.
var closedBackfillMu sync.Mutex

// relayBackfillClosedMonths adds to the chain the closed months it does not
// hold yet (groups created before closed months were part of the seed), so
// the poste invited receives them. Idempotent: a month already in the chain
// is not sent again, and a receiver keeps a month it already has closed.
func (app *App) relayBackfillClosedMonths() {
	closedBackfillMu.Lock()
	defer closedBackfillMu.Unlock()
	engine := app.relayEngine()
	if engine == nil || app.store == nil {
		return
	}
	room := engine.Status(app.ctx).Room
	known, err := app.store.ClosedMonthsOnChain(app.ctx, room)
	if err != nil {
		log.Printf("relais: mois clôturés pour les nouveaux postes: %v", err)
		return
	}
	sent, err := app.relayEmitClosedMonths(app.ctx, engine, func(period string) bool { return !known[period] })
	if err != nil {
		log.Printf("relais: mois clôturés pour les nouveaux postes: %v", err)
	} else if len(sent) > 0 {
		log.Printf("relais: %d mois clôturé(s) ajouté(s) pour les nouveaux postes", len(sent))
	}
}

// markClosedFromChain records a month close received from the chain.
func (app *App) markClosedFromChain(change relaysync.Change) {
	if change.Kind != relaysync.KindPeriodClose && change.Kind != relaysync.KindPeriodArchiveClose {
		return
	}
	var ref struct {
		Period string `json:"period"`
	}
	engine := app.relayEngine()
	if engine == nil || json.Unmarshal(change.Data, &ref) != nil || ref.Period == "" {
		return
	}
	if err := app.store.MarkClosedMonthsOnChain(app.ctx, engine.Status(app.ctx).Room, ref.Period); err != nil {
		log.Printf("relais: mois clôturés reçus: %v", err)
	}
}

// relayArchiveClosing runs before a closed month received from the group
// replaces this poste's open month (applier callback): the local pay lines
// are kept in a snapshot first (no snapshot, no replacement) and, once the
// month is closed, a notice tells how many lines were replaced and lists
// those of sites the archive does not carry. Writes: snapshot file,
// INSERT INTO sync_conflicts (notice).
func (app *App) relayArchiveClosing(ctx context.Context, period string, sites map[string]store.SiteCloseDigest) (func(bool), error) {
	lines, err := app.store.OpenMonthLines(ctx, period)
	if err != nil || len(lines) == 0 {
		return nil, err
	}
	snapshotted := snapshotState.Load() != nil
	if err := app.snapshotBefore("closed-month", "Mois "+period+" clôturé par le groupe"); err != nil {
		return nil, fmt.Errorf("mois %s clôturé par le groupe : instantané impossible, mois local conservé : %w", period, err)
	}
	covered := map[string]bool{}
	for site := range sites {
		covered[strings.ToUpper(strings.TrimSpace(site))] = true
	}
	var outside []string
	for id, site := range lines {
		site = strings.ToUpper(strings.TrimSpace(site))
		if site == "" {
			site = "SITE-01"
		}
		if !covered[site] {
			outside = append(outside, id)
		}
	}
	sort.Strings(outside)
	return func(applied bool) {
		if !applied {
			return
		}
		detail := fmt.Sprintf("Mois %s clôturé par le groupe : %d lignes locales remplacées, instantané créé", period, len(lines))
		if !snapshotted {
			detail = fmt.Sprintf("Mois %s clôturé par le groupe : %d lignes locales remplacées, aucun instantané (pas de dossier de données)", period, len(lines))
		}
		if len(outside) > 0 {
			shown := outside[:min(len(outside), 30)]
			detail += fmt.Sprintf(". Lignes de sites absents de l'archive retirées du mois (gardées dans l'instantané) : %s", strings.Join(shown, ", "))
			if len(outside) > len(shown) {
				detail += fmt.Sprintf(" et %d autres", len(outside)-len(shown))
			}
		}
		if err := app.store.RecordSyncNotice(ctx, store.ConflictClosedMonth, period+"\x00"+fmt.Sprint(len(lines)), period, "", "Groupe", detail); err != nil {
			log.Printf("relais: %s (avis non enregistré: %v)", detail, err)
			return
		}
		log.Printf("relais: %s", detail)
	}, nil
}
