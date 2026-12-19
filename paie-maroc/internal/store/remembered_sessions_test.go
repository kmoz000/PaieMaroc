package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
)

func openRememberStore(t *testing.T) (*Store, auth.User) {
	t.Helper()
	db, err := Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	admin, err := db.CreateInitialAdmin(context.Background(), auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: "phrase secrète robuste"})
	if err != nil {
		t.Fatal(err)
	}
	return db, admin
}

func TestRememberedSessionStoresOnlyAHash(t *testing.T) {
	ctx := context.Background()
	db, admin := openRememberStore(t)
	now := time.Now()
	token, err := db.CreateRememberedSession(ctx, admin.ID, "dev-1", "Mac", now)
	if err != nil {
		t.Fatal(err)
	}
	_, secret, ok := parseRememberToken(token)
	if !ok || !strings.HasPrefix(token, RememberTokenPrefix) || len(secret) < 40 {
		t.Fatalf("token shape: ok=%v", ok)
	}
	var verifier, stamp string
	if err := db.db.QueryRowContext(ctx, `SELECT verifier_hash, user_stamp FROM remembered_sessions WHERE user_id = $1`, admin.ID).Scan(&verifier, &stamp); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(verifier, secret) || strings.Contains(stamp, secret) || verifier != hashRememberSecret(secret) {
		t.Fatal("the table must hold the SHA-256 of the secret, never the secret")
	}
	userID, err := db.UseRememberedSession(ctx, token, "dev-1", now.Add(time.Hour))
	if err != nil || userID != admin.ID {
		t.Fatalf("use: %d %v", userID, err)
	}
	list, err := db.ListRememberedSessions(ctx, now)
	if err != nil || len(list) != 1 || list[0].UserID != admin.ID || list[0].DeviceName != "Mac" {
		t.Fatalf("list: %+v %v", list, err)
	}
}

func TestRememberedSessionRefusals(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	cases := map[string]func(t *testing.T, db *Store, admin auth.User, token string) (string, string, time.Time){
		"tampered secret": func(t *testing.T, db *Store, admin auth.User, token string) (string, string, time.Time) {
			last := token[len(token)-1]
			swap := byte('A')
			if last == 'A' {
				swap = 'B'
			}
			return token[:len(token)-1] + string(swap), "dev-1", now
		},
		"other device": func(t *testing.T, db *Store, admin auth.User, token string) (string, string, time.Time) {
			return token, "dev-2", now
		},
		"sliding expiry": func(t *testing.T, db *Store, admin auth.User, token string) (string, string, time.Time) {
			return token, "dev-1", now.Add(RememberSlidingTTL + time.Minute)
		},
		"password reset": func(t *testing.T, db *Store, admin auth.User, token string) (string, string, time.Time) {
			if _, err := db.db.ExecContext(ctx, `UPDATE users SET password_hash = 'autre' WHERE id = $1`, admin.ID); err != nil {
				t.Fatal(err)
			}
			return token, "dev-1", now
		},
		"temporary password": func(t *testing.T, db *Store, admin auth.User, token string) (string, string, time.Time) {
			if _, err := db.db.ExecContext(ctx, `UPDATE users SET must_change_password = 1 WHERE id = $1`, admin.ID); err != nil {
				t.Fatal(err)
			}
			return token, "dev-1", now
		},
		"paused": func(t *testing.T, db *Store, admin auth.User, token string) (string, string, time.Time) {
			if _, err := db.db.ExecContext(ctx, `UPDATE users SET paused = 1 WHERE id = $1`, admin.ID); err != nil {
				t.Fatal(err)
			}
			return token, "dev-1", now
		},
		"disabled": func(t *testing.T, db *Store, admin auth.User, token string) (string, string, time.Time) {
			if _, err := db.db.ExecContext(ctx, `UPDATE users SET enabled = 0 WHERE id = $1`, admin.ID); err != nil {
				t.Fatal(err)
			}
			return token, "dev-1", now
		},
		"revoked": func(t *testing.T, db *Store, admin auth.User, token string) (string, string, time.Time) {
			if err := db.RevokeRememberedSessionsForUser(ctx, admin.ID); err != nil {
				t.Fatal(err)
			}
			return token, "dev-1", now
		},
		"malformed": func(t *testing.T, db *Store, admin auth.User, token string) (string, string, time.Time) {
			return "rxs_abc", "dev-1", now
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			db, admin := openRememberStore(t)
			token, err := db.CreateRememberedSession(ctx, admin.ID, "dev-1", "Mac", now)
			if err != nil {
				t.Fatal(err)
			}
			use, device, at := mutate(t, db, admin, token)
			if _, err := db.UseRememberedSession(ctx, use, device, at); !errors.Is(err, ErrRememberInvalid) {
				t.Fatalf("got %v, want ErrRememberInvalid", err)
			}
			if name == "malformed" {
				return
			}
			// A refused token is gone for good, even if the cause is undone.
			if _, err := db.db.ExecContext(ctx, `UPDATE users SET paused = 0, enabled = 1, must_change_password = 0 WHERE id = $1`, admin.ID); err != nil {
				t.Fatal(err)
			}
			var count int
			_ = db.db.QueryRowContext(ctx, `SELECT count(*) FROM remembered_sessions`).Scan(&count)
			if count != 0 {
				t.Fatalf("%d row(s) left after a refusal", count)
			}
		})
	}
}

func TestRememberedSessionExpiryIsSlidingAndCapped(t *testing.T) {
	ctx := context.Background()
	db, admin := openRememberStore(t)
	start := time.Now().UTC()
	token, err := db.CreateRememberedSession(ctx, admin.ID, "dev-1", "Mac", start)
	if err != nil {
		t.Fatal(err)
	}
	// Used every 25 days: the 30-day window slides, until the 90-day cap.
	at := start
	for range 3 {
		at = at.Add(25 * 24 * time.Hour)
		if _, err := db.UseRememberedSession(ctx, token, "dev-1", at); err != nil {
			t.Fatalf("use at day %v: %v", at.Sub(start).Hours()/24, err)
		}
	}
	var expires string
	_ = db.db.QueryRowContext(ctx, `SELECT expires_at FROM remembered_sessions`).Scan(&expires)
	if expires != start.Add(RememberMaxTTL).Format(time.RFC3339) {
		t.Fatalf("expires_at = %s, want the 90-day cap", expires)
	}
	if _, err := db.UseRememberedSession(ctx, token, "dev-1", start.Add(RememberMaxTTL+time.Second)); !errors.Is(err, ErrRememberInvalid) {
		t.Fatalf("past the cap: %v", err)
	}
}

func TestRememberedSessionOnePerUserAndGoneWithTheBase(t *testing.T) {
	ctx := context.Background()
	db, admin := openRememberStore(t)
	now := time.Now()
	first, err := db.CreateRememberedSession(ctx, admin.ID, "dev-1", "Mac", now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := db.CreateRememberedSession(ctx, admin.ID, "dev-2", "PC", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UseRememberedSession(ctx, first, "dev-1", now); !errors.Is(err, ErrRememberInvalid) {
		t.Fatalf("a newer login must end the older remembered session: %v", err)
	}
	if _, err := db.UseRememberedSession(ctx, second, "dev-2", now); err != nil {
		t.Fatal(err)
	}
	// Reset to zero (like restore) truncates users … CASCADE: tokens follow.
	if err := db.ResetToZero(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UseRememberedSession(ctx, second, "dev-2", now); !errors.Is(err, ErrRememberInvalid) {
		t.Fatalf("token survived the replaced base: %v", err)
	}
}

func TestRememberedSessionDeletedUser(t *testing.T) {
	ctx := context.Background()
	db, admin := openRememberStore(t)
	other, err := db.CreateUser(ctx, admin.ID, auth.CreateInput{Username: "salma.rh", DisplayName: "Salma", Password: "phrase secrète robuste", Role: "manager"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.ExecContext(ctx, `UPDATE users SET must_change_password = 0 WHERE id = $1`, other.ID); err != nil {
		t.Fatal(err)
	}
	token, err := db.CreateRememberedSession(ctx, other.ID, "dev-1", "Mac", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.DeleteUser(ctx, admin.ID, other.ID, "Admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UseRememberedSession(ctx, token, "dev-1", time.Now()); !errors.Is(err, ErrRememberInvalid) {
		t.Fatalf("deleted user: %v", err)
	}
}

func TestRememberedSessionRefusedAtCreationForTemporaryPassword(t *testing.T) {
	ctx := context.Background()
	db, admin := openRememberStore(t)
	if _, err := db.db.ExecContext(ctx, `UPDATE users SET must_change_password = 1 WHERE id = $1`, admin.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateRememberedSession(ctx, admin.ID, "dev-1", "Mac", time.Now()); !errors.Is(err, ErrRememberInvalid) {
		t.Fatalf("got %v", err)
	}
}
