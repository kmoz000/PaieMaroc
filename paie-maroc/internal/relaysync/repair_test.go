package relaysync

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// Canonical encoding: key order, number spelling, UTC times and empty values
// do not change a record's hash; local-only fields are left out.
func TestDigestCanonicalEncoding(t *testing.T) {
	a := []byte(`{"b":1.50,"a":"x","c":"","d":[],"e":{},"f":false,"g":0,"t":"2026-12-01T11:00:00+01:00"}`)
	b := []byte(`{"a":"x","t":"2026-12-01T10:00:00Z","b":1.5}`)
	ca, err := canonicalRecord(aeEmployee, a)
	if err != nil {
		t.Fatal(err)
	}
	cb, _ := canonicalRecord(aeEmployee, b)
	if string(ca) != string(cb) {
		t.Fatalf("canonical forms differ:\n%s\n%s", ca, cb)
	}
	withLogo, _ := canonicalRecord(aeSite, []byte(`{"id":"SITE-02","logo":"AAAA"}`))
	without, _ := canonicalRecord(aeSite, []byte(`{"id":"SITE-02"}`))
	if string(withLogo) != string(without) {
		t.Fatal("local-only field hashed")
	}
	changed, _ := canonicalRecord(aeEmployee, []byte(`{"a":"y","t":"2026-12-01T10:00:00Z","b":1.5}`))
	if string(changed) == string(cb) {
		t.Fatal("a different value has the same encoding")
	}
}

// fakeDigest is a memState whose records the digest can list.
type fakeDigest struct {
	*memState
	mu       sync.Mutex
	records  map[string]fakeRecord
	tombs    map[string]aeClock
	failWalk error
	failLoad error
}

type fakeRecord struct {
	domain, value string
	clock         aeClock
}

func newFakeDigest() *fakeDigest {
	return &fakeDigest{memState: &memState{}, records: map[string]fakeRecord{}, tombs: map[string]aeClock{}}
}

func (f *fakeDigest) put(key, domain, value string, at int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.records[key] = fakeRecord{domain: domain, value: value, clock: aeClock{At: at, Kid: "k"}}
}

func (f *fakeDigest) walkDigest(_ context.Context, covers func(string) bool, visit digestVisit) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failWalk != nil {
		return f.failWalk
	}
	for _, key := range sortedKeys(f.records) {
		record := f.records[key]
		hash, _ := hashRecord(entityOfKey(key), map[string]string{"id": key, "value": record.value})
		if err := visit(entityOfKey(key), key, record.domain, hash); err != nil {
			return err
		}
	}
	return nil
}

func (f *fakeDigest) loadRecord(_ context.Context, _ *recordCache, key string) (digestRecord, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failLoad != nil {
		return digestRecord{}, false, f.failLoad
	}
	record, ok := f.records[key]
	if !ok {
		return digestRecord{}, false, nil
	}
	data := map[string]string{"id": key, "value": record.value}
	hash, _ := hashRecord(entityOfKey(key), data)
	change, _ := NewChange(KindCNSSSituationSave, record.domain, data)
	change.At = record.clock.At
	return digestRecord{entity: entityOfKey(key), key: key, domain: record.domain, hash: hash, clock: record.clock,
		consistent: true, changes: []Change{change}}, true, nil
}

func (f *fakeDigest) tombstone(_ context.Context, key string) (aeClock, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	clock, ok := f.tombs[key]
	return clock, ok, nil
}

type aeFakeNode struct {
	engine *Engine
	state  *fakeDigest
	ae     *antiEntropy
}

func aeFakeGroup(t *testing.T) (owner, clone *aeFakeNode) {
	t.Helper()
	ctx := context.Background()
	relay := newFakeRelay(t)
	options := func(state *fakeDigest) Options {
		return Options{ConfigPath: ConfigPath(t.TempDir()), State: state, Applier: &recorder{}, LaxSchema: true}
	}
	ownerState, cloneState := newFakeDigest(), newFakeDigest()
	ownerEngine, err := CreateGroup(ctx, options(ownerState), relay.server.URL, "Société", "Siège")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := ownerEngine.IssueToken(ctx, InstallClone, RoleAdmin, nil, 1, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	cloneEngine, err := JoinGroup(ctx, options(cloneState), token, "Clone")
	if err != nil {
		t.Fatal(err)
	}
	_ = cloneEngine.SyncOnce(ctx) // pending
	for _, engine := range []*Engine{ownerEngine, cloneEngine, ownerEngine, cloneEngine} {
		if err := engine.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	cfg := defaultAntiEntropyConfig
	cfg.OnConnect, cfg.Interval, cfg.Jitter, cfg.RoundTimeout = false, time.Hour, 0, 200*time.Millisecond
	owner = &aeFakeNode{engine: ownerEngine, state: ownerState, ae: ownerEngine.antiEntropy()}
	clone = &aeFakeNode{engine: cloneEngine, state: cloneState, ae: cloneEngine.antiEntropy()}
	for _, n := range []*aeFakeNode{owner, clone} {
		if n.ae == nil {
			t.Fatal("no anti-entropy for a digest-capable state")
		}
		n.ae.setConfig(cfg)
	}
	return owner, clone
}

func (n *aeFakeNode) summary(t *testing.T) aeSummary {
	t.Helper()
	view, err := n.ae.view(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	summary, err := n.ae.summary(context.Background(), view)
	if err != nil {
		t.Fatal(err)
	}
	return summary
}

func (n *aeFakeNode) inFlight() bool {
	n.ae.mu.Lock()
	defer n.ae.mu.Unlock()
	return n.ae.round != nil
}

// Throttling: no round at another chain position, with edits waiting to be
// sent, while one is in flight, or before the minimum interval; a summary
// that matches starts nothing.
func TestAntiEntropyThrottling(t *testing.T) {
	ctx := context.Background()
	owner, clone := aeFakeGroup(t)
	owner.state.put("cnsssit:2026-11:1", DomainCommon, "SO", 10)
	clone.state.put("cnsssit:2026-11:1", DomainCommon, "SO", 10)
	cloneKid := clone.engine.identity.Kid()

	if err := owner.ae.startRound(ctx, cloneKid, clone.summary(t)); err != nil || owner.inFlight() {
		t.Fatalf("equal digests started a round: %v", err)
	}
	clone.state.put("cnsssit:2026-11:1", DomainCommon, "CS", 11)
	clone.ae.forgetDigest() // a direct edit: the cached digest (same chain position) is stale
	summary := clone.summary(t)

	stale := summary
	stale.Seq++
	if err := owner.ae.startRound(ctx, cloneKid, stale); !errors.Is(err, errAEPosition) {
		t.Fatalf("other chain position: %v", err)
	}
	_ = owner.state.EnqueueRelayChanges(ctx, "", []OutboxItem{{Scope: ScopePayroll, Change: []byte(`{}`)}})
	if err := owner.ae.startRound(ctx, cloneKid, summary); !errors.Is(err, errAEOutbox) {
		t.Fatalf("pending outbox: %v", err)
	}
	owner.state.mu.Lock()
	owner.state.items = nil
	owner.state.mu.Unlock()

	if err := owner.ae.startRound(ctx, cloneKid, summary); err != nil || !owner.inFlight() {
		t.Fatalf("mismatch did not start a round: %v", err)
	}
	if err := owner.ae.startRound(ctx, cloneKid, summary); !errors.Is(err, errAEBusy) {
		t.Fatalf("second round while one is in flight: %v", err)
	}
	waitFor(t, func() bool { return !owner.inFlight() }) // nobody answers: the round expires
	if err := owner.ae.startRound(ctx, cloneKid, summary); !errors.Is(err, errAEBusy) {
		t.Fatalf("round before the minimum interval: %v", err)
	}
	cfg := owner.ae.config()
	cfg.Interval = 0
	owner.ae.setConfig(cfg)
	if err := owner.ae.startRound(ctx, cloneKid, summary); err != nil || !owner.inFlight() {
		t.Fatalf("round after the interval: %v", err)
	}
}

// A read error ends the round at once: it never counts as « not held ».
func TestAntiEntropyReadErrorEndsRound(t *testing.T) {
	ctx := context.Background()
	owner, clone := aeFakeGroup(t)
	clone.state.put("cnsssit:2026-11:1", DomainCommon, "SO", 10)
	summary := clone.summary(t)
	owner.state.failWalk = errors.New("connexion perdue")
	if err := owner.ae.startRound(ctx, clone.engine.identity.Kid(), summary); err == nil || owner.inFlight() {
		t.Fatalf("walk error: %v, in flight %v", err, owner.inFlight())
	}
	if pending, _ := owner.state.CountRelayOutbox(ctx, ""); pending != 0 {
		t.Fatal("something was queued")
	}
}

// Size cap: a round lists at most MaxEntries records (whole buckets); the
// other buckets wait for the next round.
func TestAntiEntropyManifestCap(t *testing.T) {
	owner, _ := aeFakeGroup(t)
	for i := 0; i < 300; i++ {
		owner.state.put("cnsssit:2026-11:"+itoa(int64(i)), "SITE-01", "SO", 10)
	}
	cfg := owner.ae.config()
	cfg.MaxEntries = 20
	owner.ae.setConfig(cfg)
	digest, err := computeDigest(context.Background(), owner.state, 0, func(string) bool { return true }, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	all := make([]int, digestBuckets)
	for i := range all {
		all[i] = i
	}
	round := &aeRound{digest: digest, buckets: map[string]map[string][]int{"SITE-01": {aeCNSSSituation: all}}}
	parts, err := owner.ae.buildManifests(context.Background(), round)
	if err != nil {
		t.Fatal(err)
	}
	listed := 0
	for _, part := range parts {
		for _, manifest := range part.inner.(map[string]aeManifest) {
			listed += len(manifest.Entries)
		}
	}
	kept := round.buckets["SITE-01"][aeCNSSSituation]
	if listed < 20 || listed > 30 || len(kept) >= digestBuckets || len(kept) == 0 {
		t.Fatalf("listed %d records in %d buckets", listed, len(kept))
	}
}

// Record decisions follow last-writer-wins, never the responder's rank.
func TestAntiEntropyDecide(t *testing.T) {
	main := Member{Kid: "a-main", Role: RoleOwner, Kind: InstallMain}
	branch := Member{Kid: "z-branch", Role: RoleAdmin, Kind: InstallBranch}
	record := func(value string, at int64, consistent bool) *digestRecord {
		hash, _ := hashRecord(aeCNSSSituation, value)
		change, _ := NewChange(KindCNSSSituationSave, "SITE-01", CNSSSituation{Period: "2026-11", CNSS: "1", Code: value})
		change.At = at
		return &digestRecord{key: "cnsssit:2026-11:1", hash: hash, clock: aeClock{At: at, Kid: "w"}, consistent: consistent, changes: []Change{change}}
	}
	entry := func(value string, at int64, consistent bool) *aeEntry {
		r := record(value, at, consistent)
		return &aeEntry{K: r.key, A: at, I: "w", H: B64(r.hash[:]), X: !consistent}
	}
	if d := decide(main, branch, aeCNSSSituation, "SITE-01", record("SO", 10, true), nil, entry("SO", 10, true)); len(d.changes) != 0 {
		t.Fatal("equal records sent")
	}
	if d := decide(main, branch, aeCNSSSituation, "SITE-01", record("SO", 10, true), nil, entry("CS", 20, true)); len(d.changes) != 0 {
		t.Fatal("the main site sent an older record over a newer one")
	}
	if d := decide(branch, main, aeCNSSSituation, "SITE-01", record("CS", 20, true), nil, entry("SO", 10, true)); len(d.changes) != 1 || d.changes[0].At != 20 {
		t.Fatalf("newer record not sent with its own time: %+v", d)
	}
	// Same clock, different value: the consistent copy wins, 1 ms later.
	if d := decide(branch, main, aeCNSSSituation, "SITE-01", record("SO", 10, true), nil, entry("XX", 10, false)); len(d.changes) != 1 || d.changes[0].At != 11 {
		t.Fatalf("consistent copy not sent: %+v", d)
	}
	if d := decide(main, branch, aeCNSSSituation, "SITE-01", record("XX", 10, false), nil, entry("SO", 10, true)); len(d.changes) != 0 {
		t.Fatal("drifted copy sent")
	}
	// Both consistent: rank decides, on both sides alike.
	if d := decide(main, branch, aeCNSSSituation, "SITE-01", record("SO", 10, true), nil, entry("CS", 10, true)); len(d.changes) != 1 {
		t.Fatal("main site did not win the tie")
	}
	if d := decide(branch, main, aeCNSSSituation, "SITE-01", record("CS", 10, true), nil, entry("SO", 10, true)); len(d.changes) != 0 {
		t.Fatal("branch also sent on the tie")
	}
	// Held here only: sent. Held there only: a newer delete here is sent,
	// an older one is not, and no delete without a tombstone.
	if d := decide(branch, main, aeCNSSSituation, "SITE-01", record("SO", 10, true), nil, nil); len(d.changes) != 1 {
		t.Fatal("record missing on the peer not sent")
	}
	newer, older := aeClock{At: 30, Kid: "w"}, aeClock{At: 5, Kid: "w"}
	if d := decide(main, branch, aeCNSSSituation, "SITE-01", nil, &newer, entry("SO", 10, true)); len(d.changes) != 1 || d.changes[0].At != 30 {
		t.Fatalf("newer delete not sent: %+v", d)
	}
	if d := decide(main, branch, aeCNSSSituation, "SITE-01", nil, &older, entry("SO", 10, true)); len(d.changes) != 0 {
		t.Fatal("older delete sent")
	}
	if d := decide(main, branch, aeCNSSSituation, "SITE-01", nil, nil, entry("SO", 10, true)); len(d.changes) != 0 {
		t.Fatal("absence without a tombstone sent as a delete")
	}
}
