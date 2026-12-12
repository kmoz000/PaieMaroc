package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// RelayOutboxItem is a local change waiting to be sent to the sync relay.
type RelayOutboxItem struct {
	ID     int64
	Scope  string
	Change []byte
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
		if _, err := tx.ExecContext(ctx, `INSERT INTO relay_outbox (room_id, scope, change_json) VALUES (?, ?, ?)`,
			room, item.Scope, string(item.Change)); err != nil {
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
	_, err := store.db.ExecContext(ctx, `DELETE FROM relay_cursor WHERE room_id = ?`, room)
	return err
}
