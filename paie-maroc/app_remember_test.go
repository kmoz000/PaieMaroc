package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/remembervault"
)

const rememberTestPassword = "phrase secrète robuste"

// newRememberApp is a window App with its own data folder and an admin.
func newRememberApp(t *testing.T) *App {
	t.Helper()
	app := newTestApp(t)
	app.dbAppDir = t.TempDir()
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: rememberTestPassword}); err != nil {
		t.Fatal(err)
	}
	app.Logout()
	return app
}

// restarted is the same installation after a restart: same base and data
// folder, no session in memory.
func restarted(app *App) *App {
	return &App{appCore: &appCore{ctx: context.Background(), store: app.store, dbAppDir: app.dbAppDir}}
}

// adminOnOtherPoste signs the administrator in on another poste sharing the
// same base: signing in on this poste would already drop its remembered token.
func adminOnOtherPoste(t *testing.T, app *App) *App {
	t.Helper()
	admin := &App{appCore: &appCore{ctx: context.Background(), store: app.store, dbAppDir: t.TempDir()}}
	if _, err := admin.Login("admin.paie", rememberTestPassword); err != nil {
		t.Fatal(err)
	}
	return admin
}

func tokenFile(app *App) string { return filepath.Join(app.dbAppDir, remembervault.FileName) }

func requireRestored(t *testing.T, app *App, want bool) {
	t.Helper()
	state, err := restarted(app).GetAuthState()
	if err != nil {
		t.Fatal(err)
	}
	if state.Authenticated != want {
		t.Fatalf("restored = %v, want %v", state.Authenticated, want)
	}
	if _, statErr := os.Stat(tokenFile(app)); want != (statErr == nil) {
		t.Fatalf("token file present = %v after restored = %v", statErr == nil, want)
	}
}

func TestRememberRestoresTheSessionAfterARestart(t *testing.T) {
	t.Parallel()
	app := newRememberApp(t)
	if _, err := app.LoginRemember("admin.paie", rememberTestPassword, true); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(tokenFile(app))
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(tokenFile(app)); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("token file mode %v", info.Mode().Perm())
	}
	sessions, err := app.ListRememberedSessions()
	if err != nil || len(sessions) != 1 {
		t.Fatalf("sessions: %+v %v", sessions, err)
	}
	if strings.Contains(strings.ToLower(strings.Join([]string{sessions[0].DeviceName, sessions[0].Username}, " ")), string(raw)) {
		t.Fatal("the token must never be listed")
	}
	requireRestored(t, app, true)
	requireRestored(t, app, true) // still valid on the next start
}

func TestLoginWithoutRememberKeepsNothing(t *testing.T) {
	t.Parallel()
	app := newRememberApp(t)
	if _, err := app.Login("admin.paie", rememberTestPassword); err != nil {
		t.Fatal(err)
	}
	requireRestored(t, app, false)
	// Unchecked after a remembered login: the earlier token is dropped.
	if _, err := app.LoginRemember("admin.paie", rememberTestPassword, true); err != nil {
		t.Fatal(err)
	}
	if _, err := app.LoginRemember("admin.paie", rememberTestPassword, false); err != nil {
		t.Fatal(err)
	}
	requireRestored(t, app, false)
}

func TestRememberInvalidation(t *testing.T) {
	t.Parallel()
	cases := map[string]func(t *testing.T, app *App, user auth.User){
		"logout": func(t *testing.T, app *App, user auth.User) { app.Logout() },
		"own password changed": func(t *testing.T, app *App, user auth.User) {
			if _, err := app.ChangeOwnPassword(rememberTestPassword+"!", "autre phrase secrète"); err != nil {
				t.Fatal(err)
			}
		},
		"password reset by the admin": func(t *testing.T, app *App, user auth.User) {
			admin := adminOnOtherPoste(t, app)
			if err := admin.ResetUserPassword(user.ID, "nouvelle phrase secrète"); err != nil {
				t.Fatal(err)
			}
		},
		"paused": func(t *testing.T, app *App, user auth.User) {
			admin := adminOnOtherPoste(t, app)
			if err := admin.SetUserPaused(user.ID, true); err != nil {
				t.Fatal(err)
			}
		},
		"disabled": func(t *testing.T, app *App, user auth.User) {
			admin := adminOnOtherPoste(t, app)
			if err := admin.SetUserEnabled(user.ID, false); err != nil {
				t.Fatal(err)
			}
		},
		"deleted": func(t *testing.T, app *App, user auth.User) {
			admin := adminOnOtherPoste(t, app)
			if err := admin.DeleteUser(user.ID); err != nil {
				t.Fatal(err)
			}
		},
		"revoked by the admin": func(t *testing.T, app *App, user auth.User) {
			admin := adminOnOtherPoste(t, app)
			// The admin's own login (unchecked) does not touch another user's.
			sessions, err := admin.ListRememberedSessions()
			if err != nil || len(sessions) != 1 || sessions[0].UserID != user.ID {
				t.Fatalf("sessions: %+v %v", sessions, err)
			}
			if err := admin.RevokeRememberedSession(sessions[0].ID); err != nil {
				t.Fatal(err)
			}
		},
		"base reset to zero": func(t *testing.T, app *App, user auth.User) {
			if err := app.store.ResetToZero(app.ctx); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, invalidate := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			app := newRememberApp(t)
			if _, err := app.Login("admin.paie", rememberTestPassword); err != nil {
				t.Fatal(err)
			}
			user, err := app.CreateUser(auth.CreateInput{Username: "salma.rh", DisplayName: "Salma", Password: rememberTestPassword, Role: "manager"})
			if err != nil {
				t.Fatal(err)
			}
			// Out of the temporary password first (a remembered login needs it).
			if err := app.store.ChangeOwnPassword(app.ctx, user.ID, rememberTestPassword, rememberTestPassword+"!"); err != nil {
				t.Fatal(err)
			}
			app.Logout()
			if _, err := app.LoginRemember("salma.rh", rememberTestPassword+"!", true); err != nil {
				t.Fatal(err)
			}
			invalidate(t, app, user)
			restored, err := restarted(app).GetAuthState()
			if err != nil {
				t.Fatal(err)
			}
			if restored.Authenticated {
				t.Fatalf("%s: the remembered session must end", name)
			}
			if _, err := os.Stat(tokenFile(app)); err == nil {
				t.Fatalf("%s: token file left on disk", name)
			}
		})
	}
}

func TestRememberKeepsTheTokenWhenTheDatabaseFails(t *testing.T) {
	t.Parallel()
	app := newRememberApp(t)
	if _, err := app.LoginRemember("admin.paie", rememberTestPassword, true); err != nil {
		t.Fatal(err)
	}
	app.setSession(0)
	_ = app.store.Close()
	if _, err := restarted(app).restoreRememberedSession(); err == nil {
		t.Fatal("a closed database must be reported, not taken for a logout")
	}
	if _, err := os.Stat(tokenFile(app)); err != nil {
		t.Fatal("a database error must keep the token")
	}
}

func TestRememberTamperedTokenFile(t *testing.T) {
	t.Parallel()
	app := newRememberApp(t)
	if _, err := app.LoginRemember("admin.paie", rememberTestPassword, true); err != nil {
		t.Fatal(err)
	}
	// Tampered through the vault: the file itself is encrypted on Windows, so
	// flipping a byte there may only touch base64 padding bits.
	vault := remembervault.Vault{Dir: app.dbAppDir}
	token, err := vault.Load()
	if err != nil || token == "" {
		t.Fatalf("token: %q %v", token, err)
	}
	last := token[len(token)-1]
	tampered := token[:len(token)-1] + map[bool]string{true: "B", false: "A"}[last == 'A']
	if err := vault.Save(tampered); err != nil {
		t.Fatal(err)
	}
	requireRestored(t, app, false)
	// The genuine token died with the tampered attempt.
	if err := vault.Save(token); err != nil {
		t.Fatal(err)
	}
	requireRestored(t, app, false)
}

func TestRememberIsWindowOnly(t *testing.T) {
	t.Parallel()
	app := newRememberApp(t)
	if _, err := app.LoginRemember("admin.paie", rememberTestPassword, true); err != nil {
		t.Fatal(err)
	}
	admin, err := app.store.GetUser(app.ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	view := &App{appCore: restarted(app).appCore, principal: &admin}
	if ok, err := view.restoreRememberedSession(); ok || err != nil {
		t.Fatalf("MCP view restored a session: %v %v", ok, err)
	}
	for _, name := range []string{"LoginRemember", "ListRememberedSessions", "RevokeRememberedSession"} {
		if mcpMethodScopes[name] != mcpExcluded {
			t.Errorf("%s must stay out of MCP", name)
		}
	}
}
