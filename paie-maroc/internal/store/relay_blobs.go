package store

import (
	"context"
	"fmt"
)

// Slices of an over-size synchronised change (relaysync blob.chunk) kept
// until the last one arrives: the chain cursor moves past each slice's
// event, so slices held in memory only would be lost by a restart or a
// sleep between two of them. Parts older than a week are dropped (a blob
// never completed).

var relayBlobSchemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS relay_blob_parts (
		blob_id TEXT NOT NULL,
		seq INTEGER NOT NULL,
		total INTEGER NOT NULL,
		data TEXT NOT NULL,
		received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		PRIMARY KEY (blob_id, seq)
	)`,
}

// SaveRelayBlobPart stores one slice (idempotent) and returns the slices of
// the blob held so far, in order ("" for a missing one), when total of them
// are here; nil otherwise. Writes: INSERT/DELETE relay_blob_parts.
func (store *Store) SaveRelayBlobPart(ctx context.Context, blobID string, seq, total int, data string) ([]string, error) {
	if _, err := store.q().ExecContext(ctx, `DELETE FROM relay_blob_parts WHERE received_at < now() - interval '7 days'`); err != nil {
		return nil, fmt.Errorf("tranches de synchronisation: %w", err)
	}
	if _, err := store.q().ExecContext(ctx, `INSERT INTO relay_blob_parts (blob_id, seq, total, data) VALUES (?, ?, ?, ?)
		ON CONFLICT (blob_id, seq) DO UPDATE SET data = excluded.data, total = excluded.total`, blobID, seq, total, data); err != nil {
		return nil, fmt.Errorf("tranches de synchronisation: %w", err)
	}
	rows, err := store.q().QueryContext(ctx, `SELECT seq, data FROM relay_blob_parts WHERE blob_id = ? AND total = ? ORDER BY seq`, blobID, total)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	parts := make([]string, total)
	filled := 0
	for rows.Next() {
		var part int
		var text string
		if err := rows.Scan(&part, &text); err != nil {
			return nil, err
		}
		if part >= 0 && part < total {
			parts[part] = text
			filled++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if filled < total {
		return nil, nil
	}
	return parts, nil
}

// DeleteRelayBlob forgets the slices of a blob applied (or refused for
// good). Writes: DELETE relay_blob_parts.
func (store *Store) DeleteRelayBlob(ctx context.Context, blobID string) error {
	_, err := store.q().ExecContext(ctx, `DELETE FROM relay_blob_parts WHERE blob_id = ?`, blobID)
	return err
}

// CountRelayBlobParts counts the slices held (tests, diagnostics).
func (store *Store) CountRelayBlobParts(ctx context.Context) (int, error) {
	var n int
	err := store.q().QueryRowContext(ctx, `SELECT count(*) FROM relay_blob_parts`).Scan(&n)
	return n, err
}
