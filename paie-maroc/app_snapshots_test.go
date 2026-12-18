package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Not parallel: the snapshot runtime is per process (like the start-up tracker).
func TestSnapshotsBeforeRiskyOperationsAndRestore(t *testing.T) {
	ctx := context.Background()
	app := newTestApp(t)
	dir := t.TempDir()
	app.dbAppDir = dir
	const password = "phrase secrète robuste"
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: password}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreatePeriod(store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	employee := payroll.Employee{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456",
		RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000}
	if _, err := app.SavePeriodEmployee("2026-10", employee); err != nil {
		t.Fatal(err)
	}
	app.startSnapshots(ctx, app.store, dir)
	t.Cleanup(func() {
		stopSnapshots()
		snapshotState.Store(nil)
	})
	// The daily snapshot is taken at start (background).
	var daily store.Snapshot
	deadline := time.Now().Add(time.Minute)
	for daily.Name == "" {
		list, _ := store.ListSnapshots(snapshotDir(dir))
		for _, snapshot := range list {
			if snapshot.Kind == store.SnapshotDaily {
				daily = snapshot
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("pas de snapshot quotidien au démarrage")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := app.ClosePeriod("2026-10"); err != nil {
		t.Fatal(err)
	}
	status, err := app.GetSnapshotStatus()
	if err != nil {
		t.Fatal(err)
	}
	closing := false
	for _, snapshot := range status.Snapshots {
		closing = closing || strings.Contains(snapshot.Name, "-cloture.")
	}
	if !closing || status.Failed || len(status.Integrity) != 0 {
		t.Fatalf("statut = %+v", status)
	}

	// Restoring the daily snapshot (taken before the closing) reopens the month.
	safety, err := app.RestoreSnapshot(daily.Name)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(safety.Name, "-restauration.") {
		t.Fatalf("snapshot de l'état précédent = %+v", safety)
	}
	periods, err := app.store.ListPeriods(ctx)
	if err != nil || len(periods) != 1 || periods[0].Status != store.PeriodDraft {
		t.Fatalf("périodes après restauration = %+v / %v", periods, err)
	}
	if _, err := app.GetSnapshotStatus(); err == nil {
		t.Fatal("la session doit être fermée après une restauration")
	}

	// A new, empty base with the same data folder: the snapshot is offered,
	// and can be restored without a session (no user exists yet).
	fresh := newTestApp(t)
	fresh.dbAppDir = dir
	fresh.startSnapshots(ctx, fresh.store, dir)
	offer, err := fresh.GetRestorableSnapshot()
	if err != nil || offer == nil || !offer.EmptyDatabase || offer.Employees != 1 {
		t.Fatalf("proposition = %+v / %v", offer, err)
	}
	if _, err := fresh.RestoreSnapshot("snapshot-20000101-000000-autre.paiebak"); err == nil {
		t.Fatal("un autre snapshot que celui proposé est restauré sans session")
	}
	if _, err := fresh.RestoreSnapshot(offer.Name); err != nil {
		t.Fatal(err)
	}
	if again, _ := fresh.GetRestorableSnapshot(); again != nil {
		t.Fatalf("proposition encore affichée: %+v", again)
	}
	if hasUsers, err := fresh.store.HasUsers(ctx); err != nil || !hasUsers {
		t.Fatal("utilisateurs non restaurés")
	}
}

// The daily snapshot waits snapshotFirstCheckDelay so start-up (login, first
// screen) never queues behind it on the single database connection.
func TestDailySnapshotWaitsAfterStartup(t *testing.T) {
	ctx := context.Background()
	app := newTestApp(t)
	dir := t.TempDir()
	app.dbAppDir = dir
	previous := snapshotFirstCheckDelay
	snapshotFirstCheckDelay = time.Hour
	t.Cleanup(func() { snapshotFirstCheckDelay = previous })
	app.startSnapshots(ctx, app.store, dir)
	time.Sleep(300 * time.Millisecond)
	list, err := store.ListSnapshots(snapshotDir(dir))
	if err != nil {
		t.Fatal(err)
	}
	for _, snapshot := range list {
		if snapshot.Kind == store.SnapshotDaily {
			t.Fatalf("daily snapshot %s taken during start-up", snapshot.Name)
		}
	}
	stopSnapshots() // returns at once: the wait is cancellable
	snapshotState.Store(nil)
}
