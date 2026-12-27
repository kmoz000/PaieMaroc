package relaysync

import (
	"context"
	"errors"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func renumberStaff(t *testing.T, db *store.Store) {
	t.Helper()
	staff := []payroll.Employee{
		{ID: "EMP-0001", FirstName: "Nadia", LastName: "Young", CIN: "AB123456", RIB: "011780000012345678901296",
			DaysWorked: 26, GrossCentimes: 800_000, SiteID: "SITE-01", HireDate: "2020-01-01"},
		{ID: "EMP-0002", FirstName: "Omar", LastName: "Senior", CIN: "AB654321",
			DaysWorked: 26, GrossCentimes: 900_000, SiteID: "SITE-01", HireDate: "2010-01-01"},
	}
	for _, employee := range staff {
		if err := db.Upsert(context.Background(), employee); err != nil {
			t.Fatal(err)
		}
	}
}

// The renumber made on one poste applies on a second one (atomic,
// idempotent), and an edit written before it for an old matricule lands on
// the right person.
func TestRenumberAppliesOnSecondPosteAndMapsLateEdits(t *testing.T) {
	ctx := context.Background()
	ownerDB, twinDB := openStore(t), openStore(t)
	renumberStaff(t, ownerDB)
	renumberStaff(t, twinDB)
	plan, err := ownerDB.PlanRenumber(ctx, nil)
	if err != nil || plan.Changes != 2 {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	ops, err := ownerDB.RenumberLocal(ctx, nil, plan.Fingerprint, "kid-owner", 1_000, func() string { return "op-1" })
	if err != nil || len(ops) != 1 {
		t.Fatalf("renumber = %v, %v", ops, err)
	}
	op := ops[0]
	change, err := NewChange(KindEmployeeRenumber, op.Site, EmployeeRenumber{ID: op.ID, Base: op.Base, ClockMS: op.ClockMS, Author: op.Author, Pairs: op.Pairs})
	if err != nil {
		t.Fatal(err)
	}
	stampSchema(&change)
	if fault := CheckChange(change); fault != nil {
		t.Fatalf("renumber change refused by the model: %v", fault)
	}
	author := Member{Kid: "kid-owner", Label: "Siège", Role: RoleOwner, Sites: "*"}
	applier := StoreApplier{Target: twinDB}
	for i := 0; i < 2; i++ { // idempotent
		if err := applier.ApplyStrict(ctx, author, change); err != nil {
			t.Fatalf("apply %d: %v", i, err)
		}
	}
	if got, _ := twinDB.GetEmployee(ctx, "EMP-0001"); got.LastName != "Senior" {
		t.Fatalf("twin EMP-0001 = %s, want Senior", got.LastName)
	}
	if head, _ := twinDB.RenumberHead(ctx, "SITE-01"); head != "op-1" {
		t.Fatalf("twin head = %q", head)
	}

	// Written on a poste that had not received the renumber: EMP-0001 was
	// the young employee, now EMP-0002.
	late := payroll.Employee{ID: "EMP-0001", FirstName: "Nadia", LastName: "Young", CIN: "AB123456", RIB: "011780000012345678901296",
		DaysWorked: 26, GrossCentimes: 800_000, SiteID: "SITE-01", HireDate: "2020-01-01", JobTitle: "Caissière"}
	edit, err := NewChange(KindEmployeeSave, "SITE-01", late)
	if err != nil {
		t.Fatal(err)
	}
	edit.At = 5_000
	stampSchema(&edit)
	if err := (StoreApplier{Target: ownerDB}).ApplyStrict(ctx, Member{Kid: "kid-branch", Role: RoleAdmin, Sites: "*"}, edit); err != nil {
		t.Fatalf("late edit: %v", err)
	}
	young, _ := ownerDB.GetEmployee(ctx, "EMP-0002")
	senior, _ := ownerDB.GetEmployee(ctx, "EMP-0001")
	if young.JobTitle != "Caissière" || senior.LastName != "Senior" || senior.JobTitle == "Caissière" {
		t.Fatalf("late edit landed on the wrong person: EMP-0001=%s/%q EMP-0002=%s/%q", senior.LastName, senior.JobTitle, young.LastName, young.JobTitle)
	}
	// Written under the renumber: kept as is.
	current := late
	current.ID, current.FirstName, current.LastName, current.CIN, current.RIB, current.GrossCentimes, current.HireDate, current.JobTitle =
		"EMP-0001", "Omar", "Senior", "AB654321", "", 900_000, "2010-01-01", "Chef"
	edit, _ = NewChange(KindEmployeeSave, "SITE-01", current)
	edit.At, edit.RG = 6_000, "op-1"
	stampSchema(&edit)
	if err := (StoreApplier{Target: ownerDB}).ApplyStrict(ctx, Member{Kid: "kid-branch", Role: RoleAdmin, Sites: "*"}, edit); err != nil {
		t.Fatalf("current edit: %v", err)
	}
	if senior, _ := ownerDB.GetEmployee(ctx, "EMP-0001"); senior.JobTitle != "Chef" {
		t.Fatalf("edit under the current generation remapped: %q", senior.JobTitle)
	}
}

// A renumber is refused for a site outside the author's claim.
func TestRenumberRefusedOutsideAuthorSites(t *testing.T) {
	ctx := context.Background()
	db := openStore(t)
	renumberStaff(t, db)
	change, _ := NewChange(KindEmployeeRenumber, "SITE-01", EmployeeRenumber{ID: "op-x", ClockMS: 1,
		Pairs: []store.RenumberPair{{Old: "EMP-0001", New: "EMP-0002"}, {Old: "EMP-0002", New: "EMP-0001"}}})
	stampSchema(&change)
	err := (StoreApplier{Target: db}).ApplyStrict(ctx, Member{Kid: "kid-b", Role: RoleAdmin, Sites: "SITE-09"}, change)
	if !errors.Is(err, errOutsideSites) {
		t.Fatalf("apply = %v, want outside sites", err)
	}
	if got, _ := db.GetEmployee(ctx, "EMP-0001"); got.LastName != "Young" {
		t.Fatal("refused renumber changed data")
	}
}

// A number freed by a deleted employee (tombstone clock left under it) is
// given again without refusing the renumber.
func TestRenumberIntoNumberOfDeletedEmployee(t *testing.T) {
	ctx := context.Background()
	db := openStore(t)
	for _, e := range []payroll.Employee{
		{ID: "EMP-0001", FirstName: "A", LastName: "Mid", CIN: "AB100001", DaysWorked: 26, GrossCentimes: 500_000, SiteID: "SITE-01", HireDate: "2020-01-01"},
		{ID: "EMP-0002", FirstName: "B", LastName: "Last", CIN: "AB100002", DaysWorked: 26, GrossCentimes: 500_000, SiteID: "SITE-01", HireDate: "2021-01-01"},
		{ID: "EMP-0003", FirstName: "C", LastName: "Gone", CIN: "AB100003", DaysWorked: 26, GrossCentimes: 500_000, SiteID: "SITE-01", HireDate: "2019-01-01"},
		{ID: "EMP-0004", FirstName: "D", LastName: "First", CIN: "AB100004", DaysWorked: 26, GrossCentimes: 500_000, SiteID: "SITE-01", HireDate: "2015-01-01"},
	} {
		if err := db.Upsert(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	del, _ := NewChange(KindEmployeeDelete, "SITE-01", EmployeeDelete{ID: "EMP-0003"})
	del.At = 1_000
	stampSchema(&del)
	if err := (StoreApplier{Target: db}).ApplyStrict(ctx, Member{Kid: "kid-owner", Role: RoleOwner, Sites: "*"}, del); err != nil {
		t.Fatalf("delete: %v", err)
	}
	plan, _ := db.PlanRenumber(ctx, nil)
	if _, err := db.RenumberLocal(ctx, nil, plan.Fingerprint, "kid-owner", 2_000, func() string { return "op-1" }); err != nil {
		t.Fatalf("renumber into a freed number: %v", err)
	}
	if got, _ := db.GetEmployee(ctx, "EMP-0003"); got.LastName != "Last" {
		t.Fatalf("EMP-0003 = %q, want Last", got.LastName)
	}
}

// A month closed on a poste that had not received the renumber arrives
// after it: its lines stay as issued and follow their persons.
func TestRenumberCloseWrittenBeforeArrivesAfter(t *testing.T) {
	ctx := context.Background()
	authorDB, db := openStore(t), openStore(t)
	renumberStaff(t, authorDB)
	renumberStaff(t, db)
	if _, err := authorDB.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-03"}); err != nil {
		t.Fatal(err)
	}
	if err := authorDB.ClosePeriod(ctx, "2026-03"); err != nil {
		t.Fatal(err)
	}
	closed, err := authorDB.PeriodCloseSnapshots(ctx, "2026-03")
	if err != nil || len(closed.Snapshots) != 2 {
		t.Fatalf("snapshots = %d, %v", len(closed.Snapshots), err)
	}
	plan, _ := db.PlanRenumber(ctx, nil)
	if _, err := db.RenumberLocal(ctx, nil, plan.Fingerprint, "kid-b", 1_000, func() string { return "op-1" }); err != nil {
		t.Fatal(err)
	}
	old := store.WithChangeGeneration(ctx, "SITE-01", "")
	if err := db.StagePeriodSnapshots(old, "close-1", "2026-03", closed.Snapshots); err != nil {
		t.Fatal(err)
	}
	if err := db.ApplyPeriodClose(ctx, "close-1", "2026-03", "", len(closed.Snapshots), store.SnapshotDigest(closed.Snapshots)); err != nil {
		t.Fatal(err)
	}
	if line, _ := db.GetPeriodEmployee(ctx, "2026-03", "EMP-0001"); line.LastName != "Young" {
		t.Fatalf("issued EMP-0001 line = %s, want Young (as issued)", line.LastName)
	}
	// The payslip of that month names the issued matricule: its cumuls are
	// Young's (EMP-0002 now), not the senior's who holds EMP-0001.
	cumuls, err := db.EmployeeCumuls(ctx, "2026-03", "EMP-0001")
	if err != nil || cumuls.Months != 1 || cumuls.Gross != 800_000 {
		t.Fatalf("Young's March payslip cumuls = %+v, %v", cumuls, err)
	}
	annual, _ := db.AnnualSummary(ctx, "2026")
	for _, row := range annual {
		if (row.EmployeeID == "EMP-0001") != (row.CIN == "AB654321") {
			t.Fatalf("annual row %s has CIN %s", row.EmployeeID, row.CIN)
		}
	}
}
