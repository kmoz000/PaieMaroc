package relaysync

import (
	"context"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// StoreState adapts *store.Store to StateStore.
type StoreState struct{ Store *store.Store }

func (s StoreState) RelayCursor(ctx context.Context, room string) (int64, string, int64, error) {
	return s.Store.RelayCursor(ctx, room)
}

func (s StoreState) SaveRelayCursor(ctx context.Context, room string, seq int64, hash string, epoch int64) error {
	return s.Store.SaveRelayCursor(ctx, room, seq, hash, epoch)
}

func (s StoreState) EnqueueRelayChanges(ctx context.Context, room string, items []OutboxItem) error {
	converted := make([]store.RelayOutboxItem, len(items))
	for i, item := range items {
		converted[i] = store.RelayOutboxItem{Scope: item.Scope, Change: item.Change, MergeKey: item.MergeKey}
	}
	return s.Store.EnqueueRelayChanges(ctx, room, converted)
}

func (s StoreState) RelayOutbox(ctx context.Context, room string, limit int) ([]OutboxItem, error) {
	items, err := s.Store.RelayOutbox(ctx, room, limit)
	out := make([]OutboxItem, len(items))
	for i, item := range items {
		out[i] = OutboxItem{ID: item.ID, Scope: item.Scope, Change: item.Change, Batch: item.Batch}
	}
	return out, err
}

func (s StoreState) DeleteRelayOutbox(ctx context.Context, room string, ids []int64) error {
	return s.Store.DeleteRelayOutbox(ctx, room, ids)
}

func (s StoreState) CountRelayOutbox(ctx context.Context, room string) (int, error) {
	return s.Store.CountRelayOutbox(ctx, room)
}

func (s StoreState) EntityClocks(ctx context.Context, keys []string) (map[string]store.EntityClock, error) {
	return s.Store.EntityClocks(ctx, keys)
}

func (s StoreState) AdvanceEntityClocks(ctx context.Context, keys []string, clock store.EntityClock) error {
	return s.Store.AdvanceEntityClocks(ctx, keys, clock)
}

func (s StoreState) RecordFieldClocks(ctx context.Context, fields []store.FieldClock) error {
	return s.Store.RecordFieldClocks(ctx, fields)
}

func (s StoreState) NewestRecordClock(ctx context.Context, record string) (store.EntityClock, bool, error) {
	return s.Store.NewestRecordClock(ctx, record)
}

func (s StoreState) RecordFieldClockList(ctx context.Context, record string) (map[string]store.EntityClock, error) {
	return s.Store.RecordFieldClockList(ctx, record)
}

// HoldsRecord reports whether the record of a delete is still held here.
func (s StoreState) HoldsRecord(ctx context.Context, change Change) bool {
	return recordExists(ctx, s.Store, change)
}

func (s StoreState) RelayOutboxByMergeKeys(ctx context.Context, room string, keys []string) (map[string]OutboxItem, error) {
	rows, err := s.Store.RelayOutboxByMergeKeys(ctx, room, keys)
	out := make(map[string]OutboxItem, len(rows))
	for key, row := range rows {
		out[key] = OutboxItem{ID: row.ID, Scope: row.Scope, Change: row.Change, MergeKey: row.MergeKey}
	}
	return out, err
}

func (s StoreState) ReplaceRelayOutboxChange(ctx context.Context, room string, id int64, old, change []byte) (bool, error) {
	return s.Store.ReplaceRelayOutboxChange(ctx, room, id, old, change)
}

func (s StoreState) AssignRelayBatch(ctx context.Context, room string, ids []int64, batch string) error {
	return s.Store.AssignRelayBatch(ctx, room, ids, batch)
}

func (s StoreState) DeleteRelayBatch(ctx context.Context, room, batch string) (int, error) {
	return s.Store.DeleteRelayBatch(ctx, room, batch)
}
