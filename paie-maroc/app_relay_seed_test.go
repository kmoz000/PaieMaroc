package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Data recorded before the group exists (leaves, the navette of a closed
// month and of an open one) is in the group seed, and a poste joining
// receives all of it through the strict apply path (e2e m1b/s1b: B joined
// with none of A's leaves).
func TestRelaySeedCarriesDataRecordedBeforeTheGroup(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	if _, err := a.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	employee := payroll.Employee{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456", CNSS: "123456784",
		RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000, SiteID: "SITE-01", HireDate: "2024-01-01"}
	if _, err := a.SaveEmployee(employee); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveEmployeeLeave(store.LeaveInput{EmployeeID: "EMP-0001", LeaveType: "conge_paye", StartDate: "2026-09-14",
		EndDate: "2026-09-15", Days: 2, Status: "approved", Note: "avant le groupe"}); err != nil {
		t.Fatal(err)
	}
	for _, month := range []string{"2026-09", "2026-10"} {
		if _, err := a.CreatePeriod(store.CreatePeriodInput{Period: month}); err != nil {
			t.Fatal(err)
		}
		if err := a.SaveNavetteEntry(store.NavetteEntry{SiteID: "SITE-01", Month: month, EmployeeID: "EMP-0001", Day: 14, Code: "CP"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.store.ClosePeriod(ctx, "2026-09"); err != nil {
		t.Fatal(err)
	}

	// The group is created: the seed goes to the outbox.
	dir := t.TempDir()
	room := "0123456789abcdef0123456789abcdef"
	cfg := &relaysync.Config{Version: 1, RelayURL: "http://127.0.0.1:9", Room: room, Seeds: relaysync.NewIdentity().Seeds(),
		Enabled: true, Status: relaysync.StatusActive, Role: relaysync.RoleOwner, Sites: "*"}
	if err := relaysync.SaveConfig(relaysync.ConfigPath(dir), cfg); err != nil {
		t.Fatal(err)
	}
	a.relay = &relayRuntime{dataDir: dir, ctx: ctx}
	engine, err := relaysync.NewEngine(a.relayOptions())
	if err != nil {
		t.Fatal(err)
	}
	a.relay.engine = engine
	if err := a.relaySeed(ctx, engine); err != nil {
		t.Fatal(err)
	}
	items, err := a.store.RelayOutbox(ctx, room, 10_000)
	if err != nil {
		t.Fatal(err)
	}

	// A joiner applies the seed (strict model, last writer wins).
	b := newTestApp(t)
	author := relaysync.Member{Kid: "kid-a", Label: "Siège", Role: relaysync.RoleOwner, Sites: "*", Kind: relaysync.InstallMain}
	applier := relaysync.StoreApplier{Target: b.store, Blobs: relaysync.NewBlobReassembler()}
	kinds := map[string]int{}
	for _, item := range items {
		var change relaysync.Change
		if err := json.Unmarshal(item.Change, &change); err != nil {
			t.Fatal(err)
		}
		kinds[change.Kind]++
		if change.Kind == relaysync.KindPeriodArchive || change.Kind == relaysync.KindPeriodArchiveClose {
			continue // closed-month archives: covered by their own tests
		}
		if err := applier.ApplyStrict(ctx, author, change); err != nil {
			t.Fatalf("%s: %v", change.Kind, err)
		}
	}
	if kinds[relaysync.KindLeaveSave] != 1 {
		t.Fatalf("seed kinds %v: want the leave", kinds)
	}
	leaves, err := b.store.ListLeaves(ctx, "EMP-0001")
	if err != nil || len(leaves) != 1 || leaves[0].Note != "avant le groupe" {
		t.Fatalf("joiner leaves %+v (%v)", leaves, err)
	}
	for _, month := range []string{"2026-09", "2026-10"} {
		rows, err := b.store.ListNavette(ctx, "", month)
		if err != nil || len(rows) != 1 || rows[0].Days[14] != "CGE" {
			t.Fatalf("joiner navette %s: %+v (%v)", month, rows, err)
		}
	}
}
