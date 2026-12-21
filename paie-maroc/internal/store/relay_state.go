package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// RelayOutboxItem is a local change waiting to be sent to the sync relay.
type RelayOutboxItem struct {
	ID       int64
	Scope    string
	Change   []byte
	MergeKey string // record of a save queued while sync is off ("" none)
}

// RelayCursor returns the last applied event of a relay room and the key
// epoch of the chain at that point (0, "", 0 when none).
func (store *Store) RelayCursor(ctx context.Context, room string) (int64, string, int64, error) {
	var seq, epoch int64
	var hash string
	err := store.db.QueryRowContext(ctx, `SELECT seq, hash, epoch FROM relay_cursor WHERE room_id = ?`, room).Scan(&seq, &hash, &epoch)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", 0, nil
	}
	if err != nil {
		return 0, "", 0, fmt.Errorf("curseur de synchronisation: %w", err)
	}
	return seq, hash, epoch, nil
}

// SaveRelayCursor records the last applied event.
func (store *Store) SaveRelayCursor(ctx context.Context, room string, seq int64, hash string, epoch int64) error {
	_, err := store.db.ExecContext(ctx, `INSERT INTO relay_cursor (room_id, seq, hash, epoch) VALUES (?, ?, ?, ?)
		ON CONFLICT (room_id) DO UPDATE SET seq = excluded.seq, hash = excluded.hash, epoch = excluded.epoch, updated_at = paie_now()`,
		room, seq, hash, epoch)
	return err
}

// EnqueueRelayChanges appends local changes to the outbox in one transaction.
func (store *Store) EnqueueRelayChanges(ctx context.Context, room string, items []RelayOutboxItem) error {
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, item := range items {
		if _, err := tx.ExecContext(ctx, `INSERT INTO relay_outbox (room_id, scope, change_json, merge_key) VALUES (?, ?, ?, ?)`,
			room, item.Scope, string(item.Change), item.MergeKey); err != nil {
			return fmt.Errorf("file de synchronisation: %w", err)
		}
	}
	return tx.Commit()
}

// RelayOutbox returns the oldest unsent changes.
func (store *Store) RelayOutbox(ctx context.Context, room string, limit int) ([]RelayOutboxItem, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT id, scope, change_json FROM relay_outbox WHERE room_id = ? ORDER BY id LIMIT ?`, room, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []RelayOutboxItem
	for rows.Next() {
		var item RelayOutboxItem
		var change string
		if err := rows.Scan(&item.ID, &item.Scope, &change); err != nil {
			return nil, err
		}
		item.Change = []byte(change)
		items = append(items, item)
	}
	return items, rows.Err()
}

// DeleteRelayOutbox removes sent changes.
func (store *Store) DeleteRelayOutbox(ctx context.Context, room string, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := []any{room}
	for _, id := range ids {
		args = append(args, id)
	}
	_, err := store.db.ExecContext(ctx, `DELETE FROM relay_outbox WHERE room_id = ? AND id IN (`+placeholders+`)`, args...)
	return err
}

// CountRelayOutbox counts unsent changes.
func (store *Store) CountRelayOutbox(ctx context.Context, room string) (int, error) {
	var count int
	err := store.db.QueryRowContext(ctx, `SELECT count(*) FROM relay_outbox WHERE room_id = ?`, room).Scan(&count)
	return count, err
}

// ClearRelayState forgets the cursor and outbox of a room (instance left the group).
func (store *Store) ClearRelayState(ctx context.Context, room string) error {
	if _, err := store.db.ExecContext(ctx, `DELETE FROM relay_outbox WHERE room_id = ?`, room); err != nil {
		return err
	}
	if _, err := store.db.ExecContext(ctx, `DELETE FROM relay_cursor WHERE room_id = ?`, room); err != nil {
		return err
	}
	// The record clocks belong to the group left; a new group starts afresh.
	_, err := store.db.ExecContext(ctx, `DELETE FROM relay_entity_clock`)
	return err
}

// RelayOutboxByMergeKeys returns, per merge key, the queued row of that
// record (the latest when several).
func (store *Store) RelayOutboxByMergeKeys(ctx context.Context, room string, keys []string) (map[string]RelayOutboxItem, error) {
	out := map[string]RelayOutboxItem{}
	if len(keys) == 0 {
		return out, nil
	}
	list, err := json.Marshal(keys)
	if err != nil {
		return nil, err
	}
	rows, err := store.db.QueryContext(ctx, `SELECT id, scope, change_json, merge_key FROM relay_outbox
		WHERE room_id = ? AND merge_key IN (SELECT jsonb_array_elements_text(?::jsonb)) ORDER BY id`, room, string(list))
	if err != nil {
		return nil, fmt.Errorf("file de synchronisation: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var item RelayOutboxItem
		var change string
		if err := rows.Scan(&item.ID, &item.Scope, &change, &item.MergeKey); err != nil {
			return nil, err
		}
		item.Change = []byte(change)
		out[item.MergeKey] = item
	}
	return out, rows.Err()
}

// ReplaceRelayOutboxChange rewrites a queued row in place (its position in
// the queue is kept) when it still holds old; false when it was sent or
// changed meanwhile. Writes: UPDATE relay_outbox.
func (store *Store) ReplaceRelayOutboxChange(ctx context.Context, room string, id int64, old, change []byte) (bool, error) {
	result, err := store.db.ExecContext(ctx, `UPDATE relay_outbox SET change_json = ? WHERE id = ? AND room_id = ? AND change_json = ?`,
		string(change), id, room, string(old))
	if err != nil {
		return false, fmt.Errorf("file de synchronisation: %w", err)
	}
	n, err := result.RowsAffected()
	return n == 1, err
}
