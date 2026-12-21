package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/remembervault"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/usererr"
)

// « Rester connecté »: a remembered login restores the session at the next
// start without the password. The token is in the data folder
// (internal/remembervault), its hash in remembered_sessions
// (internal/store/remembered_sessions.go). Window only: MCP never sees it,
// and the token value is never logged.

// rememberMu keeps the restore single-flight (GetAuthState may be called
// twice at start-up).
var rememberMu sync.Mutex

// rememberNow is the clock of the feature (tests move it).
var rememberNow = time.Now

func (app *App) rememberVault() remembervault.Vault {
	return remembervault.Vault{Dir: app.dbAppDir, Keychain: rememberKeychain()}
}

// rememberDevice identifies this installation: the host and its data folder.
func (app *App) rememberDevice() (id, name string) {
	host, _ := os.Hostname()
	sum := sha256.Sum256([]byte(strings.ToLower(host) + "\x00" + strings.ToLower(app.dbAppDir)))
	return hex.EncodeToString(sum[:16]), host
}

// LoginRemember signs in like Login; with remember, this device stays signed
// in (« Rester connecté ») until logout, expiry or any change of the account.
func (app *App) LoginRemember(username, password string, remember bool) (AuthState, error) {
	return app.login(username, password, remember)
}

func (app *App) login(username, password string, remember bool) (AuthState, error) {
	if err := app.ready(); err != nil {
		return AuthState{}, err
	}
	user, err := app.store.Authenticate(app.ctx, username, password)
	if err != nil {
		return AuthState{}, err
	}
	app.store.RecordLoginSuccess(app.ctx, user) // journal « auth.login » (login_throttle.go)
	// Opens the session; one session per group account across the group: the
	// other postes end theirs.
	app.openGroupSession(user.ID, user.Username, time.Now(), app.principal == nil)
	if app.principal == nil {
		app.forgetLocalRemembered()
		if remember && !user.MustChangePassword {
			app.rememberLogin(user.ID)
		} else if err := app.store.RevokeRememberedSessionsForUser(app.ctx, user.ID); err != nil {
			// One session per user: a new login ends the other remembered ones.
			log.Printf("rester connecté: révocation pour le compte %d: %v", user.ID, err)
		}
	}
	return AuthState{Authenticated: true, User: &user}, nil
}

// rememberLogin issues and stores the token; a failure only costs the
// convenience (the login itself succeeded).
func (app *App) rememberLogin(userID int64) {
	vault := app.rememberVault()
	if vault.Dir == "" {
		return
	}
	deviceID, deviceName := app.rememberDevice()
	// Issued at the stamped time of the window session (moved past the claims
	// seen here under clock skew): a claim of another poste then revokes the
	// token exactly when it ends the session (relaySessionClaimed).
	issued := rememberNow()
	state := &app.groupSession
	state.mu.Lock()
	if state.userID == userID && state.at > issued.UnixMilli() {
		issued = time.UnixMilli(state.at)
	}
	state.mu.Unlock()
	token, err := app.store.CreateRememberedSession(app.ctx, userID, deviceID, deviceName, issued)
	if err != nil {
		log.Printf("rester connecté: création refusée pour le compte %d: %v", userID, err)
		return
	}
	if err := vault.Save(token); err != nil {
		log.Printf("rester connecté: enregistrement local impossible: %v", err)
		_ = app.store.DeleteRememberedToken(app.ctx, token)
	}
}

// forgetLocalRemembered deletes this device's token and its row (logout, new
// login). Errors are logged: the row expires or fails its checks anyway.
func (app *App) forgetLocalRemembered() {
	vault := app.rememberVault()
	token, err := vault.Load()
	if token != "" && app.store != nil {
		if err := app.store.DeleteRememberedToken(app.ctx, token); err != nil {
			log.Printf("rester connecté: suppression en base: %v", err)
		}
	}
	if token != "" || err != nil {
		if err := vault.Clear(); err != nil {
			log.Printf("rester connecté: %v", err)
		}
	}
}

// restoreRememberedSession opens the session from this device's token when
// it is still valid. A refused token is forgotten; a database error keeps it
// (PostgreSQL restarting is not a logout) and is returned.
func (app *App) restoreRememberedSession() (bool, error) {
	if app.principal != nil || app.store == nil {
		return false, nil
	}
	rememberMu.Lock()
	defer rememberMu.Unlock()
	if app.sessionStillOpen() {
		return true, nil
	}
	vault := app.rememberVault()
	token, err := vault.Load()
	if errors.Is(err, remembervault.ErrUnreadable) {
		_ = vault.Clear()
		return false, nil
	}
	if err != nil || token == "" {
		return false, nil
	}
	deviceID, _ := app.rememberDevice()
	userID, err := app.store.UseRememberedSession(app.ctx, token, deviceID, rememberNow())
	if errors.Is(err, store.ErrRememberInvalid) {
		log.Printf("rester connecté: session mémorisée refusée, écran de connexion")
		if clearErr := vault.Clear(); clearErr != nil {
			log.Printf("rester connecté: %v", clearErr)
		}
		return false, nil
	}
	if err != nil {
		if usererr.IsDatabaseUnavailable(err) {
			return false, usererr.Unreachable(err)
		}
		return false, err
	}
	// The session continues the sign-in of the token: a sign-in of this user
	// on another poste after it still ends it.
	if user, err := app.store.GetUser(app.ctx, userID); err == nil {
		opened := time.Now()
		if created, err := app.store.RememberedTokenCreatedAt(app.ctx, token); err == nil {
			opened = created
		}
		app.openGroupSession(userID, user.Username, opened, false)
	} else {
		app.setSession(userID)
	}
	return true, nil
}

// revokeRememberedFor ends the remembered sessions of a user after a change
// of password or status (the stored checks refuse them anyway).
func (app *App) revokeRememberedFor(userID int64) {
	if err := app.store.RevokeRememberedSessionsForUser(app.ctx, userID); err != nil {
		log.Printf("rester connecté: révocation pour le compte %d: %v", userID, err)
	}
}

// ListRememberedSessions lists the devices that stay signed in (administrators only; never a token).
func (app *App) ListRememberedSessions() ([]store.RememberedSession, error) {
	if _, err := app.requireAdmin(); err != nil {
		return nil, err
	}
	return app.store.ListRememberedSessions(app.ctx, rememberNow())
}

// RevokeRememberedSession ends one remembered session (administrators only): that device asks for the password at its next start.
func (app *App) RevokeRememberedSession(id int64) error {
	actor, err := app.requireAdmin()
	if err != nil {
		return err
	}
	if err := app.store.RevokeRememberedSession(app.ctx, id); err != nil {
		return err
	}
	log.Printf("rester connecté: session mémorisée %d révoquée par %s", id, actor.Username)
	return nil
}
