package relaysync

import (
	"context"
	"slices"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Matricules across sites over the relay: an incoming employee whose
// matricule belongs to another person here is refused and recorded as a
// conflict; the same person is updated; « Retirer de ce mois » is synced;
// only the main site sets the numbering scheme; installation codes are
// unique in the group (first claim wins).
func TestRelayMatriculeIdentityRosterAndNumbering(t *testing.T) {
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
	token, _, err := owner.IssueToken(ctx, "", RoleAdmin, nil, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	twin, err := JoinGroup(ctx, options(twinDB), token, "Agence")
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	enqueue := func(engine *Engine, kind, site string, data any) {
		t.Helper()
		change, err := NewChange(kind, site, data)
		if err != nil {
			t.Fatal(err)
		}
		if err := engine.Enqueue(ctx, change); err != nil {
			t.Fatal(err)
		}
	}
	sync := func() {
		t.Helper()
		for _, engine := range []*Engine{owner, twin, owner} {
			if err := engine.SyncOnce(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}

	// Both installations registered a different person as EMP-0001 (same
	// number typed by hand on each side) before syncing.
	nadia := payroll.Employee{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456",
		RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000, SiteID: "SITE-01"}
	if err := ownerDB.Upsert(ctx, nadia); err != nil {
		t.Fatal(err)
	}
	omar := nadia
	omar.FirstName, omar.LastName, omar.CIN = "Omar", "Tazi", "CD654321"
	if err := twinDB.Upsert(ctx, omar); err != nil {
		t.Fatal(err)
	}
	stored, _ := ownerDB.GetEmployee(ctx, "EMP-0001")
	enqueue(owner, KindEmployeeSave, "SITE-01", stored)
	sync()

	got, err := twinDB.GetEmployee(ctx, "EMP-0001")
	if err != nil || got.FirstName != "Omar" || got.CIN != "CD654321" {
		t.Fatalf("twin record overwritten by another person: %+v, %v", got, err)
	}
	conflicts, err := twinDB.OpenSyncConflicts(ctx)
	if err != nil || len(conflicts) != 1 || conflicts[0].EntityID != "EMP-0001" || conflicts[0].AuthorLabel != "Siège" {
		t.Fatalf("twin conflicts = %+v, %v", conflicts, err)
	}
	if status := twin.Status(ctx); status.LastError == "" {
		t.Fatalf("refusal not reported in the sync status: %+v", status)
	}
	// The month record of the other person is refused too.
	if _, err := ownerDB.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	if _, err := twinDB.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	stored.DaysWorked = 12
	enqueue(owner, KindPeriodEmployeeSave, "SITE-01", PeriodEmployee{Period: "2026-10", Employee: stored})
	sync()
	if got, _ := twinDB.GetPeriodEmployee(ctx, "2026-10", "EMP-0001"); got.FirstName != "Omar" || got.DaysWorked == 12 {
		t.Fatalf("twin month overwritten by another person: %+v", got)
	}

	// A new person from the main site is created on the twin, then updated
	// (same person) and removed from the month.
	created, err := ownerDB.CreateEmployee(ctx, payroll.Employee{FirstName: "Sara", LastName: "Bennani", CIN: "EF112233",
		RIB: "007780000000000000000196", DaysWorked: 26, GrossCentimes: 700_000, SiteID: "SITE-01"})
	if err != nil {
		t.Fatal(err)
	}
	enqueue(owner, KindEmployeeSave, "SITE-01", created)
	sync()
	if _, err := twinDB.AddEmployeesToPeriod(ctx, "2026-10", []string{created.ID}); err != nil {
		t.Fatal(err)
	}
	created.JobTitle = "Comptable"
	enqueue(owner, KindEmployeeSave, "SITE-01", created)
	enqueue(owner, KindPeriodEmployeeRemove, "SITE-01", PeriodEmployeeRemove{Period: "2026-10", EmployeeID: created.ID})
	sync()
	if got, _ := twinDB.GetEmployee(ctx, created.ID); got.JobTitle != "Comptable" || got.PersonUID != created.PersonUID {
		t.Fatalf("same person not updated on the twin: %+v", got)
	}
	page, err := twinDB.ListPeriodEmployees(ctx, "2026-10", "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range page.Items {
		if item.ID == created.ID {
			t.Fatalf("removal not synced: %+v", page.Items)
		}
	}

	// Numbering: the main site's scheme is applied, an admin's is refused.
	scheme := store.DefaultMatriculeScheme()
	scheme.Prefix = "RX"
	enqueue(owner, KindMatriculeScheme, "*", scheme.SharedScheme())
	sync()
	if got, _ := twinDB.GetMatriculeScheme(ctx); got.Prefix != "RX" {
		t.Fatalf("twin scheme = %+v", got)
	}
	scheme.Prefix = "ZZ"
	enqueue(twin, KindMatriculeScheme, "*", scheme.SharedScheme())
	sync()
	if got, _ := ownerDB.GetMatriculeScheme(ctx); got.Prefix == "ZZ" {
		t.Fatal("main site accepted a numbering scheme from a non-owner")
	}

	// Installation codes: the twin claims the owner's code after it.
	enqueue(owner, KindInstallationCode, "*", InstallationCode{Code: "SIEGE"})
	sync()
	enqueue(twin, KindInstallationCode, "SITE-01", InstallationCode{Code: "SIEGE"})
	sync()
	for name, db := range map[string]*store.Store{"owner": ownerDB, "twin": twinDB} {
		if kid, _ := db.InstallationCodeOwner(ctx, "SIEGE"); kid != owner.Status(ctx).Kid {
			t.Fatalf("%s: SIEGE owned by %q", name, kid)
		}
		conflicts, _ := db.OpenSyncConflicts(ctx)
		kinds := []string{}
		for _, conflict := range conflicts {
			kinds = append(kinds, conflict.Kind)
		}
		if !slices.Contains(kinds, store.ConflictInstallationCode) {
			t.Fatalf("%s: duplicate installation code not recorded: %+v", name, conflicts)
		}
	}
}
