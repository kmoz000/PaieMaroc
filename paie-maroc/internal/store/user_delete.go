package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"sync"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
)

// Local removal of an account (« Accès & utilisateurs › Supprimer »).
//
// The users row is hard-deleted; the user_admin_audit trail keeps who removed
// whom and when. Payroll data stays: authorship columns are labels or plain
// ids (no foreign key), except attendance_punch_changes.changed_by (ON DELETE
// RESTRICT), so an account that signed punch corrections is refused instead.

var (
	ErrSelfDelete        = errors.New("vous ne pouvez pas supprimer votre propre compte")
	ErrLastAdminDelete   = errors.New("le dernier administrateur actif ne peut pas être supprimé")
	ErrUserDeleteBusy    = errors.New("la suppression de ce compte est déjà en cours")
	ErrUserAlreadyGone   = errors.New("ce compte n’existe plus (déjà supprimé)")
	ErrUserHasPunchTrail = errors.New("ce compte a signé des corrections de pointage : désactivez-le plutôt")
)

// userDeletes holds the deletions in flight (single-flight per store and id).
var userDeletes sync.Map

type userDeleteKey struct {
	store *Store
	id    int64
}

// DeleteUser removes targetID on behalf of the administrator actorID. Every
// rule is checked here, inside one transaction: an administrator acts, never
// on themselves, never on the last enabled administrator, never on an account
// managed by the main instance. A missing account is reported only after a
// second read confirms it; any database error leaves everything unchanged.
func (store *Store) DeleteUser(ctx context.Context, actorID, targetID int64, actorLabel string) (auth.User, error) {
	if actorID == targetID {
		return auth.User{}, ErrSelfDelete
	}
	key := userDeleteKey{store, targetID}
	if _, busy := userDeletes.LoadOrStore(key, struct{}{}); busy {
		return auth.User{}, ErrUserDeleteBusy
	}
	defer userDeletes.Delete(key)

	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return auth.User{}, fmt.Errorf("suppression du compte: %w", err)
	}
	defer tx.Rollback()
	// Lock every administrator row first, in id order: two administrators
	// removing each other serialise here instead of both passing the checks.
	rows, err := tx.QueryContext(ctx, `SELECT id FROM users WHERE role = ? ORDER BY id FOR UPDATE`, auth.RoleAdmin)
	if err != nil {
		return auth.User{}, fmt.Errorf("verrouillage des administrateurs: %w", err)
	}
	for rows.Next() {
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return auth.User{}, fmt.Errorf("verrouillage des administrateurs: %w", err)
	}
	if err := store.requireAdmin(ctx, tx, actorID); err != nil {
		return auth.User{}, err
	}
	target, err := scanUser(tx.QueryRowContext(ctx, `SELECT id, username, display_name, role, enabled,
		paused, allowed_modules, site_ids, created_at, last_login_at, managed_by <> '', must_change_password = 1, language
		FROM users WHERE id = ? FOR UPDATE`, targetID))
	if errors.Is(err, ErrUserNotFound) {
		// Act on a definite not-found only: confirm with a second read, once
		// the transaction is released (the pool holds a single connection).
		_ = tx.Rollback()
		var exists bool
		if rerr := store.q().QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id = ?)`, targetID).Scan(&exists); rerr != nil {
			return auth.User{}, fmt.Errorf("lecture du compte: %w", rerr)
		}
		if exists {
			return auth.User{}, errors.New("lecture du compte incohérente : réessayez")
		}
		return auth.User{}, ErrUserAlreadyGone
	}
	if err != nil {
		return auth.User{}, err
	}
	if target.ManagedByMain {
		return auth.User{}, ErrManagedByMain
	}
	if target.Role == auth.RoleAdmin && target.Enabled {
		var others int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = ? AND enabled = 1 AND paused = 0 AND id <> ?`,
			auth.RoleAdmin, targetID).Scan(&others); err != nil {
			return auth.User{}, fmt.Errorf("comptage des administrateurs: %w", err)
		}
		if others == 0 {
			return auth.User{}, ErrLastAdminDelete
		}
	}
	var corrections int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM attendance_punch_changes WHERE changed_by = ?`, targetID).Scan(&corrections); err != nil {
		return auth.User{}, fmt.Errorf("historique du compte: %w", err)
	}
	if corrections > 0 {
		return auth.User{}, ErrUserHasPunchTrail
	}
	// Audit first, in the same transaction: no removal without its trace.
	// origin 'issued' + status 'applied' (never an ack: acks are 'applied' rows).
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return auth.User{}, err
	}
	commandID := "local-" + hex.EncodeToString(raw)
	if _, err := tx.ExecContext(ctx, `INSERT INTO user_admin_audit
		(command_id, origin, target_kid, target_label, author_kid, author_label, op, username, status, detail)
		VALUES (?, 'issued', '', ?, '', ?, ?, ?, 'applied', ?)`,
		commandID, "Ce poste", actorLabel, UserOpDelete, target.Username,
		fmt.Sprintf("suppression locale du compte %d (%s) par l’administrateur %d", target.ID, target.DisplayName, actorID)); err != nil {
		return auth.User{}, fmt.Errorf("journal des comptes: %w", err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ? AND lower(username) = lower(?) AND managed_by = ''`, targetID, target.Username)
	if err != nil {
		if isForeignKeyViolation(err) {
			return auth.User{}, ErrUserHasPunchTrail
		}
		return auth.User{}, fmt.Errorf("suppression du compte: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return auth.User{}, fmt.Errorf("suppression du compte: %d ligne(s) au lieu de 1, annulée", n)
	}
	if err := tx.Commit(); err != nil {
		return auth.User{}, fmt.Errorf("suppression du compte: %w", err)
	}
	log.Printf("comptes: SUPPRESSION du compte %d @%s (%s, %s) par l’administrateur %d (%s), audit %s",
		target.ID, target.Username, target.DisplayName, target.Role, actorID, actorLabel, commandID)
	return target, nil
}
