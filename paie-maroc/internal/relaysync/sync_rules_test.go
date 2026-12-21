package relaysync

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Edits made while sync is off are queued, sent when it is turned back on,
// and conflicts are decided by their origin time (last writer wins), per
// record and per navette cell, the same way on both postes.
func TestPausedEditsSentOnResumeLastWriterWins(t *testing.T) {
	ctx := context.Background()
	relay := newFakeRelay(t)
	ownerDB, twinDB := openStore(t), openStore(t)
	options := func(db *store.Store) Options {
		return Options{Protocol: 1, ConfigPath: ConfigPath(t.TempDir()), State: StoreState{db}, Applier: StoreApplier{Target: db}}
	}
	owner, err := CreateGroup(ctx, options(ownerDB), relay.server.URL, "Société", "Siège")
	if err != nil {
		t.Fatal(err)
	}
	base := func(id, name string) payroll.Employee {
		return payroll.Employee{ID: id, FirstName: "Nadia", LastName: name, DaysWorked: 26, GrossCentimes: 800_000, SiteID: "SITE-01"}
	}
	emit := func(engine *Engine, at int64, kind string, data any) {
		t.Helper()
		change, err := NewChange(kind, "SITE-01", data)
		if err != nil {
			t.Fatal(err)
		}
		change.At = at
		if err := engine.Enqueue(ctx, change); err != nil {
			t.Fatal(err)
		}
	}
	for _, db := range []*store.Store{ownerDB, twinDB} {
		for _, id := range []string{"E1", "E2"} {
			if err := db.Upsert(ctx, base(id, "Origine")); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-11"}); err != nil {
			t.Fatal(err)
		}
	}
	token, _, err := owner.IssueToken(ctx, "", RoleAdmin, nil, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	twin, err := JoinGroup(ctx, options(twinDB), token, "Agence")
	if err != nil {
		t.Fatal(err)
	}
	for _, engine := range []*Engine{owner, twin, owner, twin} {
		if err := engine.SyncOnce(ctx); err != nil && !strings.Contains(err.Error(), "attente") {
			t.Fatal(err)
		}
	}
	// The twin turns sync off and edits; the owner edits meanwhile.
	if err := twin.SetEnabled(ctx, false); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli()
	headBefore := relay.head.Seq
	nav := func(day int, code string) NavetteData {
		return NavetteData{SiteID: "SITE-01", Month: "2026-11", Entries: []store.NavetteEntry{{EmployeeID: "E1", Day: day, Code: code}}}
	}
	// E1: twin's offline edit is older than the owner's → the owner's stays.
	_ = twinDB.Upsert(ctx, base("E1", "Twin-ancien"))
	emit(twin, now-30_000, KindEmployeeSave, base("E1", "Twin-ancien"))
	// E2: twin's offline edit is newer than the owner's → the twin's wins.
	_ = twinDB.Upsert(ctx, base("E2", "Twin-recent"))
	emit(twin, now, KindEmployeeSave, base("E2", "Twin-recent"))
	// Navette: day 3 newer on the owner, day 4 only on the twin.
	emit(twin, now-20_000, KindNavetteSave, NavetteData{SiteID: "SITE-01", Month: "2026-11",
		Entries: []store.NavetteEntry{{EmployeeID: "E1", Day: 3, Code: "MAL"}, {EmployeeID: "E1", Day: 4, Code: "CP"}}})
	if pending, _ := twinDB.CountRelayOutbox(ctx, relay.room); pending != 3 {
		t.Fatalf("twin outbox while off: %d, want 3", pending)
	}
	if relay.head.Seq != headBefore {
		t.Fatal("a poste with sync off sent its changes")
	}
	emit(owner, now-10_000, KindEmployeeSave, base("E1", "Siege-recent"))
	emit(owner, now-40_000, KindEmployeeSave, base("E2", "Siege-ancien"))
	emit(owner, now-5_000, KindNavetteSave, nav(3, "P"))
	if err := owner.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	// Sync back on: the queued edits leave, both postes converge.
	if err := twin.SetEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	twin.Stop() // driven step by step below
	for _, engine := range []*Engine{twin, owner, twin} {
		if err := engine.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if pending, _ := twinDB.CountRelayOutbox(ctx, relay.room); pending != 0 {
		t.Fatalf("twin outbox after resume: %d", pending)
	}
	for name, db := range map[string]*store.Store{"owner": ownerDB, "twin": twinDB} {
		e1, _ := db.GetEmployee(ctx, "E1")
		e2, _ := db.GetEmployee(ctx, "E2")
		if e1.LastName != "Siege-recent" || e2.LastName != "Twin-recent" {
			t.Fatalf("%s: E1 %q E2 %q", name, e1.LastName, e2.LastName)
		}
		rows, err := db.ListNavette(ctx, "SITE-01", "2026-11")
		if err != nil || len(rows) == 0 {
			t.Fatalf("%s navette %v %v", name, rows, err)
		}
		if rows[0].Days[3] != "P" || rows[0].Days[4] != "CGE" { // CP is stored as CGE
			t.Fatalf("%s navette day 3 %q day 4 %q", name, rows[0].Days[3], rows[0].Days[4])
		}
	}
}

// A kind added by a newer version is ignored by this one without any error
// (how an older client meets session.claim or period.archive).
func TestUnknownKindIsIgnoredWithoutError(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	twin := admitted(t, owner, RoleAdmin)
	raw, _ := json.Marshal(Change{Kind: "future.kind", Site: "SITE-01", Data: json.RawMessage(`{"x":1}`)})
	known, _ := json.Marshal(change(t, KindEmployeeSave, "SITE-01", "E9", "after"))
	if err := owner.state.EnqueueRelayChanges(context.Background(), "", []OutboxItem{{Scope: ScopePayroll, Change: raw}, {Scope: ScopePayroll, Change: known}}); err != nil {
		t.Fatal(err)
	}
	owner.sync(t)
	twin.sync(t)
	status := twin.engine.Status(context.Background())
	if status.LastError != "" || status.Skipped != 0 || status.LastSeq != relay.head.Seq {
		t.Fatalf("twin status after an unknown kind: %+v", status)
	}
	if _, values := twin.rec.snapshot(); values[KindEmployeeSave+"/E9"] != "after" {
		t.Fatalf("change after the unknown kind not applied: %v", values)
	}
}

// Large closed months travel compressed, each chunk under the event budget,
// and inflate back to the same pays.
func TestPeriodArchiveChunksAreCompressedAndBounded(t *testing.T) {
	snapshots := map[string]string{}
	for i := 0; i < 1500; i++ {
		employee := payroll.Employee{ID: fmt.Sprintf("E%05d", i), FirstName: "Nadia", LastName: strings.Repeat("Idrissi ", 20),
			SiteID: []string{"SITE-01", "SITE-02"}[i%2], GrossCentimes: int64(i * 1000), DaysWorked: 26}
		raw, _ := json.Marshal(employee)
		snapshots[employee.ID] = string(raw)
	}
	changes, err := PeriodArchiveChanges(store.PeriodCloseData{Period: "2025-01", ClosedAt: "2025-02-01 10:00:00", Snapshots: snapshots})
	if err != nil {
		t.Fatal(err)
	}
	rawSize, sent, got := 0, 0, map[string]string{}
	for _, snapshot := range snapshots {
		rawSize += len(snapshot)
	}
	for _, change := range changes[:len(changes)-1] {
		if change.Kind != KindPeriodArchive || len(change.Data) > blobChunkPayload+1024 {
			t.Fatalf("chunk %s of %d bytes", change.Kind, len(change.Data))
		}
		sent += len(change.Data)
		var data PeriodArchive
		_ = json.Unmarshal(change.Data, &data)
		part, err := inflateArchive(data.GZ)
		if err != nil {
			t.Fatal(err)
		}
		for id, snapshot := range part {
			if store.SnapshotSite(snapshot) != change.Site {
				t.Fatalf("%s in a %s chunk", id, change.Site)
			}
			got[id] = snapshot
		}
	}
	if store.SnapshotDigest(got) != store.SnapshotDigest(snapshots) {
		t.Fatal("archive does not inflate to the same pays")
	}
	if sent*3 > rawSize {
		t.Fatalf("archive %d bytes for %d raw: not compressed", sent, rawSize)
	}
	if last := changes[len(changes)-1]; last.Kind != KindPeriodArchiveClose || last.Site != "*" {
		t.Fatalf("last change %s %s", last.Kind, last.Site)
	}
}
