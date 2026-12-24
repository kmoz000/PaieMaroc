package relaysync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// flakyState is a real database whose record reads can be made to fail
// (a transient error in the middle of a round).
type flakyState struct {
	StoreState
	fail atomic.Bool
}

var errFlaky = errors.New("lecture interrompue")

func (s *flakyState) loadRecord(ctx context.Context, cache *recordCache, key string) (digestRecord, bool, error) {
	if s.fail.Load() {
		return digestRecord{}, false, errFlaky
	}
	return s.StoreState.loadRecord(ctx, cache, key)
}

type aeNode struct {
	engine *Engine
	db     *store.Store
	state  *flakyState
	ae     *antiEntropy
	ended  chan error
}

var aeEmployees = []payroll.Employee{
	{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456", CNSS: "123456784",
		RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000, SiteID: "SITE-01"},
	{ID: "EMP-0002", FirstName: "Omar", LastName: "Bennani", CIN: "AB654321", CNSS: "987654326",
		RIB: "011780000098765432101233", DaysWorked: 26, GrossCentimes: 700_000, SiteID: "SITE-02"},
	{ID: "EMP-0003", FirstName: "Sara", LastName: "Alaoui", CIN: "AB765432", CNSS: "456789123",
		DaysWorked: 26, GrossCentimes: 500_000, SiteID: "SITE-02"},
}

// aeStoreGroup creates a main site (owner) with the employees above and a
// second poste (a clone, or a branch of SITE-02), both synced.
func aeStoreGroup(t *testing.T, branch bool) (owner, other *aeNode, relay *fakeRelay) {
	t.Helper()
	ctx := context.Background()
	relay = newFakeRelay(t)
	node := func() (*aeNode, Options) {
		db := openStore(t)
		state := &flakyState{StoreState: StoreState{db}}
		return &aeNode{db: db, state: state, ended: make(chan error, 16)},
			Options{ConfigPath: ConfigPath(t.TempDir()), State: state, Applier: StoreApplier{Target: db, Blobs: NewBlobReassembler()}}
	}
	owner, ownerOptions := node()
	var err error
	if owner.engine, err = CreateGroup(ctx, ownerOptions, relay.server.URL, "Société", "Siège"); err != nil {
		t.Fatal(err)
	}
	var changes []Change
	for _, site := range []store.Site{{ID: "SITE-02", Name: "Annexe", Enabled: true}} {
		if _, err := owner.db.SaveSite(ctx, site); err != nil {
			t.Fatal(err)
		}
		change, _ := NewChange(KindSiteSave, site.ID, SiteData{ID: site.ID, Name: site.Name, Enabled: true})
		changes = append(changes, change)
	}
	for _, employee := range aeEmployees {
		if err := owner.db.Upsert(ctx, employee); err != nil {
			t.Fatal(err)
		}
		stored, err := owner.db.GetEmployee(ctx, employee.ID) // with its personUid, as the app sends it
		if err != nil {
			t.Fatal(err)
		}
		change, _ := NewChange(KindEmployeeSave, stored.SiteID, stored)
		changes = append(changes, change)
	}
	if err := owner.engine.Enqueue(ctx, changes...); err != nil {
		t.Fatal(err)
	}
	if err := owner.engine.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	kind, sites := InstallClone, []string(nil)
	if branch {
		kind, sites = InstallBranch, []string{"SITE-02"}
	}
	token, _, err := owner.engine.IssueToken(ctx, kind, RoleAdmin, sites, 1, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	other, otherOptions := node()
	if branch {
		otherOptions.Applier = StoreApplier{Target: other.db, Blobs: NewBlobReassembler(), Sites: func() string { return "SITE-02" }}
	}
	if other.engine, err = JoinGroup(ctx, otherOptions, token, "Second"); err != nil {
		t.Fatal(err)
	}
	_ = other.engine.SyncOnce(ctx) // pending
	for _, engine := range []*Engine{owner.engine, other.engine, owner.engine, other.engine} {
		if err := engine.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if status := other.engine.Status(ctx); status.Skipped != 0 || status.LastError != "" {
		t.Fatalf("second poste: %+v", status)
	}
	cfg := defaultAntiEntropyConfig
	cfg.OnConnect, cfg.Interval, cfg.Jitter, cfg.RoundTimeout, cfg.Cooldown = false, 0, 0, 3*time.Second, 0
	for _, n := range []*aeNode{owner, other} {
		n.ae = n.engine.antiEntropy()
		n.ae.setConfig(cfg)
		n.ae.mu.Lock()
		n.ae.nextSummary = time.Now().Add(time.Hour) // rounds started by the tests only
		ended := n.ended
		n.ae.onRoundEnd = func(_ string, _ bool, err error) {
			select {
			case ended <- err:
			default:
			}
		}
		n.ae.mu.Unlock()
	}
	return owner, other, relay
}

// digestOf computes a poste's digest now.
func (n *aeNode) digestOf(t *testing.T) *digestSet {
	t.Helper()
	ctx := context.Background()
	view, err := n.ae.view(ctx)
	if err != nil {
		t.Fatal(err)
	}
	set, err := computeDigest(ctx, n.state, view.seq, view.covers, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// sameDigests compares two digests over the domains both hold.
func sameDigests(a, b *digestSet, domains ...string) error {
	for _, domain := range domains {
		for _, entity := range aeEntities {
			da, db := a.entity(domain, entity), b.entity(domain, entity)
			if da.root == db.root {
				continue
			}
			for bucket := range da.buckets {
				if da.hashes[bucket] != db.hashes[bucket] {
					return fmt.Errorf("%s/%s bucket %d: %v vs %v", domain, entity, bucket, da.buckets[bucket], db.buckets[bucket])
				}
			}
		}
	}
	return nil
}

// converge publishes summaries from a until cond holds.
func converge(t *testing.T, a *aeNode, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		_ = a.ae.publishSummary(context.Background())
		time.Sleep(400 * time.Millisecond)
	}
	t.Fatal("not converged in time")
}

func lastName(t *testing.T, db *store.Store, id string) string {
	t.Helper()
	employee, err := db.GetEmployee(context.Background(), id)
	if errors.Is(err, store.ErrEmployeeNotFound) {
		return "<absent>"
	}
	if err != nil {
		t.Fatal(err)
	}
	return employee.LastName
}

func memberOf(engine *Engine) Member {
	status := engine.Status(context.Background())
	return Member{Kid: status.Kid, Role: status.Role, Sites: status.Sites, Kind: status.Kind}
}

// The same data reached by sync, or inserted in another order, gives the
// same digest.
func TestDigestEqualAcrossPostesAndOrders(t *testing.T) {
	owner, clone, _ := aeStoreGroup(t, false)
	if err := sameDigests(owner.digestOf(t), clone.digestOf(t), DomainCommon, "SITE-01", "SITE-02"); err != nil {
		t.Fatalf("synced postes differ: %v", err)
	}
	ctx := context.Background()
	a, b := openStore(t), openStore(t)
	withUID := func(employee payroll.Employee) payroll.Employee {
		employee.PersonUID = "person-" + employee.ID // as received from the group
		return employee
	}
	for i := range aeEmployees {
		_ = a.Upsert(ctx, withUID(aeEmployees[i]))
		_ = b.Upsert(ctx, withUID(aeEmployees[len(aeEmployees)-1-i]))
	}
	all := func(string) bool { return true }
	da, err := computeDigest(ctx, StoreState{a}, 0, all, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	db, _ := computeDigest(ctx, StoreState{b}, 0, all, time.Now())
	if err := sameDigests(da, db, "SITE-01", "SITE-02"); err != nil || da.records != db.records || da.records < 3 {
		t.Fatalf("insertion order changed the digest (%d/%d records): %v", da.records, db.records, err)
	}
}

// A row edited directly in one database is found and settled by
// last-writer-wins: the drifted copy (same clock) takes the consistent one;
// a copy with a newer clock wins even against the main site.
func TestAntiEntropyRepairsDriftToLWWWinner(t *testing.T) {
	ctx := context.Background()
	owner, clone, _ := aeStoreGroup(t, false)
	startNodes(t, &node{engine: owner.engine}, &node{engine: clone.engine})

	drifted := aeEmployees[0]
	drifted.LastName = "Modifié-en-base"
	if err := clone.db.Upsert(ctx, drifted); err != nil {
		t.Fatal(err)
	}
	converge(t, owner, func() bool { return lastName(t, clone.db, "EMP-0001") == "Idrissi" })
	if got := lastName(t, owner.db, "EMP-0001"); got != "Idrissi" {
		t.Fatalf("owner took the drifted value: %s", got)
	}

	// The clone holds a newer edit the owner never received: it wins.
	newer := aeEmployees[2]
	newer.LastName = "Plus-récent"
	change, _ := NewChange(KindEmployeeSave, newer.SiteID, newer)
	change.At = time.Now().Add(time.Minute).UnixMilli()
	if err := (StoreApplier{Target: clone.db}).Apply(ctx, memberOf(clone.engine), change); err != nil {
		t.Fatal(err)
	}
	converge(t, owner, func() bool { return lastName(t, owner.db, "EMP-0003") == "Plus-récent" })
	if got := lastName(t, clone.db, "EMP-0003"); got != "Plus-récent" {
		t.Fatalf("clone overwritten by the main site: %s", got)
	}
	waitFor(t, func() bool {
		return sameDigests(owner.digestOf(t), clone.digestOf(t), DomainCommon, "SITE-01", "SITE-02") == nil
	})
}

// A record deleted on one side: a newer delete is sent; a record missing
// without any delete is sent back.
func TestAntiEntropyTombstones(t *testing.T) {
	ctx := context.Background()
	owner, clone, _ := aeStoreGroup(t, false)
	startNodes(t, &node{engine: owner.engine}, &node{engine: clone.engine})

	data, _ := json.Marshal(EmployeeDelete{ID: "EMP-0002"})
	remove := Change{Kind: KindEmployeeDelete, Site: "SITE-02", Data: data, At: time.Now().UnixMilli()}
	if err := (StoreApplier{Target: owner.db}).Apply(ctx, memberOf(owner.engine), remove); err != nil {
		t.Fatal(err)
	}
	if lastName(t, owner.db, "EMP-0002") != "<absent>" {
		t.Fatal("delete not applied on the owner")
	}
	converge(t, owner, func() bool { return lastName(t, clone.db, "EMP-0002") == "<absent>" })

	if err := clone.db.Delete(ctx, "EMP-0003"); err != nil { // no tombstone: lost row
		t.Fatal(err)
	}
	converge(t, owner, func() bool { return lastName(t, clone.db, "EMP-0003") == "Alaoui" })
	if lastName(t, owner.db, "EMP-0002") != "<absent>" {
		t.Fatal("deleted employee came back")
	}
}

// A branch compares and repairs only its own site; the main site's other
// site never reaches it, and requests outside both claims are refused.
func TestAntiEntropyBranchScoping(t *testing.T) {
	ctx := context.Background()
	owner, branch, _ := aeStoreGroup(t, true)
	if lastName(t, branch.db, "EMP-0001") != "<absent>" {
		t.Fatal("setup: branch holds a SITE-01 employee")
	}
	view, _ := branch.ae.view(ctx)
	if view.covers("SITE-01") || view.keys(view.epoch, "SITE-01") != nil {
		t.Fatal("branch can read SITE-01 digests")
	}
	ownerView, _ := owner.ae.view(ctx)
	if checkDomain(ownerView, memberOf(branch.engine), "SITE-01") == nil {
		t.Fatal("owner would answer a branch about SITE-01")
	}
	if digest := branch.digestOf(t); len(digest.tree["SITE-01"]) != 0 {
		t.Fatal("branch digests SITE-01")
	}
	startNodes(t, &node{engine: owner.engine}, &node{engine: branch.engine})
	drifted := aeEmployees[1]
	drifted.LastName = "Écart"
	if err := branch.db.Upsert(ctx, drifted); err != nil {
		t.Fatal(err)
	}
	converge(t, owner, func() bool { return lastName(t, branch.db, "EMP-0002") == "Bennani" })
	if lastName(t, branch.db, "EMP-0001") != "<absent>" {
		t.Fatal("SITE-01 employee leaked to the branch")
	}
}

// A round cut by a disconnect or a read error queues nothing and frees the
// slot; the next round repairs.
func TestAntiEntropyTransientAndDisconnect(t *testing.T) {
	ctx := context.Background()
	owner, clone, relay := aeStoreGroup(t, false)
	drifted := aeEmployees[0]
	drifted.LastName = "Coupure"
	if err := clone.db.Upsert(ctx, drifted); err != nil {
		t.Fatal(err)
	}
	// Owner offline: the clone's request is never answered, the round expires.
	ownerView, _ := owner.ae.view(ctx)
	summary, err := owner.ae.summary(ctx, ownerView)
	if err != nil {
		t.Fatal(err)
	}
	if err := clone.ae.startRound(ctx, owner.engine.identity.Kid(), summary); err != nil {
		t.Fatal(err)
	}
	if err := <-clone.ended; !errors.Is(err, errAETimeout) {
		t.Fatalf("round end: %v", err)
	}
	if pending, _ := clone.db.CountRelayOutbox(ctx, relay.room); pending != 0 {
		t.Fatal("expired round queued changes")
	}
	// Reads failing on the owner while it answers: nothing sent, slot freed.
	startNodes(t, &node{engine: owner.engine}, &node{engine: clone.engine})
	// The stale request is caught up after reconnecting and answered; that
	// round then expires on the owner (its initiator is gone).
	time.Sleep(time.Second)
	waitFor(t, func() bool {
		owner.ae.mu.Lock()
		defer owner.ae.mu.Unlock()
		return owner.ae.round == nil
	})
	for len(owner.ended) > 0 {
		<-owner.ended
	}
	owner.state.fail.Store(true)
	_ = owner.ae.publishSummary(ctx)
	select {
	case err := <-owner.ended:
		if !errors.Is(err, errFlaky) {
			t.Fatalf("owner round end: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no round on the read error")
	}
	if lastName(t, clone.db, "EMP-0001") != "Coupure" {
		t.Fatal("repaired despite the failed round")
	}
	owner.state.fail.Store(false)
	converge(t, owner, func() bool { return lastName(t, clone.db, "EMP-0001") == "Idrissi" })
}

// Live edits made while rounds run keep last-writer-wins: the newest edit
// ends up everywhere, and the drift is repaired too.
func TestAntiEntropyWithLiveEdits(t *testing.T) {
	ctx := context.Background()
	owner, clone, _ := aeStoreGroup(t, false)
	startNodes(t, &node{engine: owner.engine}, &node{engine: clone.engine})
	drifted := aeEmployees[0]
	drifted.LastName = "Dérive"
	if err := clone.db.Upsert(ctx, drifted); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		live := aeEmployees[2]
		for i := 1; i <= 5; i++ {
			live.LastName = fmt.Sprintf("Direct-%d", i)
			if err := clone.db.Upsert(ctx, live); err == nil {
				change, _ := NewChange(KindEmployeeSave, live.SiteID, live)
				_ = clone.engine.Enqueue(ctx, change)
			}
			_ = owner.ae.publishSummary(ctx)
			time.Sleep(150 * time.Millisecond)
		}
	}()
	<-done
	converge(t, owner, func() bool {
		return lastName(t, clone.db, "EMP-0001") == "Idrissi" &&
			lastName(t, owner.db, "EMP-0003") == "Direct-5" && lastName(t, clone.db, "EMP-0003") == "Direct-5"
	})
}
