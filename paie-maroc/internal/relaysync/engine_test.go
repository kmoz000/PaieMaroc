package relaysync

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// memState is an in-memory StateStore.
type memState struct {
	mu     sync.Mutex
	seq    int64
	hash   string
	epoch  int64
	nextID int64
	items  []OutboxItem
}

func (state *memState) RelayCursor(context.Context, string) (int64, string, int64, error) {
	state.mu.Lock()
	defer state.mu.Unlock()
	return state.seq, state.hash, state.epoch, nil
}

func (state *memState) SaveRelayCursor(_ context.Context, _ string, seq int64, hash string, epoch int64) error {
	state.mu.Lock()
	defer state.mu.Unlock()
	state.seq, state.hash, state.epoch = seq, hash, epoch
	return nil
}

func (state *memState) EnqueueRelayChanges(_ context.Context, _ string, items []OutboxItem) error {
	state.mu.Lock()
	defer state.mu.Unlock()
	for _, item := range items {
		state.nextID++
		item.ID = state.nextID
		state.items = append(state.items, item)
	}
	return nil
}

func (state *memState) RelayOutbox(_ context.Context, _ string, limit int) ([]OutboxItem, error) {
	state.mu.Lock()
	defer state.mu.Unlock()
	return append([]OutboxItem(nil), state.items[:min(limit, len(state.items))]...), nil
}

func (state *memState) DeleteRelayOutbox(_ context.Context, _ string, ids []int64) error {
	state.mu.Lock()
	defer state.mu.Unlock()
	drop := map[int64]bool{}
	for _, id := range ids {
		drop[id] = true
	}
	kept := state.items[:0]
	for _, item := range state.items {
		if !drop[item.ID] {
			kept = append(kept, item)
		}
	}
	state.items = kept
	return nil
}

func (state *memState) CountRelayOutbox(context.Context, string) (int, error) {
	state.mu.Lock()
	defer state.mu.Unlock()
	return len(state.items), nil
}

// recorder is an Applier keeping the last value per entity, in apply order.
type recorder struct {
	mu      sync.Mutex
	applied []Change
	values  map[string]string
}

func (rec *recorder) Apply(_ context.Context, _ Member, change Change) error {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if rec.values == nil {
		rec.values = map[string]string{}
	}
	var data struct {
		ID    string `json:"id"`
		Value string `json:"value"`
	}
	_ = json.Unmarshal(change.Data, &data)
	rec.applied = append(rec.applied, change)
	rec.values[change.Kind+"/"+data.ID] = data.Value
	return nil
}

func (rec *recorder) snapshot() (int, map[string]string) {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	copy := map[string]string{}
	for k, v := range rec.values {
		copy[k] = v
	}
	return len(rec.applied), copy
}

type node struct {
	engine *Engine
	state  *memState
	rec    *recorder
	dir    string
}

func nodeOptions(t *testing.T) (Options, *memState, *recorder, string) {
	dir := t.TempDir()
	state, rec := &memState{}, &recorder{}
	return Options{ConfigPath: ConfigPath(dir), State: state, Applier: rec, LaxSchema: true}, state, rec, dir
}

func newOwner(t *testing.T, relay *fakeRelay) *node {
	options, state, rec, dir := nodeOptions(t)
	options.Protocol = 1 // the legacy suite runs on protocol v1 rooms
	engine, err := CreateGroup(context.Background(), options, relay.server.URL, "Société", "Siège")
	if err != nil {
		t.Fatal(err)
	}
	return &node{engine, state, rec, dir}
}

func (n *node) invite(t *testing.T, role string, sites ...string) string {
	token, _, err := n.engine.IssueToken(context.Background(), "", role, sites, 0, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func joinNode(t *testing.T, token string) *node {
	options, state, rec, dir := nodeOptions(t)
	engine, err := JoinGroup(context.Background(), options, token, "Site 2")
	if err != nil {
		t.Fatal(err)
	}
	return &node{engine, state, rec, dir}
}

func (n *node) sync(t *testing.T) {
	t.Helper()
	if err := n.engine.SyncOnce(context.Background()); err != nil {
		t.Fatalf("sync: %v", err)
	}
}

func change(t *testing.T, kind, site, id, value string) Change {
	c, err := NewChange(kind, site, map[string]string{"id": id, "value": value})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (n *node) enqueue(t *testing.T, changes ...Change) {
	t.Helper()
	if err := n.engine.Enqueue(context.Background(), changes...); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
}

func admitted(t *testing.T, owner *node, role string, sites ...string) *node {
	twin := joinNode(t, owner.invite(t, role, sites...))
	if err := twin.engine.SyncOnce(context.Background()); !errors.Is(err, errPending) {
		t.Fatalf("expected pending, got %v", err)
	}
	owner.sync(t) // admits
	twin.sync(t)
	return twin
}

func TestGroupJoinAndSync(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	owner.enqueue(t, change(t, KindSettingsSave, "*", "company", "Valori SARL"), change(t, KindEmployeeSave, "SITE-01", "E1", "Amina"))
	owner.sync(t)
	if count, _ := owner.rec.snapshot(); count != 2 {
		t.Fatalf("owner applied %d changes", count)
	}
	if pending, _ := owner.state.CountRelayOutbox(context.Background(), ""); pending != 0 {
		t.Fatalf("outbox not drained: %d", pending)
	}

	twin := admitted(t, owner, RolePaie, "SITE-02")
	if _, values := twin.rec.snapshot(); values[KindSettingsSave+"/company"] != "Valori SARL" || values[KindEmployeeSave+"/E1"] != "Amina" {
		t.Fatalf("twin did not catch up: %v", values)
	}
	status := twin.engine.Status(context.Background())
	if status.Role != RolePaie || status.Sites != "SITE-02" || status.LastSeq != 2 || status.State == "pending" {
		t.Fatalf("twin status %+v", status)
	}
	// Local enforcement of the twin's claim.
	if err := twin.engine.Enqueue(context.Background(), change(t, KindSettingsSave, "*", "company", "x")); err == nil {
		t.Fatal("paie instance queued a settings change")
	}
	if err := twin.engine.Enqueue(context.Background(), change(t, KindEmployeeSave, "SITE-01", "E1", "x")); err == nil {
		t.Fatal("SITE-02 instance queued a SITE-01 change")
	}
	twin.enqueue(t, change(t, KindNavetteSave, "SITE-02", "N1", "P"))
	twin.sync(t)
	owner.sync(t)
	if _, values := owner.rec.snapshot(); values[KindNavetteSave+"/N1"] != "P" {
		t.Fatalf("owner did not receive the twin's change: %v", values)
	}
	// Keys never touch the relay in clear, and the identity file is private.
	info, err := os.Stat(ConfigPath(twin.dir))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("identity file mode %v", info.Mode().Perm())
	}
	if dirInfo, _ := os.Stat(filepath.Dir(ConfigPath(twin.dir))); runtime.GOOS != "windows" && dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("identity dir mode %v", dirInfo.Mode().Perm())
	}
	// A restarted engine resumes from its saved identity and cursor.
	again, err := NewEngine(Options{ConfigPath: ConfigPath(twin.dir), State: twin.state, Applier: twin.rec, LaxSchema: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := again.SyncOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if count, _ := twin.rec.snapshot(); count != 3 {
		t.Fatalf("restart re-applied or missed events: %d", count)
	}
}

func TestConcurrentEditsConvergeInChainOrder(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	twin := admitted(t, owner, RolePaie)
	// Both edit the same employee while "offline", then sync in turn.
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "E1", "owner-1"), change(t, KindEmployeeSave, "SITE-01", "E2", "owner"))
	twin.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "E1", "twin-1"))
	twin.sync(t)
	owner.sync(t) // conflict: rebases on the twin's event, then wins for E1
	twin.sync(t)
	_, ownerValues := owner.rec.snapshot()
	_, twinValues := twin.rec.snapshot()
	if ownerValues[KindEmployeeSave+"/E1"] != "owner-1" || twinValues[KindEmployeeSave+"/E1"] != "owner-1" {
		t.Fatalf("diverged: owner=%v twin=%v", ownerValues, twinValues)
	}
	if relay.head.Seq != 2 {
		t.Fatalf("head %d, want 2 events (batched)", relay.head.Seq)
	}
}

func TestRevokeRotatesKeyAndNewcomerReadsHistory(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "E1", "v1"))
	owner.sync(t)
	gone := admitted(t, owner, RolePaie)
	if err := owner.engine.Revoke(context.Background(), gone.engine.identity.Kid()); err != nil {
		t.Fatal(err)
	}
	if relay.epoch != 2 || len(relay.wraps[gone.engine.identity.Kid()]) != 1 {
		t.Fatalf("epoch %d, revoked member wraps %d", relay.epoch, len(relay.wraps[gone.engine.identity.Kid()]))
	}
	if err := gone.engine.SyncOnce(context.Background()); !errors.Is(err, errRevoked) {
		t.Fatalf("revoked member sync: %v", err)
	}
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "E1", "v2"))
	owner.sync(t)
	if relay.events[len(relay.events)-1].Epoch != 2 {
		t.Fatal("event after revocation not under the new key")
	}
	newcomer := admitted(t, owner, RoleLecteur)
	if _, values := newcomer.rec.snapshot(); values[KindEmployeeSave+"/E1"] != "v2" {
		t.Fatalf("newcomer history: %v", values)
	}
	if err := newcomer.engine.Enqueue(context.Background(), change(t, KindEmployeeSave, "SITE-01", "E1", "x")); err == nil {
		t.Fatal("lecteur queued a change")
	}
}

func TestUnreadableEventIsSkippedAndTamperingStops(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "Ea", "a"))
	owner.sync(t)
	// A member signs an event whose content nobody can decrypt (bug or
	// malice): every honest client skips it the same way.
	garbage, err := SealEvent(owner.engine.identity, relay.room, relay.head, time.Now().UnixMilli(), 1, NewContentKey(), ScopePayroll, []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.engine.client.PostEvent(context.Background(), garbage); err != nil {
		t.Fatal(err)
	}
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "Ec", "c"))
	owner.sync(t)
	twin := admitted(t, owner, RolePaie)
	count, values := twin.rec.snapshot()
	if count != 2 || values[KindEmployeeSave+"/Ec"] != "c" || twin.engine.Status(context.Background()).Skipped != 1 || twin.state.seq != 3 {
		t.Fatalf("unreadable event not skipped: %d %v", count, values)
	}

	// The relay altering stored ciphertext or links stops the sync.
	for _, tamper := range []func(){
		func() { relay.tamperSeq = 2 },
		func() { relay.tamperSeq, relay.breakLinkSeq = 0, 2 },
	} {
		third := joinNode(t, owner.invite(t, RolePaie))
		relay.mu.Lock()
		tamper()
		relay.mu.Unlock()
		_ = third.engine.SyncOnce(context.Background())
		owner.sync(t)
		err := third.engine.SyncOnce(context.Background())
		if !errors.Is(err, errChainBroken) {
			t.Fatalf("tampered history accepted: %v", err)
		}
		if third.state.seq != 1 {
			t.Fatalf("cursor moved past tampering: %d", third.state.seq)
		}
	}
}

func TestRateLimitedPostIsRetried(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	relay.mu.Lock()
	relay.rateLimitPosts = 1
	relay.mu.Unlock()
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "E1", "v"))
	start := time.Now()
	owner.sync(t)
	if relay.head.Seq != 1 || relay.posts != 2 || time.Since(start) < 900*time.Millisecond {
		t.Fatalf("rate limit not honoured: head %d posts %d", relay.head.Seq, relay.posts)
	}
}

func TestRelaySubstitutingJoinerKeysIsRejected(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	token := owner.invite(t, RoleAdmin)
	relay.mu.Lock()
	relay.substituteJoin = NewIdentity()
	impostor := relay.substituteJoin.Kid()
	relay.mu.Unlock()
	joinNode(t, token)
	_ = owner.engine.SyncOnce(context.Background())
	relay.mu.Lock()
	defer relay.mu.Unlock()
	if relay.members[impostor].Status != StatusRevoked || len(relay.wraps[impostor]) != 0 {
		t.Fatalf("impostor admitted: %+v wraps %d", relay.members[impostor], len(relay.wraps[impostor]))
	}
}

func TestLivePushAndAutoAdmission(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	owner.engine.Start(ctx)
	defer owner.engine.Stop()
	twin := joinNode(t, owner.invite(t, RolePaie))
	// The running owner admits the twin from the "member pending" push.
	waitFor(t, func() bool {
		relay.mu.Lock()
		defer relay.mu.Unlock()
		return relay.members[twin.engine.identity.Kid()].Status == StatusActive
	})
	twin.engine.Start(ctx)
	defer twin.engine.Stop()
	waitFor(t, func() bool { return twin.engine.Status(ctx).Connected })
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "E1", "live"))
	waitFor(t, func() bool {
		_, values := twin.rec.snapshot()
		return values[KindEmployeeSave+"/E1"] == "live"
	})
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition not reached in time")
}

func TestFailedRekeyIsRetriedBySync(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	gone := admitted(t, owner, RolePaie)
	relay.mu.Lock()
	relay.failRekeys = 1
	relay.mu.Unlock()
	if err := owner.engine.Revoke(context.Background(), gone.engine.identity.Kid()); err == nil {
		t.Fatal("rekey failure not reported")
	}
	if !owner.engine.cfg.RekeyPending || owner.engine.cfg.key(2) != nil || relay.epoch != 1 {
		t.Fatalf("unpublished key kept or flag missing: pending=%v epoch=%d", owner.engine.cfg.RekeyPending, relay.epoch)
	}
	owner.sync(t)
	if relay.epoch != 2 || owner.engine.cfg.RekeyPending || owner.engine.cfg.key(2) == nil {
		t.Fatalf("rekey not retried: epoch %d pending %v", relay.epoch, owner.engine.cfg.RekeyPending)
	}
	// Retrying the revocation from the UI is harmless.
	if err := owner.engine.Revoke(context.Background(), gone.engine.identity.Kid()); err != nil {
		t.Fatal(err)
	}
}

func TestRestoredCursorIsReloadedBeforeEachStep(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	twin := admitted(t, owner, RolePaie)
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "E1", "a"), change(t, KindNavetteSave, "SITE-01", "N1", "P"))
	owner.sync(t)
	twin.sync(t)
	before, _ := twin.rec.snapshot()
	// A database restore rewinds the stored cursor under the running engine.
	_ = twin.state.SaveRelayCursor(context.Background(), "", 0, "", 0)
	twin.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "E2", "b"))
	if err := twin.engine.locked(context.Background(), twin.engine.flush); err != nil {
		t.Fatal(err)
	}
	after, values := twin.rec.snapshot()
	if after != before+int(relay.head.Seq) || values[KindEmployeeSave+"/E1"] != "a" {
		t.Fatalf("rewound range not re-applied: before %d after %d head %d", before, after, relay.head.Seq)
	}
}

func TestWebSocketOutlivesHTTPClientTimeout(t *testing.T) {
	relay := newFakeRelay(t)
	options, state, rec, dir := nodeOptions(t)
	options.HTTP = &http.Client{Timeout: time.Second}
	engine, err := CreateGroup(context.Background(), options, relay.server.URL, "Société", "Siège")
	if err != nil {
		t.Fatal(err)
	}
	_ = &node{engine, state, rec, dir}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	engine.Start(ctx)
	defer engine.Stop()
	waitFor(t, func() bool { return engine.Status(ctx).Connected })
	time.Sleep(3 * time.Second)
	relay.mu.Lock()
	accepts := relay.accepts
	relay.mu.Unlock()
	if accepts != 1 || !engine.Status(ctx).Connected {
		t.Fatalf("push channel dropped: %d connections, connected=%v", accepts, engine.Status(ctx).Connected)
	}
}

// post signs an event as identity and appends it through the fake relay's
// state directly (a malicious or buggy relay accepting it).
func (relay *fakeRelay) inject(t *testing.T, identity *Identity, epoch int64, key []byte) {
	t.Helper()
	relay.mu.Lock()
	defer relay.mu.Unlock()
	event, err := SealEvent(identity, relay.room, relay.head, time.Now().UnixMilli(), epoch, key, ScopePayroll,
		[]byte(`{"v":1,"id":"x","changes":[{"kind":"employee.save","site":"SITE-01","data":{"id":"EVIL","value":"x"}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	relay.events = append(relay.events, event)
	relay.head = Head{Seq: event.Seq, Hash: event.Hash}
}

func TestEpochDowngradeIsRefused(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	twin := admitted(t, owner, RolePaie)
	gone := admitted(t, owner, RolePaie)
	if err := owner.engine.Revoke(context.Background(), gone.engine.identity.Kid()); err != nil {
		t.Fatal(err)
	}
	twin.sync(t)
	relay.mu.Lock()
	relay.fakeEpoch = 1 // the relay pretends the old key is current again
	events := len(relay.events)
	relay.mu.Unlock()
	twin.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "E1", "x"))
	if err := twin.engine.SyncOnce(context.Background()); err == nil || !strings.Contains(err.Error(), "retour en arrière") {
		t.Fatalf("downgrade accepted: %v", err)
	}
	if len(relay.events) != events {
		t.Fatal("an event was sent after the downgrade")
	}
}

func TestRekeyRefusesRevokedMemberListedActive(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	gone := admitted(t, owner, RolePaie)
	relay.mu.Lock()
	relay.hideRevocation = true
	relay.mu.Unlock()
	if err := owner.engine.Revoke(context.Background(), gone.engine.identity.Kid()); err == nil {
		t.Fatal("rekey wrapped the key for a member the relay still shows active")
	}
	if relay.epoch != 1 || len(relay.wraps[gone.engine.identity.Kid()]) != 1 || !owner.engine.cfg.RekeyPending {
		t.Fatalf("epoch %d wraps %d", relay.epoch, len(relay.wraps[gone.engine.identity.Kid()]))
	}
	// The local revocation record is sticky.
	if _, ok := owner.engine.cfg.Revoked[gone.engine.identity.Kid()]; !ok {
		t.Fatal("revocation not recorded locally")
	}
}

func TestRevokedAuthorAndOlderEpochEventsAreRejected(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	gone := admitted(t, owner, RolePaie)
	honest := admitted(t, owner, RolePaie)
	watcher := admitted(t, owner, RoleLecteur)
	relay.mu.Lock()
	relay.failRekeys = 1 // keep epoch 1 so only the signed revocation protects
	relay.mu.Unlock()
	_ = owner.engine.Revoke(context.Background(), gone.engine.identity.Kid())
	relay.inject(t, gone.engine.identity, 1, gone.engine.cfg.key(1)) // revoked author, after its cut-off
	owner.sync(t)                                                    // publishes epoch 2 now
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "E1", "ok"))
	owner.sync(t)
	relay.inject(t, honest.engine.identity, 1, honest.engine.cfg.key(1)) // valid member, older key
	watcher.sync(t)
	_, values := watcher.rec.snapshot()
	if values[KindEmployeeSave+"/EVIL"] != "" || values[KindEmployeeSave+"/E1"] != "ok" {
		t.Fatalf("forbidden events applied: %v", values)
	}
	if skipped := watcher.engine.Status(context.Background()).Skipped; skipped != 2 {
		t.Fatalf("skipped %d, want 2", skipped)
	}
}

func TestUnverifiableAuthorStopsSync(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "E1", "a"))
	owner.sync(t)
	twin := admitted(t, owner, RolePaie)
	relay.inject(t, NewIdentity(), 1, owner.engine.cfg.key(1)) // signed by a non-member
	err := twin.engine.SyncOnce(context.Background())
	if !errors.Is(err, errUnverifiable) {
		t.Fatalf("unverifiable author not fatal: %v", err)
	}
	if twin.state.seq != 1 || twin.engine.Status(context.Background()).LastError == "" {
		t.Fatalf("cursor %d moved past the bad event or no error surfaced", twin.state.seq)
	}
}
