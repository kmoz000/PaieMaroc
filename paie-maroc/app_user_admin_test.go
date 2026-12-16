package main

import (
	"errors"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// An account given a temporary password by the main administrator can do
// nothing but choose its own password.
func TestTemporaryPasswordMustBeChangedFirst(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.site", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	temporary, _ := auth.GenerateTemporaryPassword()
	hash, _ := auth.HashPassword(temporary)
	if _, err := app.store.ApplyUserCommand(app.ctx, store.UserCommand{CommandID: "x", TargetKid: "k", Op: store.UserOpUpsert,
		Username: "paie.casa", DisplayName: "Paie", Role: auth.RoleManager, Enabled: true, PasswordHash: hash}, "main", "Siège"); err != nil {
		t.Fatal(err)
	}
	state, err := app.Login("paie.casa", temporary)
	if err != nil || !state.User.MustChangePassword {
		t.Fatalf("login = %+v, %v", state, err)
	}
	if _, err := app.ListPeriods(); !errors.Is(err, errMustChangePassword) {
		t.Fatalf("ListPeriods before change = %v", err)
	}
	if auth, err := app.GetAuthState(); err != nil || !auth.Authenticated || !auth.User.MustChangePassword {
		t.Fatalf("auth state = %+v, %v", auth, err)
	}
	state, err = app.ChangeOwnPassword(temporary, "mon propre mot de passe")
	if err != nil || state.User.MustChangePassword {
		t.Fatalf("change = %+v, %v", state, err)
	}
	if _, err := app.ListPeriods(); err != nil {
		t.Fatalf("ListPeriods after change = %v", err)
	}
}

// Without a sync group (or on a joined site) nobody is the main administrator.
func TestCrossSiteUserAdminNeedsTheMainInstance(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.site", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	view, err := app.RelayUserDirectory()
	if err != nil || view.IsMain || view.Reason == "" {
		t.Fatalf("view = %+v, %v", view, err)
	}
	if _, err := app.RelayUserCommand(RemoteUserInput{TargetKid: "k", Op: "reset", Username: "x"}); !errors.Is(err, errNotMainInstance) {
		t.Fatalf("command = %v", err)
	}
}

// « Préparer la paie » adds existing collaborateurs only, within the user's sites.
func TestAddEmployeesToPeriodRespectsSites(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	const password = "phrase secrète robuste"
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: password}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreatePeriod(store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	casa := payroll.Employee{ID: "EMP-0002", FirstName: "Omar", LastName: "Chraibi", CIN: "AB654321",
		RIB: "011780000012345678901393", DaysWorked: 26, GrossCentimes: 500_000, SiteID: "SITE-02"}
	if _, err := app.SaveEmployee(casa); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreateUser(auth.CreateInput{Username: "paie.rabat", DisplayName: "Rabat", Password: password,
		Role: auth.RoleManager, SiteIDs: []string{"SITE-01"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Login("paie.rabat", password); err != nil {
		t.Fatal(err)
	}
	if _, err := app.AddEmployeesToPeriod("2026-10", []string{"EMP-0002"}); !errors.Is(err, errSiteRestricted) {
		t.Fatalf("foreign site = %v", err)
	}
	if _, err := app.AddEmployeesToPeriod("2026-10", []string{"NOBODY"}); err == nil {
		t.Fatal("unknown collaborateur accepted")
	}
	if _, err := app.Login("admin.paie", password); err != nil {
		t.Fatal(err)
	}
	if added, err := app.AddEmployeesToPeriod("2026-10", []string{"EMP-0002"}); err != nil || added != 1 {
		t.Fatalf("added = %d, %v", added, err)
	}
}
