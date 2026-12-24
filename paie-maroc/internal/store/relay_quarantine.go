package store

import (
	"context"
	"fmt"
	"time"
)

// Quarantine of synchronised changes refused by the strict data model
// (relaysync schema.go): a change from another poste whose data does not
// fit its kind's schema or the save rules is never applied, not even in
// part; it is listed here with a stable fault code (TR-069 style) so the
// stream goes on and the problem stays visible. Only identifiers are kept,
// never the payload.

var relayQuarantineSchemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS relay_quarantine (
		id BIGSERIAL PRIMARY KEY,
		received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		event_seq BIGINT NOT NULL DEFAULT 0,
		fault_code TEXT NOT NULL,
		kind TEXT NOT NULL,
		entity_id TEXT NOT NULL DEFAULT '',
		field TEXT NOT NULL DEFAULT '',
		author_kid TEXT NOT NULL DEFAULT '',
		detail TEXT NOT NULL DEFAULT ''
	)`,
	// One row per faulty change: an event replayed (restart, repair) is not
	// counted twice.
	`CREATE UNIQUE INDEX IF NOT EXISTS relay_quarantine_once ON relay_quarantine (event_seq, kind, entity_id, fault_code, author_kid)`,
}

// QuarantinedChange is one refused change (identifiers only).
type QuarantinedChange struct {
	ID         int64     `json:"id"`
	ReceivedAt time.Time `json:"receivedAt"`
	EventSeq   int64     `json:"eventSeq"`
	FaultCode  string    `json:"faultCode"`
	Kind       string    `json:"kind"`
	EntityID   string    `json:"entityId"`
	Field      string    `json:"field"`
	AuthorKid  string    `json:"authorKid"`
	Detail     string    `json:"detail"`
}

// QuarantineChange records a refused change (idempotent per event, kind,
// entity, fault and author). Writes: INSERT relay_quarantine.
func (store *Store) QuarantineChange(ctx context.Context, row QuarantinedChange) error {
	clip := func(text string, max int) string {
		if runes := []rune(text); len(runes) > max {
			return string(runes[:max])
		}
		return text
	}
	_, err := store.q().ExecContext(ctx, `INSERT INTO relay_quarantine (event_seq, fault_code, kind, entity_id, field, author_kid, detail)
		VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
		row.EventSeq, clip(row.FaultCode, 64), clip(row.Kind, 64), clip(row.EntityID, 200), clip(row.Field, 100),
		clip(row.AuthorKid, 100), clip(row.Detail, 500))
	if err != nil {
		return fmt.Errorf("quarantaine de synchronisation: %w", err)
	}
	return nil
}

// CountQuarantinedChanges returns how many refused changes are listed.
func (store *Store) CountQuarantinedChanges(ctx context.Context) (int, error) {
	var count int
	err := store.q().QueryRowContext(ctx, `SELECT count(*) FROM relay_quarantine`).Scan(&count)
	return count, err
}

// ListQuarantinedChanges returns the newest refused changes (at most limit).
func (store *Store) ListQuarantinedChanges(ctx context.Context, limit int) ([]QuarantinedChange, error) {
	if limit <= 0 || limit > maxPageSize {
		limit = maxPageSize
	}
	rows, err := store.q().QueryContext(ctx, `SELECT id, received_at, event_seq, fault_code, kind, entity_id, field, author_kid, detail
		FROM relay_quarantine ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []QuarantinedChange{}
	for rows.Next() {
		var row QuarantinedChange
		if err := rows.Scan(&row.ID, &row.ReceivedAt, &row.EventSeq, &row.FaultCode, &row.Kind, &row.EntityID, &row.Field, &row.AuthorKid, &row.Detail); err != nil {
			return nil, err
		}
		list = append(list, row)
	}
	return list, rows.Err()
}
