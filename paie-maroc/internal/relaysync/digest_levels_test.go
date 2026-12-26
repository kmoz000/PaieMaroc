package relaysync

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// noRound reports whether a summary from one poste starts no round on the
// other (equal roots on every entity both compare).
func noRound(t *testing.T, from, to *aeNode) bool {
	t.Helper()
	ctx := context.Background()
	view, err := from.ae.view(ctx)
	if err != nil {
		t.Fatal(err)
	}
	from.ae.forgetDigest()
	summary, err := from.ae.summary(ctx, view)
	if err != nil {
		t.Fatal(err)
	}
	to.ae.forgetDigest()
	to.ae.mu.Lock()
	to.ae.round, to.ae.lastRound = nil, time.Time{}
	to.ae.mu.Unlock()
	// A round that starts may fail to send (postes not connected): only
	// whether it started matters.
	err = to.ae.startRound(ctx, memberOf(from.engine).Kid, summary)
	if errors.Is(err, errAEPosition) || errors.Is(err, errAEOutbox) || errors.Is(err, errAEBusy) {
		t.Fatal(err)
	}
	to.ae.mu.Lock()
	defer to.ae.mu.Unlock()
	started := !to.ae.lastRound.IsZero()
	to.ae.round, to.ae.lastRound = nil, time.Time{}
	return !started
}

// A poste of an older model (0.5.33: sv 2, no SV announced; 0.5.34: sv 3)
// drops the v4 fields on apply (daily pay, the fiche's prime d'ancienneté
// choice, the company default): an updated poste holding them compares equal
// with it, in both directions, so no round runs and nothing is re-sent.
func TestAntiEntropyOlderPosteIgnoresNewerFields(t *testing.T) {
	for _, peer := range []struct {
		name     string
		legacy   bool
		announce int
	}{{"0.5.33", true, 0}, {"0.5.34", false, 3}} {
		t.Run(peer.name, func(t *testing.T) {
			ctx := context.Background()
			owner, old, _ := aeStoreGroup(t, false)
			old.ae.mu.Lock()
			old.ae.legacy, old.ae.announce = peer.legacy, peer.announce
			old.ae.mu.Unlock()
			if !noRound(t, owner, old) || !noRound(t, old, owner) {
				t.Fatal("setup: synced postes compared different")
			}
			// Only the updated poste keeps the v4 values (the old one strips them).
			daily, err := owner.db.GetEmployee(ctx, "EMP-0001")
			if err != nil {
				t.Fatal(err)
			}
			daily.DailyPaid, daily.DailyRateCentimes, daily.SeniorityMode = true, 30_000, payroll.SeniorityOff
			if err := owner.db.Upsert(ctx, daily); err != nil {
				t.Fatal(err)
			}
			// What the older poste keeps of the change: the record as sent
			// (gross computed by the updated poste), without the v4 fields.
			stripped, _ := owner.db.GetEmployee(ctx, "EMP-0001")
			stripped.DailyPaid, stripped.DailyRateCentimes, stripped.SeniorityMode, stripped.SeniorityOff = false, 0, "", false
			if err := old.db.Upsert(ctx, stripped); err != nil {
				t.Fatal(err)
			}
			settings, _ := owner.db.GetCompanySettings(ctx)
			settings.SeniorityBonusOff = true
			if _, err := owner.db.SaveCompanySettings(ctx, settings); err != nil {
				t.Fatal(err)
			}
			if !noRound(t, owner, old) {
				t.Fatal("the older poste compares the v4 fields: endless repair")
			}
			if !noRound(t, old, owner) {
				t.Fatal("the updated poste compares the v4 fields with an older poste: endless repair")
			}
			// A drift on a field both know is still found.
			drifted, _ := old.db.GetEmployee(ctx, "EMP-0002")
			drifted.LastName = "Écart"
			if err := old.db.Upsert(ctx, drifted); err != nil {
				t.Fatal(err)
			}
			if noRound(t, old, owner) {
				t.Fatal("a drift on a known field is no longer compared")
			}
		})
	}
}

// Two updated postes compare every field: one diverged on the fiche's prime
// d'ancienneté choice or on the daily rate is repaired.
func TestAntiEntropyUpdatedPostesRepairDailyRate(t *testing.T) {
	ctx := context.Background()
	owner, clone, _ := aeStoreGroup(t, false)
	daily, err := owner.db.GetEmployee(ctx, "EMP-0001")
	if err != nil {
		t.Fatal(err)
	}
	daily.DailyPaid, daily.DailyRateCentimes, daily.SeniorityMode = true, 30_000, payroll.SeniorityOff
	if err := owner.db.Upsert(ctx, daily); err != nil {
		t.Fatal(err)
	}
	stored, _ := owner.db.GetEmployee(ctx, "EMP-0001")
	change, _ := NewChange(KindEmployeeSave, stored.SiteID, stored)
	if err := owner.engine.Enqueue(ctx, change); err != nil {
		t.Fatal(err)
	}
	for _, engine := range []*Engine{owner.engine, clone.engine} {
		if err := engine.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	held := func() payroll.Employee {
		got, err := clone.db.GetEmployee(ctx, "EMP-0001")
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := held(); got.DailyRateCentimes != 30_000 || got.SeniorityMode != payroll.SeniorityOff {
		t.Fatalf("setup: %+v", got)
	}
	// Edited outside the sync (same clock). A v4 field alone first (the
	// gross follows the rate): only compared at v4.
	drifted := held()
	drifted.SeniorityMode = payroll.SeniorityOn
	if err := clone.db.Upsert(ctx, drifted); err != nil {
		t.Fatal(err)
	}
	if noRound(t, owner, clone) || noRound(t, clone, owner) {
		t.Fatal("updated postes no longer compare the v4 fields")
	}
	drifted = held()
	drifted.DailyRateCentimes = 99_900
	if err := clone.db.Upsert(ctx, drifted); err != nil {
		t.Fatal(err)
	}
	startNodes(t, &node{engine: owner.engine}, &node{engine: clone.engine})
	converge(t, owner, func() bool {
		got := held()
		return got.SeniorityMode == payroll.SeniorityOff && got.DailyRateCentimes == 30_000
	})
}
