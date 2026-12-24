package relaysync

import (
	"context"
	"testing"
	"time"
)

// A sender whose clock is 110 s fast (within the relay's tolerance) must not
// hide the signals sent after it by postes on time: the read cursor is the
// relay's seq, not the senders' times.
func TestFastSenderDoesNotHideLaterSignals(t *testing.T) {
	for _, seqs := range []bool{true, false} {
		relay := newFakeRelay(t)
		relay.signalSeqs = seqs
		owner := newOwnerV2(t, relay)
		clone := admittedKind(t, owner, InstallClone, RoleAdmin, "*")
		reader := admittedKind(t, owner, InstallClone, RoleAdmin, "*")
		sink := &signalSink{}
		reader.engine.HandleSignal("verify.hello", sink.handle)
		ctx := context.Background()
		owner.engine.now = func() time.Time { return time.Now().Add(110 * time.Second) }
		if err := owner.engine.SendSignal(ctx, SignalToAll, "verify.hello", map[string]any{"from": "fast"}); err != nil {
			t.Fatal(err)
		}
		reader.engine.catchUpSignals(ctx)
		if err := clone.engine.SendSignal(ctx, SignalToAll, "verify.hello", map[string]any{"from": "on time"}); err != nil {
			t.Fatal(err)
		}
		reader.engine.catchUpSignals(ctx)
		time.Sleep(100 * time.Millisecond) // handlers run on their own goroutine
		got := len(sink.list())
		if seqs && got != 2 {
			t.Fatalf("seq relay: %d signal(s) handled, want 2 (the later one hidden by the fast clock)", got)
		}
		if seqs && reader.engine.signalCursor() != relay.signalSeq {
			t.Fatalf("cursor %d, want the relay seq %d", reader.engine.signalCursor(), relay.signalSeq)
		}
		if !seqs && got < 1 {
			t.Fatalf("older relay: %d signal(s), want the time cursor behaviour", got)
		}
	}
}
