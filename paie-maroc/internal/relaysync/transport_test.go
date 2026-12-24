package relaysync

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeQUIC stands in for the HTTP/3 round tripper: it fails (UDP blocked)
// or forwards over TCP while counting.
type fakeQUIC struct {
	calls atomic.Int64
	fail  atomic.Bool // the dial fails (UDP blocked): nothing sent
	// failAfterSend: the request reaches the relay, then the answer is lost.
	failAfterSend atomic.Bool
	tcp           http.RoundTripper
}

func (q *fakeQUIC) RoundTrip(request *http.Request) (*http.Response, error) {
	q.calls.Add(1)
	if q.fail.Load() {
		if request.Body != nil {
			_, _ = io.Copy(io.Discard, request.Body) // a failed attempt consumes the body
		}
		return nil, &quicDialError{err: errors.New("timeout: no recent network activity")}
	}
	if q.failAfterSend.Load() {
		if response, err := q.tcp.RoundTrip(request); err == nil {
			_ = response.Body.Close()
		}
		return nil, errors.New("quic: stream reset after the request was sent")
	}
	return q.tcp.RoundTrip(request)
}

func testTransport(clock func() time.Time, failing bool) (*Transport, *fakeQUIC) {
	tcp := http.DefaultTransport.(*http.Transport).Clone()
	quic := &fakeQUIC{tcp: tcp}
	quic.fail.Store(failing)
	return &Transport{quic: quic, tcp: tcp, now: clock, plainQUIC: true}, quic
}

func TestQUICFallsBackToTCPAndRetriesLater(t *testing.T) {
	relay := newFakeRelay(t)
	clock := &fakeClock{now: time.Now()}
	transport, quic := testTransport(clock.Now, true)
	options, state, rec, dir := nodeOptions(t)
	options.HTTP = &http.Client{Transport: transport, Timeout: 30 * time.Second}
	engine, err := CreateGroup(context.Background(), options, relay.server.URL, "Société", "Siège")
	if err != nil {
		t.Fatalf("la requête doit passer par TCP après l'échec QUIC: %v", err)
	}
	owner := &node{engine, state, rec, dir}
	if quic.calls.Load() != 1 || transport.HTTP3() {
		t.Fatalf("essais QUIC: %d, HTTP/3: %v", quic.calls.Load(), transport.HTTP3())
	}
	owner.sync(t)
	if quic.calls.Load() != 1 {
		t.Fatalf("QUIC réessayé avant 10 minutes: %d", quic.calls.Load())
	}
	// After 10 minutes QUIC is tried again; it works now.
	quic.fail.Store(false)
	clock.advance(11 * time.Minute)
	owner.sync(t)
	if quic.calls.Load() < 2 || !transport.HTTP3() {
		t.Fatalf("QUIC non réessayé: %d %v", quic.calls.Load(), transport.HTTP3())
	}
}

func TestLongPollWakesOnEventAndSignal(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwnerV2(t, relay)
	token := owner.inviteKind(t, InstallClone, RoleAdmin, "*")
	transport, _ := testTransport(time.Now, false)
	options, state, rec, dir := nodeOptions(t)
	options.HTTP = &http.Client{Transport: transport, Timeout: 30 * time.Second}
	sink := &signalSink{}
	options.SignalHandlers = map[string]SignalHandler{"test.ping": sink.handle}
	joined, err := JoinGroup(context.Background(), options, token, "Site 2")
	if err != nil {
		t.Fatal(err)
	}
	clone := &node{joined, state, rec, dir}
	_ = clone.engine.SyncOnce(context.Background())
	owner.sync(t)
	relay.mu.Lock()
	accepts := relay.accepts
	relay.mu.Unlock()
	startNodes(t, clone)
	waitFor(t, func() bool {
		relay.mu.Lock()
		defer relay.mu.Unlock()
		return relay.polls > 0
	})
	relay.mu.Lock()
	if relay.accepts != accepts {
		t.Error("WebSocket ouvert sur HTTP/3 (attente longue attendue)")
	}
	relay.mu.Unlock()
	started := time.Now()
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "E1", "poll"))
	owner.sync(t)
	waitFor(t, func() bool { return clone.value(KindEmployeeSave+"/E1") == "poll" })
	if err := owner.engine.SendSignal(context.Background(), clone.engine.identity.Kid(), "test.ping", map[string]any{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return len(sink.list()) == 1 })
	if elapsed := time.Since(started); elapsed > 10*time.Second {
		t.Fatalf("réveil trop lent: %v", elapsed)
	}
}

func TestSilentRelayAndSignedKeyBackupRead(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwnerV2(t, relay)
	_ = owner
	relay.mu.Lock()
	relay.keyBackup = []byte(`{"v":1}`)
	relay.allowUnsigned = true // the unsigned probes below are deliberate
	relay.mu.Unlock()

	// Unsigned: the same empty 404 as an unknown route.
	response, err := http.Get(relay.server.URL + "/v1/keybackup/" + relay.room)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusNotFound || len(data) != 0 {
		t.Fatalf("lecture non signée: %d %q", response.StatusCode, data)
	}

	// Signed with a throwaway key: served.
	if _, err := FetchKeyBackup(context.Background(), nil, relay.server.URL, relay.room); err != nil {
		t.Fatal(err)
	}
	relay.mu.Lock()
	pubs := relay.keyBackupPubs
	relay.mu.Unlock()
	if pubs != 1 {
		t.Fatalf("lecture de la sauvegarde non signée par une clé jetable: %d", pubs)
	}

	// A stranger's signed request is answered by the empty 404: clear error.
	stranger := &Client{BaseURL: relay.server.URL, Room: relay.room, Identity: NewIdentity()}
	_, err = stranger.State(context.Background())
	if err == nil || !strings.Contains(err.Error(), "relais injoignable ou requête refusée") {
		t.Fatalf("erreur du relais silencieux: %v", err)
	}
}

// joinOverHTTP3 joins a clone whose transport reports HTTP/3.
func joinOverHTTP3(t *testing.T, owner *node) *node {
	t.Helper()
	token := owner.inviteKind(t, InstallClone, RoleAdmin, "*")
	transport, _ := testTransport(time.Now, false)
	options, state, rec, dir := nodeOptions(t)
	options.HTTP = &http.Client{Transport: transport, Timeout: 30 * time.Second}
	joined, err := JoinGroup(context.Background(), options, token, "Site 2")
	if err != nil {
		t.Fatal(err)
	}
	clone := &node{joined, state, rec, dir}
	_ = clone.engine.SyncOnce(context.Background())
	owner.sync(t)
	return clone
}

// A relay without /poll behind HTTP/3: the client goes back to the WebSocket.
func TestNoLongPollFallsBackToWebSocket(t *testing.T) {
	relay := newFakeRelay(t)
	relay.noPoll = true
	owner := newOwnerV2(t, relay)
	clone := joinOverHTTP3(t, owner)
	relay.mu.Lock()
	accepts := relay.accepts
	relay.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clone.engine.Start(ctx)
	defer clone.engine.Stop()
	waitFor(t, func() bool {
		relay.mu.Lock()
		defer relay.mu.Unlock()
		return relay.accepts > accepts
	})
	waitFor(t, func() bool { return clone.engine.Status(ctx).Connected })
}

// Signals the client drops are served again by every poll: the polls stay
// throttled (one per second at most).
func TestLongPollIsThrottled(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwnerV2(t, relay)
	clone := joinOverHTTP3(t, owner)
	startNodes(t, clone)
	relay.mu.Lock()
	relay.tamperSignals = true
	relay.mu.Unlock()
	if err := owner.engine.SendSignal(context.Background(), clone.engine.identity.Kid(), "test.ping", map[string]any{}); err != nil {
		t.Fatal(err)
	}
	relay.mu.Lock()
	before := relay.polls
	relay.mu.Unlock()
	time.Sleep(1500 * time.Millisecond)
	relay.mu.Lock()
	polls := relay.polls - before
	relay.mu.Unlock()
	if polls > 3 {
		t.Fatalf("%d attentes longues en 1,5 s", polls)
	}
}

// QUIC sent the request (the relay spent its nonce) and then failed: the
// transport must not replay the same signed headers over TCP; the caller
// signs a new request, which goes over TCP.
func TestQUICFailureAfterSendIsNotReplayedOverTCP(t *testing.T) {
	relay := newFakeRelay(t)
	clock := &fakeClock{now: time.Now()}
	transport, quic := testTransport(clock.Now, false)
	options, state, rec, dir := nodeOptions(t)
	options.HTTP = &http.Client{Transport: transport, Timeout: 30 * time.Second}
	engine, err := CreateGroup(context.Background(), options, relay.server.URL, "Société", "Siège")
	if err != nil {
		t.Fatal(err)
	}
	owner := &node{engine, state, rec, dir}
	relay.mu.Lock()
	replays := relay.replays
	relay.mu.Unlock()
	quic.failAfterSend.Store(true)
	calls := quic.calls.Load()
	if _, err := owner.engine.client.State(context.Background()); err == nil {
		t.Fatal("a request lost after sending reported as a success")
	}
	if quic.calls.Load() != calls+1 {
		t.Fatalf("QUIC attempts %d", quic.calls.Load()-calls)
	}
	relay.mu.Lock()
	replayed := relay.replays - replays
	relay.mu.Unlock()
	if replayed != 0 {
		t.Fatalf("the same nonce was sent again over TCP (%d replay(s))", replayed)
	}
	// The caller's next request is signed afresh and goes over TCP.
	if _, err := owner.engine.client.State(context.Background()); err != nil {
		t.Fatalf("next request: %v", err)
	}
	if quic.calls.Load() != calls+1 || transport.HTTP3() {
		t.Fatalf("QUIC retried at once (%d) or still preferred", quic.calls.Load()-calls)
	}
}

// A QUIC dial failure (UDP blocked by a Windows firewall) still falls back
// to TCP at once with the same request: it never left.
func TestQUICDialFailureFallsBackImmediately(t *testing.T) {
	relay := newFakeRelay(t)
	transport, quic := testTransport(time.Now, false)
	options, _, _, _ := nodeOptions(t)
	options.HTTP = &http.Client{Transport: transport, Timeout: 30 * time.Second}
	engine, err := CreateGroup(context.Background(), options, relay.server.URL, "Société", "Siège")
	if err != nil {
		t.Fatal(err)
	}
	quic.fail.Store(true)
	transport.mu.Lock()
	transport.tcpUntil = time.Time{}
	transport.mu.Unlock()
	calls := quic.calls.Load()
	if _, err := engine.client.State(context.Background()); err != nil {
		t.Fatalf("dial failure not followed by TCP in the same call: %v", err)
	}
	if quic.calls.Load() != calls+1 {
		t.Fatalf("QUIC attempts %d, want 1", quic.calls.Load()-calls)
	}
	relay.mu.Lock()
	defer relay.mu.Unlock()
	if relay.replays != 0 {
		t.Fatalf("%d replay(s)", relay.replays)
	}
}
