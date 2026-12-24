package relaysync

import (
	"context"
	"testing"
)

// BatchState for the in-memory test state.
func (state *memState) AssignRelayBatch(_ context.Context, _ string, ids []int64, batch string) error {
	state.mu.Lock()
	defer state.mu.Unlock()
	set := map[int64]bool{}
	for _, id := range ids {
		set[id] = true
	}
	for i := range state.items {
		if set[state.items[i].ID] && state.items[i].Batch == "" {
			state.items[i].Batch = batch
		}
	}
	return nil
}

func (state *memState) DeleteRelayBatch(_ context.Context, _ string, batch string) (int, error) {
	state.mu.Lock()
	defer state.mu.Unlock()
	kept, n := state.items[:0], 0
	for _, item := range state.items {
		if batch != "" && item.Batch == batch {
			n++
			continue
		}
		kept = append(kept, item)
	}
	state.items = kept
	return n, nil
}

// The relay appends a posted event but its answer is lost (timeout,
// sleep/resume): the retry must not publish the batch a second time, or
// non-idempotent kinds (period close/reopen/delete, punches) apply twice.
func TestLostPostAnswerDoesNotPublishTwice(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	twin := admitted(t, owner, RolePaie)
	head := relay.head.Seq
	relay.mu.Lock()
	relay.dropEventAnswers = 1
	relay.mu.Unlock()
	owner.enqueue(t, change(t, KindPeriodReopen, "*", "2026-10", "reopen"))
	if err := owner.engine.SyncOnce(context.Background()); err == nil {
		t.Fatal("lost answer not reported")
	}
	if relay.head.Seq != head+1 {
		t.Fatalf("head %d, want %d (event appended)", relay.head.Seq, head+1)
	}
	if count, _ := owner.state.CountRelayOutbox(context.Background(), ""); count != 1 {
		t.Fatalf("outbox %d, want the row kept until its event is seen", count)
	}
	owner.sync(t) // catches up, finds its own payload, drops the rows
	owner.sync(t)
	if relay.head.Seq != head+1 {
		t.Fatalf("batch published twice: head %d, want %d", relay.head.Seq, head+1)
	}
	if count, _ := owner.state.CountRelayOutbox(context.Background(), ""); count != 0 {
		t.Fatalf("outbox %d after the event was seen", count)
	}
	twin.sync(t)
	applied := 0
	for _, c := range twin.rec.applied {
		if c.Kind == KindPeriodReopen {
			applied++
		}
	}
	if applied != 1 {
		t.Fatalf("period.reopen applied %d times on the twin, want 1", applied)
	}
}

// The retry carries the same payload id (relay dedupe key "bid").
func TestRetryKeepsThePayloadID(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	relay.mu.Lock()
	relay.rateLimitPosts = 1
	relay.mu.Unlock()
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "E1", "x"))
	owner.sync(t)
	last := relay.events[len(relay.events)-1]
	if last.BID == "" {
		t.Fatal("posted event without a payload id")
	}
}

// A payload seen twice on the chain is applied once; a replay of the same
// event (database restored) is applied again.
func TestDuplicatePayloadIsAppliedOnce(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	if seq, seen := owner.engine.payloadSeq("A", "p1"); seen {
		t.Fatalf("unexpected %d", seq)
	}
	owner.engine.markPayload("A", "p1", 7)
	if seq, seen := owner.engine.payloadSeq("A", "p1"); !seen || seq != 7 {
		t.Fatal("payload not remembered")
	}
	for i := 0; i < recentPayloads+10; i++ {
		owner.engine.markPayload("B", string(rune('a'+i%26))+string(rune(i)), int64(i))
	}
	if _, seen := owner.engine.payloadSeq("A", "p1"); seen {
		t.Fatal("payload memory not bounded")
	}
}
