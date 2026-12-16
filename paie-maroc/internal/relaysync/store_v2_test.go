package relaysync

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// v2 month close: snapshots are split by the employee's site and the close
// marker carries one count/digest per site.
func TestPeriodCloseChangesV2SplitsBySite(t *testing.T) {
	snapshot := func(id, site string) string {
		raw, _ := json.Marshal(payroll.Employee{ID: id, SiteID: site})
		return string(raw)
	}
	data := store.PeriodCloseData{Period: "2026-11", ClosedAt: "2026-12-01T10:00:00Z", Snapshots: map[string]string{
		"E1": snapshot("E1", "SITE-01"), "E2": snapshot("E2", ""), "E3": snapshot("E3", "SITE-02"),
	}}
	changes, err := PeriodCloseChangesV2(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 3 || DomainOf(changes[0]) != "SITE-01" || DomainOf(changes[1]) != "SITE-02" || DomainOf(changes[2]) != DomainCommon {
		t.Fatalf("changes %+v", changes)
	}
	var marker PeriodClose
	_ = json.Unmarshal(changes[2].Data, &marker)
	site1 := map[string]string{"E1": data.Snapshots["E1"], "E2": data.Snapshots["E2"]}
	if marker.Sites["SITE-01"] != (store.SiteCloseDigest{Count: 2, Digest: store.SnapshotDigest(site1)}) || marker.Sites["SITE-02"].Count != 1 || marker.Count != 0 {
		t.Fatalf("manifest %+v", marker)
	}
}

// Two real databases in a v2 group: the main site closes a month with
// employees of two sites; a branch of SITE-02 closes it with its employee
// only and never receives the other one.
func TestStoreV2BranchPeriodClose(t *testing.T) {
	ctx := context.Background()
	relay := newFakeRelay(t)
	ownerDB, branchDB := openStore(t), openStore(t)
	owner, err := CreateGroup(ctx, Options{ConfigPath: ConfigPath(t.TempDir()), State: StoreState{ownerDB}, Applier: StoreApplier{Target: ownerDB}},
		relay.server.URL, "Société", "Siège")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := owner.IssueToken(ctx, InstallBranch, RoleAdmin, []string{"SITE-02"}, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	branchSites := func() string { return "SITE-02" }
	branch, err := JoinGroup(ctx, Options{ConfigPath: ConfigPath(t.TempDir()), State: StoreState{branchDB},
		Applier: StoreApplier{Target: branchDB, Sites: branchSites}}, token, "Annexe")
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	employees := []payroll.Employee{
		{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456", CNSS: "123456784",
			RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000, SiteID: "SITE-01"},
		{ID: "EMP-0002", FirstName: "Omar", LastName: "Bennani", CIN: "AB654321", CNSS: "987654326",
			RIB: "011780000098765432101233", DaysWorked: 26, GrossCentimes: 700_000, SiteID: "SITE-02"},
	}
	var changes []Change
	if _, err := ownerDB.SaveSite(ctx, store.Site{ID: "SITE-02", Name: "Annexe"}); err != nil {
		t.Fatal(err)
	}
	site, _ := NewChange(KindSiteSave, "SITE-02", SiteData{ID: "SITE-02", Name: "Annexe", Enabled: true})
	changes = append(changes, site)
	for _, employee := range employees {
		if err := ownerDB.Upsert(ctx, employee); err != nil {
			t.Fatal(err)
		}
		change, _ := NewChange(KindEmployeeSave, employee.SiteID, employee)
		changes = append(changes, change)
	}
	if _, err := ownerDB.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-11"}); err != nil {
		t.Fatal(err)
	}
	create, _ := NewChange(KindPeriodCreate, "*", store.CreatePeriodInput{Period: "2026-11"})
	changes = append(changes, create)
	if err := owner.Enqueue(ctx, changes...); err != nil {
		t.Fatal(err)
	}
	if err := ownerDB.ClosePeriod(ctx, "2026-11"); err != nil {
		t.Fatal(err)
	}
	closed, err := ownerDB.PeriodCloseSnapshots(ctx, "2026-11")
	if err != nil {
		t.Fatal(err)
	}
	closeChanges, err := PeriodCloseChangesV2(closed)
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.Enqueue(ctx, closeChanges...); err != nil {
		t.Fatal(err)
	}
	if err := owner.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if err := branch.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if status := branch.Status(ctx); status.Skipped != 0 || status.LastError != "" {
		t.Fatalf("branch apply errors: %+v", status)
	}
	if _, err := branchDB.GetEmployee(ctx, "EMP-0001"); err == nil {
		t.Fatal("branch received a SITE-01 employee")
	}
	period, err := branchDB.GetPeriod(ctx, "2026-11")
	if err != nil || period.Status != store.PeriodClosed {
		t.Fatalf("branch month %+v, %v", period, err)
	}
	branchClosed, err := branchDB.PeriodCloseSnapshots(ctx, "2026-11")
	if err != nil {
		t.Fatal(err)
	}
	if len(branchClosed.Snapshots) != 1 || branchClosed.Snapshots["EMP-0002"] != closed.Snapshots["EMP-0002"] {
		t.Fatalf("branch closed month %v", branchClosed.Snapshots)
	}
}

// An employee moved to another site: the employee.delete sent on the old
// site's domain removes only a copy still on that site (a branch's stale
// copy), never the employee an instance already has on the new site.
func TestStoreV2EmployeeDeleteOnlyRemovesCopyOnThatSite(t *testing.T) {
	ctx := context.Background()
	db := openStore(t)
	if _, err := db.SaveSite(ctx, store.Site{ID: "SITE-03", Name: "Plage"}); err != nil {
		t.Fatal(err)
	}
	moved := payroll.Employee{ID: "EMP-0007", FirstName: "Sara", LastName: "Alaoui", CIN: "AB765432",
		DaysWorked: 26, GrossCentimes: 500_000, SiteID: "SITE-03"}
	if err := db.Upsert(ctx, moved); err != nil {
		t.Fatal(err)
	}
	applier := StoreApplier{Target: db}
	owner := Member{Kid: "owner", Role: RoleOwner, Sites: "*"}
	data, _ := json.Marshal(EmployeeDelete{ID: moved.ID})
	if err := applier.Apply(ctx, owner, Change{Kind: KindEmployeeDelete, Site: "SITE-02", Data: data}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetEmployee(ctx, moved.ID); err != nil {
		t.Fatal("employee on its new site deleted by the old site's delete")
	}
	if err := applier.Apply(ctx, owner, Change{Kind: KindEmployeeDelete, Site: "SITE-03", Data: data}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetEmployee(ctx, moved.ID); err == nil {
		t.Fatal("copy on the site not deleted")
	}
}
