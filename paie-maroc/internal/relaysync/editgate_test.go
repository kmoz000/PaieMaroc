package relaysync

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5/pgconn"
)

// A remote change must not land between a local store write and the Enqueue
// stamping it (e2e challenge c3b: postes converged on an older template).
func TestRemoteApplyWaitsForLocalEdit(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	twin := admitted(t, owner, RolePaie)
	twin.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "E1", "twin"))
	twin.sync(t)
	before, _ := owner.rec.snapshot()

	release := owner.engine.BeginLocalEdit()
	done := make(chan error, 1)
	go func() { done <- owner.engine.SyncOnce(context.Background()) }()
	time.Sleep(150 * time.Millisecond)
	if count, _ := owner.rec.snapshot(); count != before {
		t.Fatalf("remote change applied during a local edit (%d -> %d)", before, count)
	}
	// The local edit completes (queued) while the apply waits.
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "E2", "owner"))
	release()
	release() // idempotent
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("sync: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("apply still blocked after the local edit ended")
	}
	if _, values := owner.rec.snapshot(); values[KindEmployeeSave+"/E1"] != "twin" {
		t.Fatalf("remote change not applied after the edit: %v", values)
	}
}

func TestEditGateNestedEditsDoNotDeadlockAndApplyIsExclusive(t *testing.T) {
	var gate editGate
	outer := gate.beginEdit()
	applied := make(chan func(), 1)
	go func() { applied <- gate.beginApply() }()
	time.Sleep(50 * time.Millisecond)
	// A nested edit (an edit calling another edit) while an apply waits.
	nested := make(chan func(), 1)
	go func() { nested <- gate.beginEdit() }()
	select {
	case inner := <-nested:
		inner()
	case <-time.After(2 * time.Second):
		t.Fatal("nested edit blocked behind a waiting apply")
	}
	select {
	case <-applied:
		t.Fatal("apply ran during a local edit")
	case <-time.After(50 * time.Millisecond):
	}
	outer()
	var endApply func()
	select {
	case endApply = <-applied:
	case <-time.After(2 * time.Second):
		t.Fatal("apply never ran")
	}
	// While applying, a new edit waits.
	var entered atomic.Bool
	editDone := make(chan struct{})
	go func() {
		end := gate.beginEdit()
		entered.Store(true)
		end()
		close(editDone)
	}()
	time.Sleep(50 * time.Millisecond)
	if entered.Load() {
		t.Fatal("edit entered during an apply")
	}
	endApply()
	<-editDone
}

func TestEditGateConcurrentEditsAndApplies(t *testing.T) {
	var gate editGate
	var inEdit, inApply atomic.Int32
	var wg sync.WaitGroup
	var bad atomic.Bool
	for i := 0; i < 16; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				end := gate.beginEdit()
				inEdit.Add(1)
				if inApply.Load() != 0 {
					bad.Store(true)
				}
				inEdit.Add(-1)
				end()
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				end := gate.beginApply()
				if inApply.Add(1) != 1 || inEdit.Load() != 0 {
					bad.Store(true)
				}
				inApply.Add(-1)
				end()
			}
		}()
	}
	wg.Wait()
	if bad.Load() {
		t.Fatal("an edit and an apply overlapped")
	}
}

// flakyApplier fails the first applies with err, then records.
type flakyApplier struct {
	rec      *recorder
	failures atomic.Int32
	err      error
}

func (f *flakyApplier) Apply(ctx context.Context, author Member, change Change) error {
	if f.failures.Add(-1) >= 0 {
		return f.err
	}
	return f.rec.Apply(ctx, author, change)
}

func TestTransientApplyErrorKeepsTheEventForTheNextRound(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	twin := admitted(t, owner, RolePaie)
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "E1", "owner"))
	owner.sync(t)
	flaky := &flakyApplier{rec: &recorder{}, err: fmt.Errorf("enregistrement: %w", &pgconn.PgError{Code: "57P01", Message: "terminating connection due to administrator command"})}
	flaky.failures.Store(1)
	twin.engine.applier = flaky
	cursor := twin.engine.cursor.Seq
	if err := twin.engine.SyncOnce(context.Background()); err == nil {
		t.Fatal("transient apply failure not reported")
	}
	if twin.engine.cursor.Seq != cursor {
		t.Fatalf("cursor advanced past an event not applied (%d -> %d)", cursor, twin.engine.cursor.Seq)
	}
	twin.sync(t)
	if _, values := flaky.rec.snapshot(); values[KindEmployeeSave+"/E1"] != "owner" {
		t.Fatalf("event lost after a transient failure: %v", values)
	}
}

func TestPermanentApplyErrorIsStillSkipped(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	twin := admitted(t, owner, RolePaie)
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "E1", "owner"))
	owner.sync(t)
	flaky := &flakyApplier{rec: &recorder{}, err: errors.New("matricule invalide")}
	flaky.failures.Store(1)
	twin.engine.applier = flaky
	twin.sync(t) // recorded, not blocking the chain
	if twin.engine.cursor.Seq != relay.head.Seq {
		t.Fatalf("chain blocked by a content error: cursor %d, head %d", twin.engine.cursor.Seq, relay.head.Seq)
	}
}

func TestTransientErrorClassification(t *testing.T) {
	ctx := context.Background()
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, tc := range []struct {
		err  error
		ctx  context.Context
		want bool
	}{
		{&pgconn.PgError{Code: "57P01"}, ctx, true},
		{&pgconn.PgError{Code: "08006"}, ctx, true},
		{&pgconn.PgError{Code: "23505"}, ctx, false},
		{errors.New("données illisibles"), ctx, false},
		{errors.New("x"), canceled, true},
		{context.DeadlineExceeded, ctx, true},
	} {
		if got := transientApplyError(tc.ctx, tc.err); got != tc.want {
			t.Errorf("transientApplyError(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{errLiveChannelClosed, true},
		{&APIError{Status: 503}, true},
		{&APIError{Status: 429, Code: "rate_limited"}, true},
		{&APIError{Status: 404, Code: "refused"}, false},
		{&APIError{Status: 401, Code: "clock_skew"}, false},
		{fmt.Errorf("relais injoignable: %w", errors.New("dial tcp: no such host")), true},
		{errRevoked, false},
		{errors.New("chaîne rompue"), false},
	} {
		if got := transientSyncError(tc.err); got != tc.want {
			t.Errorf("transientSyncError(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
	for i := 0; i < 100; i++ {
		if d := withJitter(4 * time.Second); d < 2*time.Second || d > 4*time.Second {
			t.Fatalf("jitter out of range: %v", d)
		}
	}
}

// The relay unreachable for a moment (sleep, Wi-Fi, a relay deploy) is not
// shown as an error: the poste stays « connecting » and retries.
func TestUnreachableRelayRetriesQuietly(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	relay.server.Close()
	owner.engine.Start(context.Background())
	defer owner.engine.Stop()
	time.Sleep(2500 * time.Millisecond)
	status := owner.engine.Status(context.Background())
	if status.State != "connecting" || status.LastError != "" {
		t.Fatalf("transient failure surfaced: state %q, error %q", status.State, status.LastError)
	}
}

// A half-open WebSocket (no pong) is closed so the session reconnects.
func TestSilentWebSocketIsClosed(t *testing.T) {
	every, limit := wsPingEvery, wsSilenceLimit
	wsPingEvery, wsSilenceLimit = 40*time.Millisecond, 150*time.Millisecond
	t.Cleanup(func() { wsPingEvery, wsSilenceLimit = every, limit })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		// Reads (pings) and never answers, like a socket lost after sleep.
		for {
			if _, _, err := conn.Read(r.Context()); err != nil {
				return
			}
		}
	}))
	defer server.Close()
	client := &Client{BaseURL: server.URL, Room: strings.Repeat("a", 22), Identity: NewIdentity()}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	messages, err := client.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case _, ok := <-messages:
			if !ok {
				return
			}
		case <-ctx.Done():
			t.Fatal("silent WebSocket never closed")
		}
	}
}
