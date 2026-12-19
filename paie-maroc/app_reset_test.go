package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

const resetTestPassword = "phrase secrète robuste"

// resetTestApp: an admin signed in, one month with one employee, a second
// site and the snapshot runtime started (daily snapshot written). Not
// parallel: the snapshot runtime and the single-flight flag are per process.
func resetTestApp(t *testing.T) (*App, string) {
	t.Helper()
	ctx := context.Background()
	app := newTestApp(t)
	dir := t.TempDir()
	app.dbAppDir = dir
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: resetTestPassword}); err != nil {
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
	if _, err := app.store.SaveSite(ctx, store.Site{ID: "SITE-02", Name: "Agadir"}); err != nil {
		t.Fatal(err)
	}
	app.startSnapshots(ctx, app.store, dir)
	t.Cleanup(func() {
		stopSnapshots()
		snapshotState.Store(nil)
		resetRunning.Store(false)
	})
	// Let the start-up daily snapshot finish so it never races the test.
	deadline := time.Now().Add(time.Minute)
	for {
		list, _ := store.ListSnapshots(snapshotDir(dir))
		if len(list) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("pas de snapshot quotidien au démarrage")
		}
		time.Sleep(50 * time.Millisecond)
	}
	return app, dir
}

func assertResetNothingDeleted(t *testing.T, app *App) {
	t.Helper()
	ctx := context.Background()
	hasUsers, err := app.store.HasUsers(ctx)
	if err != nil || !hasUsers {
		t.Fatalf("utilisateurs supprimés: %v / %v", hasUsers, err)
	}
	periods, err := app.store.ListPeriods(ctx)
	if err != nil || len(periods) != 1 {
		t.Fatalf("périodes = %+v / %v", periods, err)
	}
	sites, err := app.store.ListSites(ctx)
	if err != nil || len(sites) != 2 {
		t.Fatalf("sites = %+v / %v", sites, err)
	}
}

func TestResetDatabaseToZeroRefusals(t *testing.T) {
	app, _ := resetTestApp(t)
	if _, err := app.ResetDatabaseToZero("mauvais mot de passe", ResetConfirmPhrase); err == nil || !strings.Contains(err.Error(), "mot de passe") {
		t.Fatalf("mauvais mot de passe = %v", err)
	}
	assertResetNothingDeleted(t, app)
	if _, err := app.ResetDatabaseToZero(resetTestPassword, "effacer toutes les données"); err == nil || !strings.Contains(err.Error(), ResetConfirmPhrase) {
		t.Fatalf("mauvaise phrase = %v", err)
	}
	if _, err := app.ResetDatabaseToZero(resetTestPassword, ""); err == nil {
		t.Fatal("phrase vide acceptée")
	}
	assertResetNothingDeleted(t, app)

	// MCP: an admin key is still refused (window only).
	mcp := &App{appCore: app.appCore, principal: &auth.User{ID: 1, Username: "admin.paie", Role: auth.RoleAdmin, Enabled: true}}
	if _, err := mcp.ResetDatabaseToZero(resetTestPassword, ResetConfirmPhrase); err == nil || !strings.Contains(err.Error(), "fenêtre") {
		t.Fatalf("MCP = %v", err)
	}
	assertResetNothingDeleted(t, app)

	// One reset at a time.
	resetRunning.Store(true)
	if _, err := app.ResetDatabaseToZero(resetTestPassword, ResetConfirmPhrase); err == nil || !strings.Contains(err.Error(), "déjà en cours") {
		t.Fatalf("deuxième remise à zéro = %v", err)
	}
	resetRunning.Store(false)
	assertResetNothingDeleted(t, app)

	// A manager (not admin) is refused even with their own password.
	if _, err := app.CreateUser(auth.CreateInput{Username: "paie.one", DisplayName: "Paie", Password: resetTestPassword, Role: auth.RoleManager}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Login("paie.one", resetTestPassword); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ResetDatabaseToZero(resetTestPassword, ResetConfirmPhrase); err == nil {
		t.Fatal("un gestionnaire a remis la base à zéro")
	}
	assertResetNothingDeleted(t, app)

	// Signed out: refused.
	app.setSession(0)
	if _, err := app.ResetDatabaseToZero(resetTestPassword, ResetConfirmPhrase); err == nil {
		t.Fatal("remise à zéro sans session")
	}
	assertResetNothingDeleted(t, app)
}

func TestResetDatabaseToZeroWithoutSnapshotRuntimeIsRefused(t *testing.T) {
	app, _ := resetTestApp(t)
	stopSnapshots()
	snapshotState.Store(nil)
	if _, err := app.ResetDatabaseToZero(resetTestPassword, ResetConfirmPhrase); err == nil || !strings.Contains(err.Error(), "snapshots") {
		t.Fatalf("sans snapshots = %v", err)
	}
	assertResetNothingDeleted(t, app)
}

func TestResetDatabaseToZeroSnapshotFailureDeletesNothing(t *testing.T) {
	app, dir := resetTestApp(t)
	// The snapshot folder replaced by a file: the safety snapshot cannot be
	// written (the manager restores the folder's mode itself, so chmod is not
	// enough).
	stopSnapshots() // no daily snapshot still writing into the folder
	snapshots := snapshotDir(dir)
	if err := os.RemoveAll(snapshots); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapshots, []byte("pas un dossier"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ResetDatabaseToZero(resetTestPassword, ResetConfirmPhrase); err == nil || !strings.Contains(err.Error(), "snapshot de sécurité") {
		t.Fatalf("snapshot impossible = %v", err)
	}
	assertResetNothingDeleted(t, app)
	if !app.sessionStillOpen() {
		t.Fatal("la session ne doit pas être fermée après un refus")
	}
	if offer, err := app.GetRestorableSnapshot(); err != nil || offer != nil {
		t.Fatalf("snapshot proposé après un refus = %+v / %v", offer, err)
	}
}

func TestResetDatabaseToZeroEmptiesAndOffersSnapshotBack(t *testing.T) {
	ctx := context.Background()
	app, dir := resetTestApp(t)
	result, err := app.ResetDatabaseToZero(resetTestPassword, "  "+ResetConfirmPhrase+" ")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Snapshot, "-remise-a-zero.") || result.Dir != snapshotDir(dir) {
		t.Fatalf("résultat = %+v", result)
	}
	if _, err := os.Stat(filepath.Join(result.Dir, result.Snapshot)); err != nil {
		t.Fatalf("fichier du snapshot: %v", err)
	}
	if app.sessionStillOpen() {
		t.Fatal("la session doit être fermée")
	}
	if hasUsers, err := app.store.HasUsers(ctx); err != nil || hasUsers {
		t.Fatalf("utilisateurs restants: %v / %v", hasUsers, err)
	}
	if hasData, err := app.store.HasData(ctx); err != nil || hasData {
		t.Fatalf("données restantes: %v / %v", hasData, err)
	}
	sites, err := app.store.ListSites(ctx)
	if err != nil || len(sites) != 1 || sites[0].ID != "SITE-01" {
		t.Fatalf("sites = %+v / %v", sites, err)
	}
	// Already empty: a second reset is refused.
	if _, err := app.ResetDatabaseToZero(resetTestPassword, ResetConfirmPhrase); err == nil {
		t.Fatal("deuxième remise à zéro sans session acceptée")
	}

	// The first-run wizard offers the snapshot back, without a session.
	offer, err := app.GetRestorableSnapshot()
	if err != nil || offer == nil || offer.Name != result.Snapshot || !offer.EmptyDatabase || offer.Employees != 1 {
		t.Fatalf("snapshot proposé = %+v / %v", offer, err)
	}
	if _, err := app.RestoreSnapshot(offer.Name); err != nil {
		t.Fatal(err)
	}
	assertResetNothingDeleted(t, app)
	if _, err := app.Login("admin.paie", resetTestPassword); err != nil {
		t.Fatalf("connexion après restauration: %v", err)
	}
	if offer, err := app.GetRestorableSnapshot(); err != nil || offer != nil {
		t.Fatalf("snapshot encore proposé = %+v / %v", offer, err)
	}
}
