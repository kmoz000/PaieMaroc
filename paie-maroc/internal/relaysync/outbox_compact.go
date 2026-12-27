package relaysync

import (
	"context"
	"encoding/json"
)

// Compaction of the outbox while sync is off: a save of a record merged field
// by field (Fields set) replaces the save of that record already queued,
// which keeps its place in the queue and takes the union of the changed
// fields (each at its newest time) with the newest data. Nothing is received
// while sync is off, so the newest data holds every earlier local edit. A bulk
// import of the same records again and again leaves one row per record.

// outboxCompactor is the optional part of a StateStore that rewrites queued rows.
type outboxCompactor interface {
	RelayOutboxByMergeKeys(ctx context.Context, room string, keys []string) (map[string]OutboxItem, error)
	ReplaceRelayOutboxChange(ctx context.Context, room string, id int64, old, change []byte) (bool, error)
}

// outboxMergeKey is the record a change may be merged on ("" none).
func outboxMergeKey(change Change) string {
	if !FieldMerged(change.Kind) || change.Fields == nil {
		return ""
	}
	keys := ClockKeys(change)
	if len(keys) != 1 {
		return ""
	}
	if change.RG != "" {
		// A save written after a renumber is never folded into one written
		// before it: the same matricule may name another person.
		return change.Kind + "|" + keys[0] + "|" + change.RG
	}
	return change.Kind + "|" + keys[0]
}

// mergeQueued folds newer into older (same record): newest data and time,
// union of the changed fields.
func mergeQueued(older, newer Change) Change {
	merged := newer
	merged.At = max(older.At, newer.At)
	merged.Fields = make(map[string]int64, len(older.Fields)+len(newer.Fields))
	for field, at := range older.Fields {
		merged.Fields[field] = at
	}
	for field, at := range newer.Fields {
		merged.Fields[field] = max(merged.Fields[field], at)
	}
	// A field only the older save changed and the newer data lacks (the photo
	// of a moved employee) keeps the older value; a field the newer save
	// lists while absent was emptied and stays so.
	oldValues, errOld := recordFields(older.Kind, older.Data)
	newValues, errNew := recordFields(newer.Kind, newer.Data)
	if errOld != nil || errNew != nil || newValues == nil {
		return merged
	}
	carried := false
	for field := range older.Fields {
		raw, had := oldValues[field]
		_, listed := newer.Fields[field]
		if _, present := newValues[field]; had && !listed && !present {
			newValues[field] = raw
			carried = true
		}
	}
	if carried {
		if data, err := withFields(newer.Kind, newer.Data, newValues); err == nil {
			merged.Data = data
		}
	}
	return merged
}

// compactOutbox returns the items still to insert after merging them into
// the queued rows of their records (and into each other).
func compactOutbox(ctx context.Context, state StateStore, room string, changes []Change, items []OutboxItem) ([]OutboxItem, error) {
	compactor, ok := state.(outboxCompactor)
	if !ok {
		return items, nil
	}
	type pending struct {
		change Change
		item   OutboxItem
	}
	var order []string
	byKey := map[string]*pending{}
	var out []OutboxItem
	for i, change := range changes {
		key := outboxMergeKey(change)
		if key == "" {
			out = append(out, items[i])
			continue
		}
		if seen := byKey[key]; seen != nil {
			seen.change = mergeQueued(seen.change, change)
			continue
		}
		byKey[key] = &pending{change: change, item: items[i]}
		order = append(order, key)
	}
	if len(order) == 0 {
		return items, nil
	}
	queued, err := compactor.RelayOutboxByMergeKeys(ctx, room, order)
	if err != nil {
		return nil, err
	}
	for _, key := range order {
		entry := byKey[key]
		if row, found := queued[key]; found {
			var older Change
			if json.Unmarshal(row.Change, &older) == nil && older.Fields != nil {
				raw, err := json.Marshal(mergeQueued(older, entry.change))
				if err != nil {
					return nil, err
				}
				replaced, err := compactor.ReplaceRelayOutboxChange(ctx, room, row.ID, row.Change, raw)
				if err != nil {
					return nil, err
				}
				if replaced {
					continue
				}
			}
		}
		raw, err := json.Marshal(entry.change)
		if err != nil {
			return nil, err
		}
		entry.item.Change, entry.item.MergeKey = raw, key
		out = append(out, entry.item)
	}
	return out, nil
}
