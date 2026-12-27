package store_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func hireOn(t *testing.T, database *store.Store, id, last, site, hire string, gross int64) payroll.Employee {
	t.Helper()
	e := validEmployee(id, "")
	e.LastName, e.SiteID, e.HireDate, e.GrossCentimes = last, site, hire, gross
	if err := database.Upsert(context.Background(), e); err != nil {
		t.Fatalf("Upsert(%s): %v", id, err)
	}
	return e
}

func renumberAll(t *testing.T, database *store.Store) ([]store.RenumberOp, store.RenumberPlan) {
	t.Helper()
	ctx := context.Background()
	plan, err := database.PlanRenumber(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	ops, err := database.RenumberLocal(ctx, nil, plan.Fingerprint, "test", 1000, func() string { n++; return fmt.Sprintf("op-%d", n) })
	if err != nil {
		t.Fatalf("RenumberLocal: %v", err)
	}
	return ops, plan
}

// Per site and per prefix, by hire date (ties: last name), former employees
// included, typed matricules skipped.
func TestRenumberPlanPerSitePrefix(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	addSite(t, database, "SITE-02", "Tanger")
	saveScheme(t, database, store.MatriculeScheme{Mode: "auto", Prefix: "M", Separator: "-", SiteSegment: true,
		SiteCodes: map[string]string{"SITE-01": "CAS", "SITE-02": "TNG"}, Width: 3, Start: 1, AllowEdit: true})
	hireOn(t, database, "M-CAS-001", "Zaki", "SITE-01", "2022-01-01", 500_000)
	hireOn(t, database, "M-CAS-002", "Alami", "SITE-01", "2015-01-01", 500_000)
	hireOn(t, database, "M-CAS-007", "Bennani", "SITE-01", "2015-01-01", 500_000) // same date: Alami, then Bennani
	left := hireOn(t, database, "M-TNG-004", "Tazi", "SITE-02", "2001-01-01", 500_000)
	left.ExitDate, left.ExitReason = "2024-01-31", "demission"
	if err := database.Upsert(ctx, left); err != nil {
		t.Fatal(err)
	}
	hireOn(t, database, "M-TNG-001", "Fassi", "SITE-02", "2010-01-01", 500_000)
	hireOn(t, database, "M-TNG-INST-003", "Kettani", "SITE-02", "2000-01-01", 500_000) // another installation's prefix: its own group
	hireOn(t, database, "LIBRE", "Manuel", "SITE-01", "1999-01-01", 500_000)

	plan, err := database.PlanRenumber(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	exited := map[string]bool{}
	for _, group := range plan.Groups {
		for _, change := range group.Changes {
			got[change.OldID] = change.NewID
			exited[change.OldID] = change.Exited
		}
	}
	want := map[string]string{
		"M-CAS-001": "M-CAS-003", "M-CAS-002": "M-CAS-001", "M-CAS-007": "M-CAS-002",
		"M-TNG-004": "M-TNG-001", "M-TNG-001": "M-TNG-002", "M-TNG-INST-003": "M-TNG-INST-001",
	}
	if fmt.Sprint(got) != fmt.Sprint(want) || plan.Changes != len(want) {
		t.Fatalf("plan = %v (%d), want %v", got, plan.Changes, want)
	}
	if !exited["M-TNG-004"] {
		t.Fatal("former employee not flagged in the preview")
	}
	if len(plan.Skipped) != 1 || plan.Skipped[0].ID != "LIBRE" {
		t.Fatalf("skipped = %+v, want LIBRE only", plan.Skipped)
	}
	// A poste covering one site only, and the shared prefix case.
	if scoped, _ := database.PlanRenumber(ctx, []string{"SITE-02"}); scoped.Changes != 3 {
		t.Fatalf("scoped plan = %d changes, want 3", scoped.Changes)
	}
}

// The swap moves every live reference and the open month; the closed month
// keeps its lines as issued and cumuls, timeline, annual summary and the
// delete guard follow the person. A second run changes nothing.
func TestRenumberMovesLiveDataAndKeepsClosedMonth(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	young := hireOn(t, database, "EMP-0001", "Young", "SITE-01", "2020-01-01", 700_000)
	senior := hireOn(t, database, "EMP-0002", "Senior", "SITE-01", "2010-01-01", 900_000)
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-01"}); err != nil {
		t.Fatal(err)
	}
	if err := database.ClosePeriod(ctx, "2026-01"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-02", CopyFrom: "2026-01"}); err != nil {
		t.Fatal(err)
	}
	if _, err := database.SaveLeave(ctx, store.LeaveInput{EmployeeID: "EMP-0002", LeaveType: "conge_paye",
		StartDate: "2026-02-02", EndDate: "2026-02-03", Days: 2, Status: "approved"}); err != nil {
		t.Fatal(err)
	}
	if err := database.SaveNavetteEntry(ctx, store.NavetteEntry{SiteID: "SITE-01", Month: "2026-02", EmployeeID: "EMP-0002", Day: 5, Code: "CP"}); err != nil {
		t.Fatal(err)
	}
	closedBefore, err := database.GetPeriodEmployee(ctx, "2026-01", "EMP-0001")
	if err != nil {
		t.Fatal(err)
	}

	ops, plan := renumberAll(t, database)
	if plan.Changes != 2 || len(ops) != 1 {
		t.Fatalf("plan %d changes, %d ops; want a swap", plan.Changes, len(ops))
	}
	if got, _ := database.GetEmployee(ctx, "EMP-0001"); got.CIN != senior.CIN {
		t.Fatalf("EMP-0001 is %s, want the senior", got.LastName)
	}
	if got, _ := database.GetEmployee(ctx, "EMP-0002"); got.CIN != young.CIN {
		t.Fatalf("EMP-0002 is %s, want the young one", got.LastName)
	}
	// Open month and references moved with the person.
	if line, err := database.GetPeriodEmployee(ctx, "2026-02", "EMP-0001"); err != nil || line.CIN != senior.CIN {
		t.Fatalf("open month EMP-0001 = %s, %v", line.LastName, err)
	}
	leaves, err := database.ListLeaves(ctx, "EMP-0001")
	if err != nil || len(leaves) != 1 {
		t.Fatalf("leave did not follow the senior: %d, %v", len(leaves), err)
	}
	if rows, _ := database.ListNavette(ctx, "SITE-01", "2026-02"); !navetteHas(rows, "EMP-0001", 5, "CGE") {
		t.Fatal("navette day did not follow the senior")
	}
	// Closed month exactly as issued.
	closedAfter, err := database.GetPeriodEmployee(ctx, "2026-01", "EMP-0001")
	if err != nil || fmt.Sprint(closedAfter) != fmt.Sprint(closedBefore) || closedAfter.CIN != young.CIN {
		t.Fatalf("closed line changed: %v / %+v", err, closedAfter.LastName)
	}
	// History follows the person, never the reused matricule.
	cumuls, err := database.EmployeeCumuls(ctx, "2026-02", "EMP-0001")
	if err != nil || cumuls.Months != 2 || cumuls.Gross != 2*900_000 {
		t.Fatalf("senior cumuls = %+v, %v; want January (as EMP-0002) and February", cumuls, err)
	}
	// Reprinting the young employee's January payslip (issued EMP-0001):
	// the cumuls are hers, never the senior's who holds EMP-0001 now.
	if jan, err := database.EmployeeCumuls(ctx, "2026-01", "EMP-0001"); err != nil || jan.Months != 1 || jan.Gross != 700_000 {
		t.Fatalf("closed payslip cumuls = %+v, %v; want the young employee's January", jan, err)
	}
	annual, err := database.AnnualSummary(ctx, "2026")
	if err != nil || len(annual) != 2 {
		t.Fatalf("annual = %+v, %v", annual, err)
	}
	for _, row := range annual {
		want := map[string]string{"EMP-0001": senior.CIN, "EMP-0002": young.CIN}[row.EmployeeID]
		if row.CIN != want || row.Months != 1 {
			t.Fatalf("annual row %s = %s (%d months), want %s", row.EmployeeID, row.CIN, row.Months, want)
		}
	}
	timeline, err := database.EmployeeTimeline(ctx, "EMP-0001", []string{store.TimelinePayslip}, nil, 50)
	if err != nil || len(timeline) != 2 {
		t.Fatalf("senior timeline = %d rows, %v; want 2 payslips", len(timeline), err)
	}
	// Idempotent: a second run has nothing to do.
	again, err := database.PlanRenumber(ctx, nil)
	if err != nil || again.Changes != 0 {
		t.Fatalf("second plan = %+v, %v", again, err)
	}
	if _, err := database.RenumberLocal(ctx, nil, again.Fingerprint, "test", 2000, func() string { return "op-x" }); !errors.Is(err, store.ErrRenumberNothing) {
		t.Fatalf("second run = %v, want ErrRenumberNothing", err)
	}
	// The fiche opened from a closed-month row is the person's.
	if owner, err := database.PeriodLineOwner(ctx, "2026-01", "EMP-0001"); err != nil || owner != "EMP-0002" {
		t.Fatalf("closed line EMP-0001 owner = %q, %v; want EMP-0002", owner, err)
	}
	// Reopening January brings its lines under the current matricules.
	if err := database.ReopenPeriod(ctx, "2026-01"); err != nil {
		t.Fatal(err)
	}
	if line, err := database.GetPeriodEmployee(ctx, "2026-01", "EMP-0001"); err != nil || line.CIN != senior.CIN || line.GrossCentimes != 900_000 {
		t.Fatalf("reopened EMP-0001 = %s %d, %v", line.LastName, line.GrossCentimes, err)
	}
}

func navetteHas(rows []store.NavetteRow, id string, day int, code string) bool {
	for _, row := range rows {
		if row.EmployeeID == id && row.Days[day] == code {
			return true
		}
	}
	return false
}

func TestRenumberRefusesStalePreview(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	hireOn(t, database, "EMP-0001", "Young", "SITE-01", "2020-01-01", 700_000)
	hireOn(t, database, "EMP-0002", "Senior", "SITE-01", "2010-01-01", 900_000)
	plan, _ := database.PlanRenumber(ctx, nil)
	hireOn(t, database, "EMP-0003", "Oldest", "SITE-01", "2000-01-01", 900_000)
	if _, err := database.RenumberLocal(ctx, nil, plan.Fingerprint, "test", 1, func() string { return "op-1" }); !errors.Is(err, store.ErrRenumberStale) {
		t.Fatalf("stale run = %v", err)
	}
	if got, _ := database.GetEmployee(ctx, "EMP-0001"); got.LastName != "Young" {
		t.Fatal("a refused run changed data")
	}
}

// Two renumbers of the same base: the later clock wins on both postes,
// whatever the order they arrive in; changes written under the loser map.
func TestRenumberConcurrentOpsConverge(t *testing.T) {
	ctx := context.Background()
	seed := func() *store.Store {
		database := openStore(t)
		hireOn(t, database, "EMP-0001", "A", "SITE-01", "2020-01-01", 700_000)
		hireOn(t, database, "EMP-0002", "B", "SITE-01", "2010-01-01", 700_000)
		hireOn(t, database, "EMP-0003", "C", "SITE-01", "2015-01-01", 700_000)
		return database
	}
	early := store.RenumberOp{ID: "op-early", Site: "SITE-01", ClockMS: 10,
		Pairs: []store.RenumberPair{{Old: "EMP-0001", New: "EMP-0002"}, {Old: "EMP-0002", New: "EMP-0001"}}}
	late := store.RenumberOp{ID: "op-late", Site: "SITE-01", ClockMS: 20,
		Pairs: []store.RenumberPair{{Old: "EMP-0001", New: "EMP-0003"}, {Old: "EMP-0003", New: "EMP-0001"}}}
	x, y := seed(), seed()
	for _, step := range []struct {
		db *store.Store
		op store.RenumberOp
	}{{x, early}, {x, late}, {y, late}, {y, early}, {y, early}} {
		if _, err := step.db.ApplyRenumber(ctx, step.op); err != nil {
			t.Fatalf("apply %s: %v", step.op.ID, err)
		}
	}
	for name, database := range map[string]*store.Store{"x": x, "y": y} {
		head, _ := database.RenumberHead(ctx, "SITE-01")
		a, _ := database.GetEmployee(ctx, "EMP-0003")
		b, _ := database.GetEmployee(ctx, "EMP-0002")
		if head != "op-late" || a.LastName != "A" || b.LastName != "B" {
			t.Fatalf("%s: head %q, EMP-0003=%s EMP-0002=%s", name, head, a.LastName, b.LastName)
		}
		// Written on a poste that had applied op-early: EMP-0002 meant A.
		mapped, reassigned, err := database.MapRenumberedID(ctx, "SITE-01", "op-early", "EMP-0002")
		if err != nil || reassigned || mapped != "EMP-0003" {
			t.Fatalf("%s: map from op-early = %s %v %v", name, mapped, reassigned, err)
		}
		// Written before any renumber: EMP-0001 meant A too.
		if mapped, _, _ := database.MapRenumberedID(ctx, "SITE-01", "", "EMP-0001"); mapped != "EMP-0003" {
			t.Fatalf("%s: map from root = %s", name, mapped)
		}
	}
}

// Without site segment the sites share one series: ordered together, one
// renumber of several sites moved at once (also where it is received), and
// the numbers freed stay reserved for new hires.
func TestRenumberSharedPrefixAcrossSites(t *testing.T) {
	ctx := context.Background()
	seed := func() *store.Store {
		database := openStore(t)
		addSite(t, database, "SITE-02", "Tanger")
		hireOn(t, database, "EMP-0001", "Casa", "SITE-01", "2020-01-01", 500_000)
		hireOn(t, database, "EMP-0002", "Tanger", "SITE-02", "2010-01-01", 500_000)
		hireOn(t, database, "EMP-0009", "Tard", "SITE-01", "2015-01-01", 500_000)
		return database
	}
	author, receiver := seed(), seed()
	plan, err := author.PlanRenumber(ctx, nil)
	if err != nil || len(plan.Groups) != 1 || len(plan.Groups[0].Sites) != 2 || plan.Changes != 3 {
		t.Fatalf("plan = %+v, %v; want one series over both sites", plan, err)
	}
	if scoped, _ := author.PlanRenumber(ctx, []string{"SITE-01"}); scoped.Changes != 0 || len(scoped.Skipped) != 2 {
		t.Fatalf("a poste holding one site numbered a shared series: %+v", scoped)
	}
	n := 0
	ops, err := author.RenumberLocal(ctx, nil, plan.Fingerprint, "kid-owner", 1_000, func() string { n++; return fmt.Sprintf("op-%d", n) })
	if err != nil || len(ops) != 2 || ops[0].Group == "" || ops[0].Group != ops[1].Group {
		t.Fatalf("ops = %+v, %v", ops, err)
	}
	for _, database := range []*store.Store{author, receiver} {
		for _, op := range ops {
			if _, err := database.ApplyRenumber(ctx, op); err != nil {
				t.Fatalf("apply %s: %v", op.ID, err)
			}
		}
		want := map[string]string{"EMP-0001": "Tanger", "EMP-0002": "Tard", "EMP-0003": "Casa"}
		for id, last := range want {
			if got, err := database.GetEmployee(ctx, id); err != nil || got.LastName != last {
				t.Fatalf("%s = %q (%v), want %s", id, got.LastName, err, last)
			}
		}
		created, err := database.CreateEmployee(ctx, newHire("NEW"))
		if err != nil || created.ID != "EMP-0010" {
			t.Fatalf("new hire = %q, %v; want EMP-0010 (freed numbers reserved)", created.ID, err)
		}
	}
}
