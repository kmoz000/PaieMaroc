package relaysync

import (
	"context"
	"errors"
	"sync"
	"testing"
)

// hookProbe records the join hook calls against what the applier had seen.
type hookProbe struct {
	mu          sync.Mutex
	rec         *recorder
	failBefore  int // BeforeApply fails this many times first
	before      int
	beforeSeen  []int // changes applied when BeforeApply ran
	after       int
	afterStatus Status
	enqueue     func(ctx context.Context) error
}

func (probe *hookProbe) BeforeApply(_ context.Context, status Status) error {
	applied, _ := probe.rec.snapshot()
	probe.mu.Lock()
	defer probe.mu.Unlock()
	probe.before++
	probe.beforeSeen = append(probe.beforeSeen, applied)
	if status.Role == "" {
		return errors.New("BeforeApply called before admission")
	}
	if probe.failBefore > 0 {
		probe.failBefore--
		return errors.New("snapshot impossible")
	}
	return nil
}

func (probe *hookProbe) AfterCatchUp(ctx context.Context, status Status) error {
	probe.mu.Lock()
	probe.after++
	probe.afterStatus = status
	enqueue := probe.enqueue
	probe.enqueue = nil
	probe.mu.Unlock()
	if enqueue != nil {
		return enqueue(ctx)
	}
	return nil
}

func (probe *hookProbe) counts() (int, int, []int) {
	probe.mu.Lock()
	defer probe.mu.Unlock()
	return probe.before, probe.after, append([]int(nil), probe.beforeSeen...)
}

// A joining instance with a join hook: nothing is applied while pending nor
// before BeforeApply succeeds (a failure retries, nothing applied); after the
// catch-up AfterCatchUp runs at the head and what it enqueues is sent by the
// same running engine (no new engine, no restart).
func TestJoinHookOrderingWithoutRestart(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "E1", "Amina"), change(t, KindEmployeeSave, "SITE-01", "E2", "Karim"))
	owner.sync(t)

	options, state, rec, dir := nodeOptions(t)
	probe := &hookProbe{rec: rec, failBefore: 1}
	options.Join = probe
	engine, err := JoinGroup(context.Background(), options, owner.invite(t, RoleAdmin), "Agence")
	if err != nil {
		t.Fatal(err)
	}
	twin := &node{engine, state, rec, dir}
	if err := engine.SyncOnce(context.Background()); !errors.Is(err, errPending) {
		t.Fatalf("expected pending, got %v", err)
	}
	if before, after, _ := probe.counts(); before != 0 || after != 0 {
		t.Fatalf("hook ran while pending: before %d after %d", before, after)
	}
	owner.sync(t) // admits

	// First round: BeforeApply fails, nothing of the group is applied.
	if err := engine.SyncOnce(context.Background()); err == nil {
		t.Fatal("round succeeded although BeforeApply failed")
	}
	if applied, _ := rec.snapshot(); applied != 0 {
		t.Fatalf("%d changes applied before the join hook succeeded", applied)
	}
	if status := engine.Status(context.Background()); status.LastSeq != 0 {
		t.Fatalf("cursor moved: %+v", status)
	}

	// The running engine retries: BeforeApply succeeds, the chain is applied,
	// AfterCatchUp publishes through the normal outbox.
	probe.mu.Lock()
	probe.enqueue = func(ctx context.Context) error {
		return engine.Enqueue(ctx, change(t, KindEmployeeSave, "SITE-01", "L1", "migré"))
	}
	probe.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	engine.Start(ctx)
	defer engine.Stop()
	waitFor(t, func() bool {
		_, values := owner.rec.snapshot()
		if values[KindEmployeeSave+"/L1"] == "migré" {
			return true
		}
		_ = owner.engine.SyncOnce(context.Background())
		return false
	})
	before, after, seen := probe.counts()
	if before != 2 || after < 1 {
		t.Fatalf("hook calls: before %d after %d", before, after)
	}
	for _, applied := range seen {
		if applied != 0 {
			t.Fatalf("BeforeApply ran after %d changes were applied", applied)
		}
	}
	if _, values := twin.rec.snapshot(); values[KindEmployeeSave+"/E1"] != "Amina" || values[KindEmployeeSave+"/E2"] != "Karim" {
		t.Fatalf("group data not applied: %v", values)
	}
	probe.mu.Lock()
	status := probe.afterStatus
	probe.mu.Unlock()
	if status.Role != RoleAdmin || status.LastSeq < 1 {
		t.Fatalf("AfterCatchUp status %+v", status)
	}
}
