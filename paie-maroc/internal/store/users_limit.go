package store

import (
	"context"
	"database/sql"
	"fmt"
)

// DefaultMaxUsers is the number of active local accounts allowed on one
// installation when no group limit is known (PROTOCOL.md V2.2).
const DefaultMaxUsers = 10

// SetUserLimit installs the source of the maximum number of active local
// user accounts (max_users_per_installation of the sync group); without one,
// or when it returns 0, DefaultMaxUsers applies.
func (store *Store) SetUserLimit(limit func() int) { store.userLimit = limit }

// MaxUsers is the current maximum number of active local accounts.
func (store *Store) MaxUsers() int {
	if store.userLimit != nil {
		if n := store.userLimit(); n > 0 {
			return n
		}
	}
	return DefaultMaxUsers
}

// UserLimitError reports an account refused by the users limit.
type UserLimitError struct{ Max int }

func (err UserLimitError) Error() string {
	return fmt.Sprintf("limite atteinte : %d comptes utilisateurs actifs au maximum sur cette installation (désactivez un compte ou demandez une extension)", err.Max)
}

// checkUserLimit refuses one more active account (inside tx, before the
// write). Only enabled accounts count; existing accounts are never disabled.
func (store *Store) checkUserLimit(ctx context.Context, tx *sql.Tx) error {
	var active int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE enabled = 1`).Scan(&active); err != nil {
		return fmt.Errorf("comptage des comptes: %w", err)
	}
	if max := store.MaxUsers(); active >= max {
		return UserLimitError{Max: max}
	}
	return nil
}
