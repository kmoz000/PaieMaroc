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
		converted[i] = store.RelayOutboxItem{Scope: item.Scope, Change: item.Change}
	}
	return s.Store.EnqueueRelayChanges(ctx, room, converted)
}

func (s StoreState) RelayOutbox(ctx context.Context, room string, limit int) ([]OutboxItem, error) {
	items, err := s.Store.RelayOutbox(ctx, room, limit)
	out := make([]OutboxItem, len(items))
	for i, item := range items {
		out[i] = OutboxItem{ID: item.ID, Scope: item.Scope, Change: item.Change}
	}
	return out, err
}

func (s StoreState) DeleteRelayOutbox(ctx context.Context, room string, ids []int64) error {
	return s.Store.DeleteRelayOutbox(ctx, room, ids)
}

func (s StoreState) CountRelayOutbox(ctx context.Context, room string) (int, error) {
	return s.Store.CountRelayOutbox(ctx, room)
}
