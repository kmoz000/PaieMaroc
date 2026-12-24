package relaysync

import (
	"context"
	"errors"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// A branch's own site identity, logo included (blob chunks on the common
// domain), reaches another branch that holds no record of that site.
func TestSiteIdentityOfAnotherBranchAppliesWithoutItsSiteRecord(t *testing.T) {
	ctx := context.Background()
	marrakech := openStore(t)
	agadir := Member{Kid: "kid-agadir", Label: "Agadir", Role: RoleAdmin, Sites: "SITE-02", Kind: InstallBranch}
	applier := StoreApplier{Target: marrakech, Blobs: NewBlobReassembler(), Sites: func() string { return "SITE-03" }}
	identity := store.SiteIdentity{LegalName: "Valori Agadir SARL", City: "Agadir",
		Letterhead: &hrdocs.Letterhead{LogoPNG: noisyLetterheadLogo(t)}}
	changes, err := ChunkedChanges(KindSiteIdentitySave, "SITE-02", SiteIdentityData{SiteID: "SITE-02", Identity: identity})
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) < 2 {
		t.Fatalf("logo not chunked (%d change): the test would not cover blob.chunk", len(changes))
	}
	for _, change := range changes {
		change.SV = SchemaVersion
		if err := applier.ApplyStrict(ctx, agadir, change); err != nil {
			t.Fatalf("%s: %v", change.Kind, err)
		}
	}
	got, err := marrakech.GetSiteIdentities(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got["SITE-02"].LegalName != "Valori Agadir SARL" || got["SITE-02"].Letterhead == nil || got["SITE-02"].Letterhead.LogoPNG == "" {
		t.Fatalf("identity of SITE-02 on another branch: %+v", got["SITE-02"])
	}
	// The user-facing save still requires the site.
	if _, err := marrakech.SaveSiteIdentity(ctx, "SITE-09", identity); err == nil {
		t.Fatal("local save of an unknown site accepted")
	}
}

// A conforming change this poste's data refuses is quarantined with a fault
// code (counted), not left as a lastError behind a caught-up cursor.
func TestApplyRefusalIsQuarantined(t *testing.T) {
	ctx := context.Background()
	db := openStore(t)
	employee := validEmployee("E-REF", "SITE-01")
	if err := db.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	branch := Member{Kid: "kid-branch", Role: RoleAdmin, Sites: "SITE-02", Kind: InstallBranch}
	moved := employee
	moved.SiteID = "SITE-02"
	change, err := NewChange(KindEmployeeSave, "SITE-02", moved)
	if err != nil {
		t.Fatal(err)
	}
	change.SV = SchemaVersion
	err = StoreApplier{Target: db}.ApplyStrict(withEventMeta(ctx, Event{Seq: 41}), branch, change)
	var fault *Fault
	if !errors.As(err, &fault) || fault.Code != FaultApplyRefused || !errors.Is(err, errOutsideSites) {
		t.Fatalf("refusal: %v", err)
	}
	if count, err := db.CountQuarantinedChanges(ctx); err != nil || count != 1 {
		t.Fatalf("quarantined %d (%v)", count, err)
	}
	if got, _ := db.GetEmployee(ctx, "E-REF"); got.SiteID != "SITE-01" {
		t.Fatalf("refused change written: %+v", got)
	}
}

// An employee.save putting an employee on a site this branch does not hold
// leaves no copy here (and removes a stale one).
func TestEmployeeSaveOutsideTheBranchLeavesNoCopy(t *testing.T) {
	ctx := context.Background()
	db := openStore(t)
	employee := validEmployee("E-MOV", "SITE-02")
	if err := db.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	owner := Member{Kid: "kid-owner", Role: RoleOwner, Sites: "*", Kind: InstallMain}
	applier := StoreApplier{Target: db, Sites: func() string { return "SITE-02" }}
	moved := employee
	moved.SiteID = "SITE-03"
	for _, id := range []string{"E-MOV", "E-NEW"} {
		moved.ID = id
		change, err := NewChange(KindEmployeeSave, "SITE-03", moved)
		if err != nil {
			t.Fatal(err)
		}
		change.SV = SchemaVersion
		if err := applier.ApplyStrict(ctx, owner, change); err != nil {
			t.Fatal(err)
		}
		if _, err := db.GetEmployee(ctx, id); err == nil {
			t.Fatalf("branch SITE-02 holds %s on SITE-03", id)
		}
	}
	// Unknown sites (hook not settled): nothing is removed.
	if err := db.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	moved.ID = "E-MOV"
	change, _ := NewChange(KindEmployeeSave, "SITE-03", moved)
	change.SV = SchemaVersion
	if err := (StoreApplier{Target: db, Sites: func() string { return "" }}).ApplyStrict(ctx, owner, change); err != nil {
		t.Fatal(err)
	}
	if got, err := db.GetEmployee(ctx, "E-MOV"); err != nil || got.SiteID != "SITE-03" {
		t.Fatalf("without known sites: %+v %v", got, err)
	}
}
