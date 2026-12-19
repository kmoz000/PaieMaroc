package main

import (
	"context"
	"errors"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func openLoginTestApp(t *testing.T, dsn string) *App {
	t.Helper()
	database, err := store.Open(dsn)
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return &App{appCore: &appCore{ctx: context.Background(), store: database}}
}

// Login: same error for an unknown user and a wrong password, a lock after
// repeated failures that survives a new App on the same database, the
// generic state before authentication, and the « auth.login » journal row.
func TestLoginLockoutSurvivesNewAppAndAudits(t *testing.T) {
	dsn := pgtest.DSN(t)
	app := openLoginTestApp(t, dsn)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{
		Username: "admin.paie", DisplayName: "Admin Paie", Password: "mot de passe robuste",
	}); err != nil {
		t.Fatalf("CreateInitialAdmin() error = %v", err)
	}
	if _, err := app.Login("admin.paie", "mot de passe robuste"); err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	app.Logout()
	state, err := app.GetAuthState()
	if err != nil || state.Authenticated || state.User != nil || state.SetupRequired {
		t.Fatalf("GetAuthState() after Logout = %+v, %v (must not leak a user)", state, err)
	}

	_, unknownErr := app.Login("personne", "mot de passe robuste")
	_, wrongErr := app.Login("admin.paie", "mauvais mot de passe")
	if unknownErr == nil || wrongErr == nil || unknownErr.Error() != wrongErr.Error() {
		t.Fatalf("Login errors differ: %v / %v", unknownErr, wrongErr)
	}
	for i := 0; i < 4; i++ {
		_, err = app.Login("admin.paie", "mauvais mot de passe")
	}
	if !errors.Is(err, auth.ErrTooManyAttempts) {
		t.Fatalf("5th failure: error = %v, want a lock", err)
	}

	restarted := openLoginTestApp(t, dsn)
	if _, err := restarted.Login("admin.paie", "mot de passe robuste"); !errors.Is(err, auth.ErrTooManyAttempts) {
		t.Fatalf("Login() after restart = %v, want the lock kept", err)
	}
	if state, _ := restarted.GetAuthState(); state.Authenticated || state.User != nil {
		t.Fatalf("locked login opened a session: %+v", state)
	}

	entries, err := app.store.ListChangeLogEntries(app.ctx, store.ChangeLogFilter{Kind: "auth.login"})
	if err != nil {
		t.Fatal(err)
	}
	successes := 0
	for _, entry := range entries {
		if entry.Kind == "auth.login" && entry.EntityID == "admin.paie" {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("auth.login rows = %d, want 1 (%+v)", successes, entries)
	}
}
