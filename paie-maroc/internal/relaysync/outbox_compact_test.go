package relaysync

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// While sync is off, 100 000 saves of 1 000 records leave about one queued
// row per record (each with the union of its changed fields and the newest
// data); on resume the backlog leaves in several events, each under the
// event budget, and the other poste ends with the newest values.
func TestOutboxCompactsWhileOffAndResumesInBatches(t *testing.T) {
	ctx := context.Background()
	relay := newFakeRelay(t)
	ownerDB, twinDB := openStore(t), openStore(t)
	options := func(db *store.Store) Options {
		return Options{Protocol: 1, ConfigPath: ConfigPath(t.TempDir()), State: StoreState{db},
			Applier: StoreApplier{Target: db, Blobs: NewBlobReassembler()}}
	}
	owner, err := CreateGroup(ctx, options(ownerDB), relay.server.URL, "Société", "Siège")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := owner.IssueToken(ctx, "", RoleAdmin, nil, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	twin, err := JoinGroup(ctx, options(twinDB), token, "Site 2")
	if err != nil {
		t.Fatal(err)
	}
	for _, engine := range []*Engine{owner, twin, owner, twin} {
		if err := engine.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := owner.SetEnabled(ctx, false); err != nil {
		t.Fatal(err)
	}
	// 10 rounds of 1 000 records by default (10 000 edits): enough to prove the
	// compaction and the batched resume. PAIEMAROC_STRESS=1 runs the full
	// 100 000 edits (too slow for the Windows CI runner's PostgreSQL).
	const records = 1000
	rounds := 10
	if os.Getenv("PAIEMAROC_STRESS") == "1" {
		rounds = 100
	}
	for round := 0; round < rounds; round++ {
		batch := make([]Change, 0, records)
		for i := 0; i < records; i++ {
			employee := baseEmployee()
			employee.ID = fmt.Sprintf("BULK-%04d", i)
			employee.LastName = fmt.Sprintf("Import%d", round)
			if round%2 == 1 {
				employee.JobTitle = fmt.Sprintf("Poste%d", round)
			}
			change, err := NewChange(KindEmployeeSave, employee.SiteID, employee)
			if err != nil {
				t.Fatal(err)
			}
			batch = append(batch, change)
		}
		if err := owner.Enqueue(ctx, batch...); err != nil {
			t.Fatal(err)
		}
	}
	pending, _ := ownerDB.CountRelayOutbox(ctx, relay.room)
	if pending > records+10 {
		t.Fatalf("%d edits to %d records left %d queued rows", records*rounds, records, pending)
	}
	items, _ := ownerDB.RelayOutbox(ctx, relay.room, 1)
	var first Change
	if err := json.Unmarshal(items[0].Change, &first); err != nil || first.Fields["lastName"] == 0 || first.Fields["jobTitle"] == 0 {
		t.Fatalf("compacted row lost changed fields: %v %v", first.Fields, err)
	}

	before := relay.head.Seq
	for round := 0; round < 200; round++ {
		if err := owner.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if left, _ := ownerDB.CountRelayOutbox(ctx, relay.room); left == 0 {
			break
		}
	}
	if left, _ := ownerDB.CountRelayOutbox(ctx, relay.room); left != 0 {
		t.Fatalf("still queued after resume: %d", left)
	}
	events := relay.head.Seq - before
	if events < 2 {
		t.Fatalf("backlog of %d rows sent in %d event(s), not in batches", pending, events)
	}
	for _, event := range relay.events[before:] {
		raw, _ := json.Marshal(event)
		// The per-event budget (160 KiB of changes) once encrypted and base64-encoded.
		if len(raw) > (160<<10)*4/3+(16<<10) {
			t.Fatalf("event %d of %d bytes", event.Seq, len(raw))
		}
	}
	for round := 0; round < 200; round++ {
		if err := twin.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if seq, _, _, _ := twinDB.RelayCursor(ctx, relay.room); seq == relay.head.Seq {
			break
		}
	}
	got, err := twinDB.GetEmployee(ctx, "BULK-0999")
	if err != nil || got.LastName != fmt.Sprintf("Import%d", rounds-1) || got.JobTitle != fmt.Sprintf("Poste%d", rounds-1) {
		t.Fatalf("twin: %+v %v", got, err)
	}
	if page, _ := twinDB.List(ctx, "", "BULK-", 10); page.Total < records {
		t.Fatalf("twin holds %d employees", page.Total)
	}
}

// A poste without a real role (pending, revoked) queues nothing while off
// and its emits do not fail.
func TestEnqueueWhileOffWithoutARoleSkipsSilently(t *testing.T) {
	ctx := context.Background()
	relay := newFakeRelay(t)
	db := openStore(t)
	engine, err := CreateGroup(ctx, Options{Protocol: 1, ConfigPath: ConfigPath(t.TempDir()), State: StoreState{db}}, relay.server.URL, "Société", "Siège")
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.SetEnabled(ctx, false); err != nil {
		t.Fatal(err)
	}
	change, _ := NewChange(KindEmployeeSave, "SITE-01", baseEmployee())
	for name, set := range map[string]func(*Status){
		"pending role": func(s *Status) { s.Role = "" },
		"pending":      func(s *Status) { s.Membership = StatusPending },
		"revoked":      func(s *Status) { s.Membership = StatusRevoked },
	} {
		engine.syncStatusFromConfig()
		engine.setStatus(set)
		if err := engine.Enqueue(ctx, change); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if n, _ := db.CountRelayOutbox(ctx, relay.room); n != 0 {
			t.Fatalf("%s: %d queued", name, n)
		}
	}
}
