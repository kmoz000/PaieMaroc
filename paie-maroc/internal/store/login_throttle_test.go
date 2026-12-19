package store_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

const throttlePassword = "mot de passe robuste"

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func throttledStore(t *testing.T, dsn string) (*store.Store, *fakeClock) {
	t.Helper()
	database, err := store.Open(dsn)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	clock := &fakeClock{now: time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)}
	store.SetLoginClockForTest(database, clock.Now)
	return database, clock
}

func seedAdmin(t *testing.T, database *store.Store) auth.User {
	t.Helper()
	admin, err := database.CreateInitialAdmin(context.Background(), auth.CreateInput{
		Username: "admin.paie", DisplayName: "Admin Paie", Password: throttlePassword,
	})
	if err != nil {
		t.Fatalf("CreateInitialAdmin() error = %v", err)
	}
	return admin
}

func wantLocked(t *testing.T, err error, wait time.Duration, started bool) {
	t.Helper()
	var locked *auth.LockedError
	if !errors.As(err, &locked) || !errors.Is(err, auth.ErrTooManyAttempts) {
		t.Fatalf("error = %v, want *auth.LockedError", err)
	}
	if locked.Started != started || locked.Wait > wait || locked.Wait < wait-time.Second {
		t.Fatalf("lock = %+v, want wait %v started %v", locked, wait, started)
	}
	if !strings.Contains(err.Error(), "trop de tentatives de connexion : réessayez dans ") {
		t.Fatalf("message = %q", err.Error())
	}
}

func TestLoginLockoutPerUsernameExponentialAndCleared(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database, clock := throttledStore(t, pgtest.DSN(t))
	seedAdmin(t, database)

	for i := 1; i < 5; i++ {
		if _, err := database.Authenticate(ctx, "admin.paie", "mauvais mot de passe"); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Fatalf("failure %d: error = %v, want ErrInvalidCredentials", i, err)
		}
	}
	_, err := database.Authenticate(ctx, "admin.paie", "mauvais mot de passe")
	wantLocked(t, err, 30*time.Second, true)
	// Locked: even the right password is refused, and the refusal is not counted.
	_, err = database.Authenticate(ctx, "ADMIN.PAIE ", throttlePassword)
	wantLocked(t, err, 30*time.Second, false)
	clock.Advance(10 * time.Second)
	_, err = database.Authenticate(ctx, "admin.paie", throttlePassword)
	wantLocked(t, err, 20*time.Second, false)

	// After the lock, the next failure doubles it (6th failure: 60 s).
	clock.Advance(21 * time.Second)
	_, err = database.Authenticate(ctx, "admin.paie", "mauvais mot de passe")
	wantLocked(t, err, 60*time.Second, true)

	// A correct login clears the counter: four more failures stay unlocked.
	clock.Advance(61 * time.Second)
	if _, err := database.Authenticate(ctx, "admin.paie", throttlePassword); err != nil {
		t.Fatalf("Authenticate() after lock = %v", err)
	}
	for i := 1; i < 5; i++ {
		if _, err := database.Authenticate(ctx, "admin.paie", "mauvais mot de passe"); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Fatalf("after success, failure %d: error = %v", i, err)
		}
	}
	// Failures are forgotten after an hour without any.
	clock.Advance(61 * time.Minute)
	if _, err := database.Authenticate(ctx, "admin.paie", "mauvais mot de passe"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("after the window: error = %v, want ErrInvalidCredentials", err)
	}
}

func TestLoginLockCapIsFifteenMinutes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database, clock := throttledStore(t, pgtest.DSN(t))
	var err error
	for i := 1; i <= 12; i++ {
		_, err = database.Authenticate(ctx, "inconnu.zz", "nimporte quoi")
		var locked *auth.LockedError
		if errors.As(err, &locked) {
			clock.Advance(locked.Wait + time.Second)
		}
	}
	wantLocked(t, err, 15*time.Minute, true)
}

func TestLoginUnknownUsernameSameErrorDummyCostAndLock(t *testing.T) {
	// Not parallel: counts auth.PerformDummyVerification calls.
	ctx := context.Background()
	database, _ := throttledStore(t, pgtest.DSN(t))
	seedAdmin(t, database)

	before := auth.DummyVerifications()
	_, unknownErr := database.Authenticate(ctx, "personne", throttlePassword)
	if auth.DummyVerifications() != before+1 {
		t.Fatalf("unknown username did not run the dummy Argon2id verification")
	}
	before = auth.DummyVerifications()
	_, wrongErr := database.Authenticate(ctx, "admin.paie", "mauvais mot de passe")
	if auth.DummyVerifications() != before {
		t.Fatalf("known username ran the dummy verification instead of the real one")
	}
	if unknownErr == nil || wrongErr == nil || unknownErr.Error() != wrongErr.Error() || !errors.Is(unknownErr, auth.ErrInvalidCredentials) {
		t.Fatalf("errors differ: unknown %v, wrong password %v", unknownErr, wrongErr)
	}
	// Unknown usernames are locked exactly like known ones (no enumeration),
	// and locking one username leaves the others alone.
	for i := 2; i < 5; i++ {
		_, _ = database.Authenticate(ctx, "personne", "x")
	}
	_, err := database.Authenticate(ctx, "personne", "x")
	wantLocked(t, err, 30*time.Second, true)
	if _, err := database.Authenticate(ctx, "admin.paie", throttlePassword); err != nil {
		t.Fatalf("other username affected by the lock: %v", err)
	}
}

func TestLoginGlobalLockAcrossUsernames(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database, clock := throttledStore(t, pgtest.DSN(t))
	seedAdmin(t, database)
	var err error
	for i := 1; i <= 30; i++ {
		_, err = database.Authenticate(ctx, fmt.Sprintf("essai%02d", i), "x")
	}
	wantLocked(t, err, 30*time.Second, true)
	_, err = database.Authenticate(ctx, "admin.paie", throttlePassword)
	wantLocked(t, err, 30*time.Second, false)
	// A success does not reset the global counter: the next failure doubles.
	clock.Advance(31 * time.Second)
	if _, err := database.Authenticate(ctx, "admin.paie", throttlePassword); err != nil {
		t.Fatalf("Authenticate() after global lock = %v", err)
	}
	_, err = database.Authenticate(ctx, "essai99", "x")
	wantLocked(t, err, 60*time.Second, true)
}

func TestLoginLockPersistsAcrossReopen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dsn := pgtest.DSN(t)
	first, clock := throttledStore(t, dsn)
	clock.Advance(time.Now().UTC().Sub(clock.Now())) // real time: the reopened store reads the real clock
	seedAdmin(t, first)
	for i := 0; i < 5; i++ {
		_, _ = first.Authenticate(ctx, "admin.paie", "mauvais mot de passe")
	}
	_ = first.Close()
	reopened, err := store.Open(dsn)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	_, err = reopened.Authenticate(ctx, "admin.paie", throttlePassword)
	var locked *auth.LockedError
	if !errors.As(err, &locked) || locked.Wait < 20*time.Second {
		t.Fatalf("after reopen: error = %v, want the lock kept", err)
	}
}

func TestAdminPasswordResetUnlocksAndAuditRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database, _ := throttledStore(t, pgtest.DSN(t))
	admin := seedAdmin(t, database)
	manager, err := database.CreateUser(ctx, admin.ID, auth.CreateInput{
		Username: "gestion.paie", DisplayName: "Gestion Paie", Password: throttlePassword, Role: auth.RoleManager,
	})
	if err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
	_, _ = database.Authenticate(ctx, "inconnu.zz", "Secret-Tape-Dans-Le-Champ")
	for i := 0; i < 5; i++ {
		_, err = database.Authenticate(ctx, "gestion.paie", "mauvais mot de passe")
	}
	wantLocked(t, err, 30*time.Second, true)
	if err := database.ResetUserPassword(ctx, admin.ID, manager.ID, "nouveau mot de passe sûr"); err != nil {
		t.Fatalf("ResetUserPassword() error = %v", err)
	}
	if _, err := database.Authenticate(ctx, "gestion.paie", "nouveau mot de passe sûr"); err != nil {
		t.Fatalf("Authenticate() after the administrator reset = %v", err)
	}

	entries, err := database.ListChangeLogEntries(ctx, store.ChangeLogFilter{Kind: "auth."})
	if err != nil {
		t.Fatalf("ListChangeLogEntries() error = %v", err)
	}
	counts := map[string]int{}
	for _, entry := range entries {
		counts[entry.Kind+"|"+entry.EntityID]++
		joined := entry.EntityID + entry.AuthorLabel + entry.Summary
		if strings.Contains(joined, "inconnu.zz") || strings.Contains(joined, "Secret") || strings.Contains(joined, "mauvais") {
			t.Fatalf("audit row leaks typed input: %+v", entry)
		}
	}
	want := map[string]int{"auth.login.failed|": 1, "auth.login.failed|gestion.paie": 4, "auth.lockout|gestion.paie": 1}
	for key, n := range want {
		if counts[key] != n {
			t.Fatalf("audit counts = %v, want %v", counts, want)
		}
	}
}
