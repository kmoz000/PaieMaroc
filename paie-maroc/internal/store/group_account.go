package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
)

// Group accounts (one session per user across a sync group). An account the
// group owner created on a poste through the account directory (user.command)
// carries users.group_account = "<owner kid>/<username>"; the owner's own
// account of that username is the same group account once a poste's
// published directory lists it. Every other account is local to its poste:
// it never claims a session elsewhere and is never ended by another poste.

// GroupAccountKey is the group-wide identity of username created by ownerKid.
func GroupAccountKey(ownerKid, username string) string {
	return strings.TrimSpace(ownerKid) + "/" + auth.NormalizeUsername(username)
}

func (store *Store) localGroupAccounts(ctx context.Context) (map[int64]string, error) {
	rows, err := store.q().QueryContext(ctx, `SELECT id, group_account FROM users WHERE group_account <> ''`)
	if err != nil {
		return nil, fmt.Errorf("lecture des utilisateurs: %w", err)
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var account string
		if err := rows.Scan(&id, &account); err != nil {
			return nil, err
		}
		out[id] = account
	}
	return out, rows.Err()
}

// directoryListsGroupAccount reports whether a poste's published directory
// holds account.
func (store *Store) directoryListsGroupAccount(ctx context.Context, account string) (bool, error) {
	var found bool
	err := store.q().QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM relay_user_directory d,
		jsonb_array_elements(CASE WHEN jsonb_typeof(d.users_json::jsonb) = 'array' THEN d.users_json::jsonb ELSE '[]'::jsonb END) AS u
		WHERE u->>'groupAccount' = ?)`, account).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("annuaire des comptes: %w", err)
	}
	return found, nil
}

// GroupAccountOfUser returns the group account of a local user ("" for a
// local account). selfKid is this poste's member kid ("" without a group).
func (store *Store) GroupAccountOfUser(ctx context.Context, userID int64, selfKid string) (string, error) {
	var username, account string
	if err := store.q().QueryRowContext(ctx, `SELECT username, group_account FROM users WHERE id = ?`, userID).
		Scan(&username, &account); err != nil {
		return "", fmt.Errorf("lecture du compte: %w", err)
	}
	if account != "" || strings.TrimSpace(selfKid) == "" {
		return account, nil
	}
	candidate := GroupAccountKey(selfKid, username)
	listed, err := store.directoryListsGroupAccount(ctx, candidate)
	if err != nil || !listed {
		return "", err
	}
	return candidate, nil
}

// UsersOfGroupAccount returns the local users that are account.
func (store *Store) UsersOfGroupAccount(ctx context.Context, account, selfKid string) ([]int64, error) {
	account = strings.TrimSpace(account)
	if account == "" {
		return nil, nil
	}
	username := ""
	if prefix := strings.TrimSpace(selfKid) + "/"; selfKid != "" && strings.HasPrefix(account, prefix) {
		listed, err := store.directoryListsGroupAccount(ctx, account)
		if err != nil {
			return nil, err
		}
		if listed {
			username = strings.TrimPrefix(account, prefix)
		}
	}
	rows, err := store.q().QueryContext(ctx, `SELECT id FROM users WHERE group_account = ?
		OR (? <> '' AND group_account = '' AND lower(username) = lower(?))`, account, username, username)
	if err != nil {
		return nil, fmt.Errorf("lecture des utilisateurs: %w", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// RevokeRememberedSessionsOfUsersBefore deletes the remembered sessions of
// users issued at or before before (a sign-in of their group account on
// another poste). Writes: DELETE FROM remembered_sessions.
func (store *Store) RevokeRememberedSessionsOfUsersBefore(ctx context.Context, userIDs []int64, before time.Time) (int64, error) {
	if len(userIDs) == 0 {
		return 0, nil
	}
	list := make([]string, len(userIDs))
	for i, id := range userIDs {
		list[i] = fmt.Sprint(id)
	}
	// Compared as times to the millisecond (older rows hold whole seconds).
	result, err := store.q().ExecContext(ctx, `DELETE FROM remembered_sessions
		WHERE user_id = ANY(string_to_array(?, ',')::bigint[]) AND created_at::timestamptz <= ?::timestamptz`,
		strings.Join(list, ","), before.UTC().Format(rememberCreatedLayout))
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
