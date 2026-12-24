package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
)

// Last-writer-wins clock of synchronised records (relay sync). Every change
// carries the UTC time it was made at its origin (Change.At, Unix ms); the
// receiver keeps, per record, the newest writer applied so far and drops an
// older change (an edit queued while sync was off and sent later must not
// overwrite a newer edit made meanwhile). Ties: rank (main site first), then
// installation kid.

var relayClockSchemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS relay_entity_clock (
		entity_key TEXT PRIMARY KEY,
		at_ms BIGINT NOT NULL,
		writer_rank INTEGER NOT NULL DEFAULT 3,
		writer_kid TEXT NOT NULL DEFAULT ''
	)`,
	// Field clocks (entity_key "<record>#<field>") keep the hash of the
	// field's last known value: a local save marks as changed only the fields
	// whose value differs from it (field-level merge).
	`ALTER TABLE relay_entity_clock ADD COLUMN IF NOT EXISTS value_hash TEXT NOT NULL DEFAULT ''`,
	`CREATE INDEX IF NOT EXISTS relay_entity_clock_record_idx ON relay_entity_clock (split_part(entity_key, '#', 1))`,
}

// EntityClock is the newest writer of a synchronised record.
type EntityClock struct {
	At   int64  `json:"at"`   // origin UTC time, Unix milliseconds
	Rank int    `json:"rank"` // 0 main, 1 clone, 2 branch, 3 unknown
	Kid  string `json:"kid"`  // installation kid
	// Hash of the field's last known value (field clocks only, "" otherwise).
	Hash string `json:"hash,omitempty"`
}

// Beats reports whether clock c wins over other (later time, then lower
// rank, then smaller kid; the same writer re-applying wins, idempotently).
func (c EntityClock) Beats(other EntityClock) bool {
	if c.At != other.At {
		return c.At > other.At
	}
	if c.Rank != other.Rank {
		return c.Rank < other.Rank
	}
	return c.Kid <= other.Kid
}

// EntityClocks returns the stored clocks of keys (absent keys are omitted).
func (store *Store) EntityClocks(ctx context.Context, keys []string) (map[string]EntityClock, error) {
	clocks := map[string]EntityClock{}
	if len(keys) == 0 {
		return clocks, nil
	}
	list, err := json.Marshal(keys)
	if err != nil {
		return nil, err
	}
	rows, err := store.q().QueryContext(ctx, `SELECT entity_key, at_ms, writer_rank, writer_kid, value_hash FROM relay_entity_clock
		WHERE entity_key IN (SELECT jsonb_array_elements_text(?::jsonb))`, string(list))
	if err != nil {
		return nil, fmt.Errorf("horloge de synchronisation: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var clock EntityClock
		if err := rows.Scan(&key, &clock.At, &clock.Rank, &clock.Kid, &clock.Hash); err != nil {
			return nil, err
		}
		clocks[key] = clock
	}
	return clocks, rows.Err()
}

// AdvanceEntityClocks records clock for keys where it beats the stored one
// (never moves a clock back).
func (store *Store) AdvanceEntityClocks(ctx context.Context, keys []string, clock EntityClock) error {
	if len(keys) == 0 || clock.At <= 0 {
		return nil
	}
	list, err := json.Marshal(keys)
	if err != nil {
		return err
	}
	_, err = store.q().ExecContext(ctx, `INSERT INTO relay_entity_clock (entity_key, at_ms, writer_rank, writer_kid)
		SELECT DISTINCT k, ?::bigint, ?::integer, ?::text FROM jsonb_array_elements_text(?::jsonb) AS k
		ON CONFLICT (entity_key) DO UPDATE SET at_ms = excluded.at_ms, writer_rank = excluded.writer_rank, writer_kid = excluded.writer_kid
		WHERE relay_entity_clock.at_ms < excluded.at_ms
			OR (relay_entity_clock.at_ms = excluded.at_ms AND relay_entity_clock.writer_rank > excluded.writer_rank)
			OR (relay_entity_clock.at_ms = excluded.at_ms AND relay_entity_clock.writer_rank = excluded.writer_rank
				AND relay_entity_clock.writer_kid COLLATE "C" > excluded.writer_kid COLLATE "C")`,
		clock.At, clock.Rank, clock.Kid, string(list))
	if err != nil {
		return fmt.Errorf("horloge de synchronisation: %w", err)
	}
	return nil
}

// FieldClock is one field's clock to record: Clock (At 0: value known, time
// unknown) and the hash of the value now held.
type FieldClock struct {
	Key   string      `json:"k"`
	Clock EntityClock `json:"c"`
}

// RecordFieldClocks records the value hash of each field and advances its
// clock where it beats the stored one (a clock never moves back; the hash is
// the value now held here, so it is always replaced).
// Writes: INSERT/UPDATE of relay_entity_clock rows "<record>#<field>".
func (store *Store) RecordFieldClocks(ctx context.Context, fields []FieldClock) error {
	if len(fields) == 0 {
		return nil
	}
	type row struct {
		K    string `json:"k"`
		At   int64  `json:"at"`
		Rank int    `json:"rank"`
		Kid  string `json:"kid"`
		Hash string `json:"hash"`
	}
	rows := make([]row, 0, len(fields))
	seen := map[string]int{}
	for _, field := range fields {
		r := row{K: field.Key, At: max(field.Clock.At, 0), Rank: field.Clock.Rank, Kid: field.Clock.Kid, Hash: field.Clock.Hash}
		if r.At == 0 {
			r.Rank, r.Kid = 3, ""
		}
		if i, dup := seen[r.K]; dup {
			rows[i] = r // the last one of a key wins (one statement cannot update a row twice)
			continue
		}
		seen[r.K] = len(rows)
		rows = append(rows, r)
	}
	list, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	_, err = store.q().ExecContext(ctx, `INSERT INTO relay_entity_clock (entity_key, at_ms, writer_rank, writer_kid, value_hash)
		SELECT r.k, r.at, r.rank, r.kid, r.hash FROM jsonb_to_recordset(?::jsonb) AS r(k text, at bigint, rank integer, kid text, hash text)
		ON CONFLICT (entity_key) DO UPDATE SET value_hash = excluded.value_hash,
			at_ms = CASE WHEN `+clockBeatsSQL+` THEN excluded.at_ms ELSE relay_entity_clock.at_ms END,
			writer_rank = CASE WHEN `+clockBeatsSQL+` THEN excluded.writer_rank ELSE relay_entity_clock.writer_rank END,
			writer_kid = CASE WHEN `+clockBeatsSQL+` THEN excluded.writer_kid ELSE relay_entity_clock.writer_kid END`,
		string(list))
	if err != nil {
		return fmt.Errorf("horloge de synchronisation: %w", err)
	}
	return nil
}

// clockBeatsSQL: the incoming (excluded) clock beats the stored one.
const clockBeatsSQL = `(excluded.at_ms > relay_entity_clock.at_ms
	OR (excluded.at_ms = relay_entity_clock.at_ms AND excluded.writer_rank < relay_entity_clock.writer_rank)
	OR (excluded.at_ms = relay_entity_clock.at_ms AND excluded.writer_rank = relay_entity_clock.writer_rank
		AND excluded.writer_kid COLLATE "C" < relay_entity_clock.writer_kid COLLATE "C"))`

// NewestRecordClock returns the newest clock of a record and its fields
// (keys record and "record#…"), false when none is stored.
func (store *Store) NewestRecordClock(ctx context.Context, record string) (EntityClock, bool, error) {
	var clock EntityClock
	prefix := record + "#"
	err := store.q().QueryRowContext(ctx, `SELECT at_ms, writer_rank, writer_kid FROM relay_entity_clock
		WHERE split_part(entity_key, '#', 1) = split_part(?, '#', 1) AND (entity_key = ? OR left(entity_key, ?) = ?)
		ORDER BY at_ms DESC, writer_rank ASC, writer_kid COLLATE "C" ASC LIMIT 1`, record, record, len([]rune(prefix)), prefix).
		Scan(&clock.At, &clock.Rank, &clock.Kid)
	if errors.Is(err, sql.ErrNoRows) {
		return EntityClock{}, false, nil
	}
	if err != nil {
		return EntityClock{}, false, fmt.Errorf("horloge de synchronisation: %w", err)
	}
	return clock, true, nil
}

// RecordFieldClockList returns the stored field clocks of record (keys
// "<record>#<field>").
func (store *Store) RecordFieldClockList(ctx context.Context, record string) (map[string]EntityClock, error) {
	prefix := record + "#"
	rows, err := store.q().QueryContext(ctx, `SELECT entity_key, at_ms, writer_rank, writer_kid, value_hash FROM relay_entity_clock
		WHERE split_part(entity_key, '#', 1) = split_part(?, '#', 1) AND left(entity_key, ?) = ?`, record, len([]rune(prefix)), prefix)
	if err != nil {
		return nil, fmt.Errorf("horloge de synchronisation: %w", err)
	}
	defer rows.Close()
	clocks := map[string]EntityClock{}
	for rows.Next() {
		var key string
		var clock EntityClock
		if err := rows.Scan(&key, &clock.At, &clock.Rank, &clock.Kid, &clock.Hash); err != nil {
			return nil, err
		}
		clocks[key] = clock
	}
	return clocks, rows.Err()
}

// closedOnChainKey holds, for the current group, the closed months already
// in its chain (sent by this poste or received): those a later joiner gets
// by replaying the chain.
const closedOnChainKey = "relay.closed_months_on_chain"

type closedOnChain struct {
	Room    string   `json:"room"`
	Periods []string `json:"periods"`
}

// ClosedMonthsOnChain returns the closed months known to be in the chain of room.
func (store *Store) ClosedMonthsOnChain(ctx context.Context, room string) (map[string]bool, error) {
	var stored closedOnChain
	if _, err := store.getSetting(ctx, closedOnChainKey, &stored); err != nil {
		return nil, err
	}
	known := map[string]bool{}
	if stored.Room == room {
		for _, period := range stored.Periods {
			known[period] = true
		}
	}
	return known, nil
}

// MarkClosedMonthsOnChain records months as present in the chain of room.
func (store *Store) MarkClosedMonthsOnChain(ctx context.Context, room string, periods ...string) error {
	if room == "" || len(periods) == 0 {
		return nil
	}
	known, err := store.ClosedMonthsOnChain(ctx, room)
	if err != nil {
		return err
	}
	for _, period := range periods {
		known[period] = true
	}
	list := make([]string, 0, len(known))
	for period := range known {
		list = append(list, period)
	}
	sort.Strings(list)
	return store.setSetting(ctx, closedOnChainKey, closedOnChain{Room: room, Periods: list})
}
