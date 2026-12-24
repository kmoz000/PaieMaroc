package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
)

// Brute-force protection of Authenticate, persisted in PostgreSQL so that
// restarting the application does not reset it.
//
// Two counters are kept: one per typed username (known or not, so the answer
// never reveals whether an account exists) and one global counter across all
// usernames (password spraying). Each counter allows a few free failures, then
// locks with an exponential delay, capped so that a sole administrator is
// never locked out for long. While locked, attempts are refused before any
// password is checked and are not counted. Counters are forgotten after an
// hour without failure; a successful login clears its username counter only.
//
// The table never stores a typed username: the key is a hash of it, because
// people sometimes type their password in the username field.
const (
	loginUserFreeFailures   = 5
	loginGlobalFreeFailures = 30
	loginBaseLock           = 30 * time.Second
	loginMaxLock            = 15 * time.Minute
	loginFailureWindow      = time.Hour
	loginGlobalKey          = "*"
	loginTimeLayout         = "2006-01-02T15:04:05.000Z" // fixed width: compares as text
)

var loginThrottleSchemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS login_throttle (
		key TEXT PRIMARY KEY,
		failures INTEGER NOT NULL DEFAULT 0,
		last_failure_at TEXT NOT NULL DEFAULT '',
		locked_until TEXT NOT NULL DEFAULT ''
	)`,
}

// loginClocks lets tests move time forward per store (SetLoginClockForTest).
var loginClocks sync.Map // *Store → func() time.Time

func (store *Store) loginNow() time.Time {
	if clock, ok := loginClocks.Load(store); ok {
		return clock.(func() time.Time)().UTC()
	}
	return time.Now().UTC()
}

func loginUserKey(normalized string) string {
	sum := sha256.Sum256([]byte("radex-login|" + normalized))
	return "u:" + hex.EncodeToString(sum[:16])
}

// loginLockFor is the lock earned by the n-th consecutive failure.
func loginLockFor(failures, free int) time.Duration {
	if failures < free {
		return 0
	}
	lock := loginBaseLock
	for i := free; i < failures && lock < loginMaxLock; i++ {
		lock *= 2
	}
	if lock > loginMaxLock {
		lock = loginMaxLock
	}
	return lock
}

// checkLoginLock returns a *auth.LockedError while the username or every login is locked.
func (store *Store) checkLoginLock(ctx context.Context, normalized string) error {
	var until string
	err := store.q().QueryRowContext(ctx, `SELECT COALESCE(MAX(locked_until), '') FROM login_throttle
		WHERE key IN (?, ?)`, loginUserKey(normalized), loginGlobalKey).Scan(&until)
	if err != nil {
		return fmt.Errorf("lecture des tentatives de connexion: %w", err)
	}
	if until == "" {
		return nil
	}
	end, err := time.Parse(loginTimeLayout, until)
	if err != nil {
		return nil
	}
	if wait := end.Sub(store.loginNow()); wait > 0 {
		return &auth.LockedError{Wait: wait}
	}
	return nil
}

// recordLoginFailure counts one failed attempt for the username and globally.
// It returns a *auth.LockedError when this failure starts a lock.
func (store *Store) recordLoginFailure(ctx context.Context, normalized string) error {
	now := store.loginNow()
	stamp := now.Format(loginTimeLayout)
	stale := now.Add(-loginFailureWindow).Format(loginTimeLayout)
	var longest time.Duration
	for _, counter := range []struct {
		key  string
		free int
	}{{loginUserKey(normalized), loginUserFreeFailures}, {loginGlobalKey, loginGlobalFreeFailures}} {
		var failures int
		// One atomic upsert: concurrent failures each get their own count.
		if err := store.q().QueryRowContext(ctx, `INSERT INTO login_throttle (key, failures, last_failure_at)
			VALUES (?, 1, ?)
			ON CONFLICT (key) DO UPDATE SET
				failures = CASE WHEN login_throttle.last_failure_at < ? THEN 1 ELSE login_throttle.failures + 1 END,
				last_failure_at = excluded.last_failure_at
			RETURNING failures`, counter.key, stamp, stale).Scan(&failures); err != nil {
			return fmt.Errorf("enregistrement de la tentative de connexion: %w", err)
		}
		lock := loginLockFor(failures, counter.free)
		if lock == 0 {
			continue
		}
		until := now.Add(lock).Format(loginTimeLayout)
		if _, err := store.q().ExecContext(ctx, `UPDATE login_throttle SET locked_until = ?
			WHERE key = ? AND locked_until < ?`, until, counter.key, until); err != nil {
			return fmt.Errorf("verrouillage des connexions: %w", err)
		}
		if lock > longest {
			longest = lock
		}
	}
	// Keep the table small: forget counters idle for an hour and unlocked.
	if _, err := store.q().ExecContext(ctx, `DELETE FROM login_throttle
		WHERE last_failure_at < ? AND locked_until < ?`, stale, stamp); err != nil {
		log.Printf("connexion: purge des tentatives: %v", err)
	}
	if longest > 0 {
		return &auth.LockedError{Wait: longest, Started: true}
	}
	return nil
}

// clearLoginFailures forgets the failures of one username (successful login,
// administrator reset of the password). The global counter only decays.
func (store *Store) clearLoginFailures(ctx context.Context, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, normalized string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM login_throttle WHERE key = ?`, loginUserKey(normalized)); err != nil {
		return fmt.Errorf("remise à zéro des tentatives de connexion: %w", err)
	}
	return nil
}

// auditLoginFailure writes a metadata-only row to the local change log
// (Paramètres › Modifications). The typed username is written only when it is
// an existing account, never free text (it may be a mistyped password).
func (store *Store) auditLoginFailure(ctx context.Context, knownUsername string, failure error) {
	kind, summary := "auth.login.failed", "Échec de connexion : identifiant ou mot de passe incorrect"
	var locked *auth.LockedError
	if errors.As(failure, &locked) {
		kind, summary = "auth.lockout", "Connexions verrouillées après des échecs répétés ("+auth.FormatWait(locked.Wait)+")"
	}
	label := knownUsername
	if label == "" {
		label = "identifiant inconnu"
	}
	if err := store.RecordChangeLog(ctx, ChangeLogEntry{
		Origin: ChangeLogLocal, Kind: kind, EntityID: knownUsername, AuthorLabel: label, Summary: summary,
	}); err != nil {
		log.Printf("connexion: journal: %v", err)
	}
}

// RecordLoginSuccess writes the « auth.login » row of the local change log.
func (store *Store) RecordLoginSuccess(ctx context.Context, user auth.User) {
	if err := store.RecordChangeLog(ctx, ChangeLogEntry{
		Origin: ChangeLogLocal, Kind: "auth.login", EntityID: user.Username, AuthorLabel: user.DisplayName,
		Summary: "Connexion réussie",
	}); err != nil {
		log.Printf("connexion: journal: %v", err)
	}
}
