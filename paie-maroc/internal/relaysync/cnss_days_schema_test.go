package relaysync

import (
	"context"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// cnssDays (navette per-day CNSS count) is a version-4 field of the employee
// records: stamped in Ext so a version-3 poste sets it aside, never refuses.
func TestSchemaCNSSDaysStamped(t *testing.T) {
	employee := baseEmployee()
	employee.CNSSDays = 26
	for kind, data := range map[string]any{
		KindEmployeeSave:       employee,
		KindPeriodEmployeeSave: PeriodEmployee{Period: "2026-11", Employee: employee},
	} {
		change, err := NewChange(kind, "SITE-01", data)
		if err != nil {
			t.Fatal(err)
		}
		stampSchema(&change)
		if change.Ext["cnssDays"] != 4 {
			t.Fatalf("%s: Ext = %v, want cnssDays at 4", kind, change.Ext)
		}
		if fault := CheckChange(wire(t, change)); fault != nil {
			t.Fatalf("%s refused: %v", kind, fault)
		}
	}
	if !AddedSince(KindEmployeeSave, "cnssDays", 3) || AddedSince(KindEmployeeSave, "cnssDays", 4) {
		t.Fatal("AddedSince(cnssDays) wrong")
	}
}

// A received month line keeps the CNSS days its sender resolved (navette
// applied there): the receiver's line still holds the old days, and
// resolving them against it (keptCNSSDays) dropped them, so the postes never
// agreed (e2e m16).
func TestReceivedPeriodLineKeepsSentCNSSDays(t *testing.T) {
	ctx := context.Background()
	db := openStore(t)
	employee := baseEmployee()
	if err := db.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-11"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SavePeriodEmployee(ctx, "2026-11", employee); err != nil {
		t.Fatal(err)
	}
	employee.DaysWorked, employee.CNSSDays = 24, 25
	change, err := NewChange(KindPeriodEmployeeSave, "SITE-01", PeriodEmployee{Period: "2026-11", Employee: employee})
	if err != nil {
		t.Fatal(err)
	}
	change.At, change.SV = t0, SchemaVersion
	owner := Member{Kid: "kid-owner", Role: RoleOwner, Sites: "*"}
	if err := (StoreApplier{Target: db}).ApplyStrict(ctx, owner, change); err != nil {
		t.Fatal(err)
	}
	page, err := db.ListPeriodEmployees(ctx, "2026-11", "", "", 10)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("lines %+v %v", page.Items, err)
	}
	if got := page.Items[0]; got.DaysWorked != 24 || got.CNSSDays != 25 {
		t.Fatalf("days %d, cnssDays %d, want 24 and 25 as sent", got.DaysWorked, got.CNSSDays)
	}
	// A poste of model 3 (0.5.34) sends no cnssDays: the count held here stays.
	employee.CNSSDays, employee.Dependants = 0, 2
	older, err := NewChange(KindPeriodEmployeeSave, "SITE-01", PeriodEmployee{Period: "2026-11", Employee: employee})
	if err != nil {
		t.Fatal(err)
	}
	older.At, older.SV = t0+1000, 3
	if err := (StoreApplier{Target: db}).ApplyStrict(ctx, owner, older); err != nil {
		t.Fatal(err)
	}
	if page, err = db.ListPeriodEmployees(ctx, "2026-11", "", "", 10); err != nil {
		t.Fatal(err)
	}
	if got := page.Items[0]; got.Dependants != 2 || got.CNSSDays != 25 {
		t.Fatalf("after a model-3 save: dependants %d, cnssDays %d, want 2 and 25 kept", got.Dependants, got.CNSSDays)
	}
}
