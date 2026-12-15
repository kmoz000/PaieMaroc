package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/appdata"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/brand"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// sandboxDataDir points the per-process data folder (journal, update state)
// at dir for one test, never at the real one.
func sandboxDataDir(t *testing.T, dir string) {
	t.Helper()
	dataDir.Lock()
	saved := struct {
		resolved bool
		result   appdata.Result
		override bool
		err      error
	}{dataDir.resolved, dataDir.result, dataDir.override, dataDir.err}
	dataDir.resolved, dataDir.result, dataDir.override, dataDir.err = true, appdata.Result{Dir: dir}, true, nil
	dataDir.Unlock()
	t.Cleanup(func() {
		dataDir.Lock()
		dataDir.resolved, dataDir.result, dataDir.override, dataDir.err = saved.resolved, saved.result, saved.override, saved.err
		dataDir.Unlock()
	})
}

// rescueFixture: a data folder with a running cluster holding data, its
// verified snapshot, and the start-up tracker in the error phase.
func rescueFixture(t *testing.T) (*App, clusterPlace, store.Snapshot) {
	t.Helper()
	if brand.Env("PG_BIN") == "" {
		t.Skip("PAIEMAROC_PG_BIN requis (binaires PostgreSQL extraits)")
	}
	t.Setenv("PAIEMAROC_PG_MODE", "process")
	t.Setenv("RADEXPAIERH_PG_MODE", "process")
	ctx := context.Background()
	appDir := t.TempDir()
	sandboxDataDir(t, appDir)
	place := clusterPlace{Root: filepath.Join(appDir, "postgres")}
	cfg := clusterConfig(place)
	if cfg.Mode != pgserver.ModeProcess {
		t.Fatal("le test ne doit jamais installer d'agent launchd")
	}
	cfg.Journal, cfg.Progress = nil, nil
	server, err := pgserver.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stopClusterAt(place.Root) })
	database, err := store.Open(server.DSN(pgserver.Database))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.LoadDemoData(ctx, 4, []string{"2026-09", "2026-10"}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.NewSnapshots(snapshotDir(appDir), database).Take(ctx, store.SnapshotDaily, "quotidien", "Snapshot quotidien")
	if err != nil {
		t.Fatal(err)
	}
	_ = database.Close()
	// Marks the original cluster: it must survive every failure untouched.
	if err := os.WriteFile(filepath.Join(place.Root, "pgdata", "marqueur-test"), []byte("origine"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := &App{appCore: &appCore{ctx: ctx, dbAppDir: appDir, currentPlace: place}}
	failStartup(t)
	saved := selfcheckMode
	selfcheckMode = true // no relay, pointers or schedules in the test
	t.Cleanup(func() {
		selfcheckMode = saved
		rescueAfterSetAside = nil
		if app.pgWatchdog != nil {
			app.pgWatchdog.Stop()
		}
		if app.store != nil {
			_ = app.store.Close()
		}
	})
	return app, place, snapshot
}

func failStartup(t *testing.T) {
	t.Helper()
	startup.mu.Lock()
	saved := startup.status
	startup.status = StartupStatus{Phase: PhaseStartupError, Error: "PostgreSQL ne répond pas", Message: "La base de données n'a pas pu démarrer."}
	startup.mu.Unlock()
	t.Cleanup(func() {
		startup.mu.Lock()
		startup.status, startup.running = saved, false
		startup.mu.Unlock()
	})
}

func stopClusterAt(root string) {
	bin := brand.Env("PG_BIN")
	for _, data := range append([]string{filepath.Join(root, "pgdata")}, globAside(root)...) {
		if _, err := os.Stat(filepath.Join(data, "postmaster.pid")); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			_, _ = runCommand(ctx, filepath.Join(bin, "pg_ctl"), "-D", data, "-m", "immediate", "-w", "stop")
			cancel()
		}
	}
}

func globAside(root string) []string {
	matches, _ := filepath.Glob(filepath.Join(root, pgserver.SetAsidePrefix+"*"))
	return matches
}

func assertOriginalIntact(t *testing.T, aside string) {
	t.Helper()
	if raw, err := os.ReadFile(filepath.Join(aside, "marqueur-test")); err != nil || string(raw) != "origine" {
		t.Fatalf("base mise de côté modifiée: %q / %v", raw, err)
	}
	for _, name := range []string{"PG_VERSION", "base", "global", "pg-credentials.json"} {
		if _, err := os.Stat(filepath.Join(aside, name)); err != nil {
			t.Fatalf("base mise de côté incomplète (%s): %v", name, err)
		}
	}
}

func TestRescueRefusesWithoutConfirmationOrOtherSnapshot(t *testing.T) {
	app, place, snapshot := rescueFixture(t)
	if _, err := app.RescueDatabaseFromSnapshot(snapshot.Name, false); err == nil {
		t.Fatal("sauvetage sans confirmation")
	}
	if _, err := app.RescueDatabaseFromSnapshot("snapshot-20000101-000000-autre.paiebak", true); err == nil {
		t.Fatal("sauvetage avec un autre snapshot que le dernier vérifié")
	}
	if len(globAside(place.Root)) != 0 {
		t.Fatal("dossier déplacé malgré le refus")
	}
	if _, err := os.Stat(filepath.Join(place.Root, "pgdata", "marqueur-test")); err != nil {
		t.Fatalf("base d'origine touchée: %v", err)
	}
	// Not in the error phase (start-up running or done): refused.
	startup.set(func(status *StartupStatus) { status.Phase = PhaseStartupReady })
	if _, err := app.RescueDatabaseFromSnapshot(snapshot.Name, true); err == nil {
		t.Fatal("sauvetage hors échec de démarrage")
	}
}

func TestRescueFailureMidwayLeavesSetAsideDataIntactThenSucceeds(t *testing.T) {
	app, place, snapshot := rescueFixture(t)
	ctx := context.Background()

	// 1. Failure right after the set-aside; a second call meanwhile is refused.
	var second error
	rescueAfterSetAside = func(string) error {
		_, second = app.RescueDatabaseFromSnapshot(snapshot.Name, true)
		return errors.New("panne simulée")
	}
	_, err := app.RescueDatabaseFromSnapshot(snapshot.Name, true)
	if err == nil || !strings.Contains(err.Error(), "panne simulée") {
		t.Fatalf("erreur = %v", err)
	}
	if second == nil {
		t.Fatal("un second sauvetage simultané a été accepté")
	}
	asides := globAside(place.Root)
	if len(asides) != 1 || !strings.Contains(err.Error(), asides[0]) {
		t.Fatalf("mise de côté = %v, erreur = %v", asides, err)
	}
	first := asides[0]
	assertOriginalIntact(t, first)
	if status := startup.get(); status.Phase != PhaseStartupError || !strings.Contains(status.Error, first) {
		t.Fatalf("statut = %+v", status)
	}
	if app.databaseOpen() {
		t.Fatal("base ouverte après un échec")
	}
	// 2. The rescue again: nothing left to set aside (pgdata already moved),
	// a fresh cluster is created and the snapshot restored.
	rescueAfterSetAside = nil
	status, err := app.RescueDatabaseFromSnapshot(snapshot.Name, true)
	if err != nil {
		t.Fatal(err)
	}
	if status.Phase != PhaseStartupReady || !app.databaseOpen() {
		t.Fatalf("statut après sauvetage = %+v", status)
	}
	employees, periods, err := app.store.SnapshotCounts(ctx)
	if err != nil || employees != snapshot.Employees || periods != snapshot.Periods || employees == 0 {
		t.Fatalf("données restaurées = %d salariés, %d mois (attendu %d, %d) / %v", employees, periods, snapshot.Employees, snapshot.Periods, err)
	}
	if asides := globAside(place.Root); len(asides) != 1 || asides[0] != first {
		t.Fatalf("mises de côté = %v", asides)
	}
	assertOriginalIntact(t, first)

	// 3. The new base fails later: a rescue sets it aside in turn, next to
	// the first one, and restores again.
	app.pgWatchdog.Stop()
	app.dbMu.Lock()
	opened := app.store
	app.store = nil
	app.dbMu.Unlock()
	_ = opened.Close()
	stopClusterAt(place.Root)
	failStartup(t)
	if _, err := app.RescueDatabaseFromSnapshot(snapshot.Name, true); err != nil {
		t.Fatal(err)
	}
	if asides := globAside(place.Root); len(asides) != 2 {
		t.Fatalf("mises de côté = %v", asides)
	}
	assertOriginalIntact(t, first)
	if employees, _, err := app.store.SnapshotCounts(ctx); err != nil || employees != snapshot.Employees {
		t.Fatalf("seconde restauration = %d / %v", employees, err)
	}
	// Nothing else to rescue: the database is open.
	failStartup(t)
	if _, err := app.RescueDatabaseFromSnapshot(snapshot.Name, true); err == nil {
		t.Fatal("sauvetage d'une base ouverte")
	}
}
