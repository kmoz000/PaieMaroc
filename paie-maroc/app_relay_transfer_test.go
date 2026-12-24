package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/attendance"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// branchPoste is a branch site's store fed by the strict apply path with
// only the changes of the domains it covers.
type branchPoste struct {
	app     *App
	sites   string
	applier relaysync.StoreApplier
}

func newBranchPoste(t *testing.T, sites string) *branchPoste {
	b := &branchPoste{app: newTestApp(t), sites: sites}
	if _, err := b.app.CreateInitialAdmin(auth.CreateInput{Username: "admin.branche", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	b.applier = relaysync.StoreApplier{Target: b.app.store, Blobs: relaysync.NewBlobReassembler(), Sites: func() string { return sites }}
	return b
}

func (b *branchPoste) apply(t *testing.T, items []store.RelayOutboxItem) {
	t.Helper()
	author := relaysync.Member{Kid: "kid-siege", Label: "Siège", Role: relaysync.RoleOwner, Sites: "*", Kind: relaysync.InstallMain}
	for _, item := range items {
		var change relaysync.Change
		if err := json.Unmarshal(item.Change, &change); err != nil {
			t.Fatal(err)
		}
		if !relaysync.SitesCover(b.sites, change.Site) && change.Site != "*" {
			continue // another site's key domain: unreadable here
		}
		if err := b.applier.ApplyStrict(context.Background(), author, change); err != nil {
			t.Fatalf("%s (%s) on %s: %v", change.Kind, change.Site, b.sites, err)
		}
	}
}

// closedTotals counts the lines and gross of a closed month here.
func closedTotals(t *testing.T, a *App, period string) (int, int64) {
	t.Helper()
	n, gross := 0, int64(0)
	if err := a.store.WalkPeriodEmployees(context.Background(), period, func(employee payroll.Employee) error {
		n++
		gross += employee.GrossCentimes
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return n, gross
}

func reversed(items []store.RelayOutboxItem) []store.RelayOutboxItem {
	out := make([]store.RelayOutboxItem, 0, len(items))
	for i := len(items) - 1; i >= 0; i-- {
		out = append(out, items[i])
	}
	return out
}

type employeeFootprint struct {
	employee bool
	pays     int
	navette  int
	leaves   int
	punches  int
}

func footprint(t *testing.T, a *App, id string) employeeFootprint {
	t.Helper()
	ctx := context.Background()
	var f employeeFootprint
	_, err := a.store.GetEmployee(ctx, id)
	f.employee = err == nil
	_ = a.store.WalkPeriodEmployees(ctx, "2026-10", func(employee payroll.Employee) error {
		if employee.ID == id {
			f.pays++
		}
		return nil
	})
	if rows, err := a.store.ListNavette(ctx, "", "2026-10"); err == nil {
		for _, row := range rows {
			if row.EmployeeID == id {
				f.navette += len(row.Days)
			}
		}
	}
	if leaves, err := a.store.ListLeaves(ctx, id); err == nil {
		f.leaves = len(leaves)
	}
	if err := a.store.WalkPunchesForSync(ctx, "", func(punch store.PunchSync) error {
		if punch.EmployeeID == id {
			f.punches++
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return f
}

// Moving an employee from one branch site to another: the old branch drops
// the employee and every piece of its data (despite its pays: not a user
// delete), the new branch receives the employee with its open pay, navette,
// leaves and punches. A real user delete keeps the payslip guard.
func TestRelayEmployeeTransferBetweenBranches(t *testing.T) {
	ctx := context.Background()
	siege := newTestApp(t)
	if _, err := siege.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	for _, site := range []store.Site{{ID: "SITE-02", Name: "Agadir", Enabled: true}, {ID: "SITE-03", Name: "Marrakech", Enabled: true}} {
		if _, err := siege.SaveSite(site); err != nil {
			t.Fatal(err)
		}
	}
	employee := payroll.Employee{ID: "00002", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456", CNSS: "123456784",
		RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000, SiteID: "SITE-02", HireDate: "2024-01-01"}
	if _, err := siege.SaveEmployee(employee); err != nil {
		t.Fatal(err)
	}
	other := employee
	other.ID, other.CIN, other.CNSS, other.RIB, other.SiteID, other.GrossCentimes = "00003", "AB654321", "", "", "SITE-03", 600_000
	if _, err := siege.SaveEmployee(other); err != nil {
		t.Fatal(err)
	}
	// A closed month with both: its lines are the history of the site where
	// each was earned.
	for _, month := range []string{"2026-08", "2026-09"} {
		if _, err := siege.CreatePeriod(store.CreatePeriodInput{Period: month}); err != nil {
			t.Fatal(err)
		}
		if err := siege.store.ClosePeriod(ctx, month); err != nil {
			t.Fatal(err)
		}
	}

	dir := t.TempDir()
	room := "0123456789abcdef0123456789abcdef"
	cfg := &relaysync.Config{Version: 1, RelayURL: "http://127.0.0.1:9", Room: room, Seeds: relaysync.NewIdentity().Seeds(),
		Enabled: true, Status: relaysync.StatusActive, Role: relaysync.RoleOwner, Sites: "*"}
	if err := relaysync.SaveConfig(relaysync.ConfigPath(dir), cfg); err != nil {
		t.Fatal(err)
	}
	siege.relay = &relayRuntime{dataDir: dir, ctx: ctx}
	engine, err := relaysync.NewEngine(siege.relayOptions())
	if err != nil {
		t.Fatal(err)
	}
	siege.relay.engine = engine

	// Data recorded in the group, on the Agadir site.
	if _, err := siege.CreatePeriod(store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	if err := siege.SaveNavetteEntry(store.NavetteEntry{SiteID: "SITE-02", Month: "2026-10", EmployeeID: "00002", Day: 14, Code: "CP"}); err != nil {
		t.Fatal(err)
	}
	if _, err := siege.SaveEmployeeLeave(store.LeaveInput{EmployeeID: "00002", LeaveType: "conge_paye", StartDate: "2026-10-14",
		EndDate: "2026-10-14", Days: 1, Status: "approved"}); err != nil {
		t.Fatal(err)
	}
	if _, err := siege.SaveAttendancePunch(attendance.PunchInput{EmployeeID: "00002", OccurredAt: "2026-10-13T08:00:00Z",
		Direction: attendance.DirectionEntry, Verification: attendance.VerificationManual, Reason: "oubli de badge"}); err != nil {
		t.Fatal(err)
	}
	if err := siege.relaySeed(ctx, engine); err != nil {
		t.Fatal(err)
	}
	outbox := func() []store.RelayOutboxItem {
		items, err := siege.store.RelayOutbox(ctx, room, 100_000)
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	before := outbox()
	agadir, marrakech := newBranchPoste(t, "SITE-02"), newBranchPoste(t, "SITE-03")
	agadirClone := newBranchPoste(t, "SITE-02")
	agadir.apply(t, before)
	marrakech.apply(t, before)
	agadirClone.apply(t, before)
	type totals struct {
		n     int
		gross int64
	}
	closed := func(a *App) totals {
		n, gross := closedTotals(t, a, "2026-09")
		return totals{n, gross}
	}
	wantSiege, wantAgadir, wantMarrakech := totals{2, 1_400_000}, totals{1, 800_000}, totals{1, 600_000}
	checkClosed := func(when string) {
		t.Helper()
		for _, c := range []struct {
			name string
			a    *App
			want totals
		}{{"Siège", siege, wantSiege}, {"Agadir", agadir.app, wantAgadir}, {"Agadir clone", agadirClone.app, wantAgadir}, {"Marrakech", marrakech.app, wantMarrakech}} {
			if got := closed(c.a); got != c.want {
				t.Fatalf("%s: closed 2026-09 on %s = %+v, want %+v", when, c.name, got, c.want)
			}
		}
	}
	// The closed months of the old branch still list, preview, print and
	// export the moved employee with the same gross.
	closedGross := map[string]int64{}
	checkClosedOutputs := func(when string) {
		t.Helper()
		for _, period := range []string{"2026-08", "2026-09"} {
			gross, held := monthIDs(t, agadir.app, period)["00002"]
			if !held {
				t.Fatalf("%s: closed %s on Agadir lost the moved employee", when, period)
			}
			if want, seen := closedGross[period]; seen && gross != want {
				t.Fatalf("%s: closed %s gross %d, was %d", when, period, gross, want)
			}
			closedGross[period] = gross
			page, err := agadir.app.store.ListPeriodEmployeesInSites(ctx, period, "", "", 50, []string{"SITE-02"})
			if err != nil || page.Total != 1 {
				t.Fatalf("%s: closed %s list on Agadir: %+v %v", when, period, page.Total, err)
			}
			if _, err := agadir.app.PreviewPayslip(PayslipExportRequest{Period: period, EmployeeIDs: []string{"00002"}}); err != nil {
				t.Fatalf("%s: payslip preview %s on Agadir: %v", when, period, err)
			}
			if file, err := agadir.app.RenderLivrePDF(period); err != nil || file.Pages == 0 || len(file.Warnings) > 0 {
				t.Fatalf("%s: Livre %s on Agadir: %+v %v", when, period, file.Warnings, err)
			}
			preview, err := agadir.app.PreviewExport(ExportInput{Format: exporter.FormatLivrePaie, Period: period, Employees: monthEmployees(t, agadir.app, period), ExecutionDate: period + "-28"})
			if err != nil || preview.RecordCount != 1 {
				t.Fatalf("%s: closed %s export on Agadir: %+v %v", when, period, preview.RecordCount, err)
			}
		}
	}
	checkClosed("before the move")
	checkClosedOutputs("before the move")
	if f := footprint(t, agadir.app, "00002"); !f.employee || f.pays != 1 || f.navette != 1 || f.leaves != 1 || f.punches != 1 {
		t.Fatalf("Agadir before the move: %+v", f)
	}
	if f := footprint(t, marrakech.app, "00003"); !f.employee {
		t.Fatalf("Marrakech before the move: %+v", f)
	}
	if f := footprint(t, marrakech.app, "00002"); f.employee {
		t.Fatalf("Marrakech holds the employee before the move: %+v", f)
	}
	// The user delete guard holds on the branch (a payslip exists).
	if err := agadir.app.store.Delete(ctx, "00002"); !errors.Is(err, store.ErrEmployeeHasPayroll) {
		t.Fatalf("user delete with a payslip: %v", err)
	}
	// And a relayed user delete (no site change) is still refused there.
	userDelete, err := relaysync.NewChange(relaysync.KindEmployeeDelete, "SITE-02", relaysync.EmployeeDelete{ID: "00002"})
	if err != nil {
		t.Fatal(err)
	}
	userDelete.SV = relaysync.SchemaVersion
	author := relaysync.Member{Kid: "kid-siege", Role: relaysync.RoleOwner, Sites: "*", Kind: relaysync.InstallMain}
	if err := agadir.applier.ApplyStrict(ctx, author, userDelete); !errors.Is(err, store.ErrEmployeeHasPayroll) {
		t.Fatalf("relayed user delete with a payslip: %v", err)
	}

	// The move, on the Siège.
	moved := employee
	moved.SiteID = "SITE-03"
	if _, err := siege.SaveEmployee(moved); err != nil {
		t.Fatal(err)
	}
	after := outbox()[len(before):]
	agadir.apply(t, after)
	marrakech.apply(t, after)
	agadirClone.apply(t, reversed(after)) // reordered delivery
	for name, b := range map[string]*branchPoste{"Agadir": agadir, "Agadir clone": agadirClone} {
		// No record nor current data: only the closed lines stay.
		if f := footprint(t, b.app, "00002"); f != (employeeFootprint{}) {
			t.Fatalf("%s still holds the moved employee: %+v", name, f)
		}
	}
	checkClosed("after the move")
	checkClosedOutputs("after the move")
	if f := footprint(t, marrakech.app, "00002"); !f.employee || f.pays != 1 || f.navette != 1 || f.leaves != 1 || f.punches != 1 {
		t.Fatalf("Marrakech after the move: %+v", f)
	}
	got, err := marrakech.app.store.GetEmployee(ctx, "00002")
	if err != nil || got.SiteID != "SITE-03" {
		t.Fatalf("Marrakech record: %+v %v", got, err)
	}
	// Replaying the whole chain (restore, redelivery) changes nothing: the
	// older changes of the employee on Agadir do not come back.
	all := append(append([]store.RelayOutboxItem{}, before...), after...)
	agadir.apply(t, all)
	marrakech.apply(t, all)
	agadirClone.apply(t, all)
	checkClosed("after a replay")
	if f := footprint(t, marrakech.app, "00002"); f.pays != 1 || f.navette != 1 || f.leaves != 1 || f.punches != 1 {
		t.Fatalf("Marrakech after a replay: %+v", f)
	}
	for name, b := range map[string]*branchPoste{"Agadir": agadir, "Agadir clone": agadirClone} {
		if f := footprint(t, b.app, "00002"); f != (employeeFootprint{}) {
			t.Fatalf("employee resurrected on %s by a replay: %+v", name, f)
		}
	}
	checkClosedOutputs("after a replay")

	// The next month, copied from the open one: the old branch has nothing
	// of the moved employee to copy, the new one has its pay.
	mark := len(outbox())
	if _, err := siege.CreatePeriod(store.CreatePeriodInput{Period: "2026-11", CopyFrom: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	next := outbox()[mark:]
	agadir.apply(t, next)
	marrakech.apply(t, next)
	agadirClone.apply(t, reversed(next))
	for name, b := range map[string]*branchPoste{"Agadir": agadir, "Agadir clone": agadirClone, "Marrakech": marrakech} {
		_, held := monthIDs(t, b.app, "2026-11")["00002"]
		if held != (name == "Marrakech") {
			t.Fatalf("2026-11 on %s holds 00002: %v", name, held)
		}
	}
	if _, held := monthIDs(t, siege, "2026-11")["00002"]; !held {
		t.Fatal("2026-11 on the Siège lacks the moved employee")
	}
	// Open-month outputs of the old branch: the moved employee is in none.
	for _, period := range []string{"2026-10", "2026-11"} {
		employees := monthEmployees(t, agadir.app, period)
		for _, employee := range employees {
			if employee.ID == "00002" {
				t.Fatalf("%s on Agadir lists the moved employee", period)
			}
		}
		for _, format := range []exporter.Format{exporter.FormatLivrePaie, exporter.FormatCNSSControl, exporter.FormatSIMT500} {
			preview, err := agadir.app.PreviewExport(ExportInput{Format: format, Period: period, Employees: employees, ExecutionDate: "2026-11-28"})
			if err == nil && strings.Contains(decoded(t, preview.ContentBase64), "Idrissi") {
				t.Fatalf("%s export %s on Agadir names the moved employee", period, format)
			}
		}
		if file, err := agadir.app.RenderLivrePDF(period); err == nil && file.Pages == 0 {
			t.Fatalf("Livre %s on Agadir: no page", period)
		}
	}
	dashboard, err := agadir.app.GetDashboard(6)
	if err != nil {
		t.Fatal(err)
	}
	for _, trend := range dashboard.Trend {
		if trend.Period == "2026-10" || trend.Period == "2026-11" {
			if trend.Headcount > 0 && trend.Gross > 0 && trend.Headcount != len(monthEmployees(t, agadir.app, trend.Period)) {
				t.Fatalf("dashboard %s on Agadir counts %d", trend.Period, trend.Headcount)
			}
		}
	}

	// The anti-entropy digests agree: no repair round starts.
	digest := func(a *App, domain string) map[string]string {
		got, err := relaysync.DomainDigests(ctx, relaysync.StoreState{Store: a.store}, domain)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	for _, c := range []struct {
		name   string
		a      *App
		domain string
	}{{"Agadir", agadir.app, "SITE-02"}, {"Agadir clone", agadirClone.app, "SITE-02"}, {"Marrakech", marrakech.app, "SITE-03"}} {
		want, got := digest(siege, c.domain), digest(c.a, c.domain)
		if !reflect.DeepEqual(want, got) {
			t.Fatalf("digest of %s on %s differs from the Siège:\n%v\n%v", c.domain, c.name, got, want)
		}
	}
}

func monthEmployees(t *testing.T, a *App, period string) []payroll.Employee {
	t.Helper()
	var out []payroll.Employee
	if err := a.store.WalkPeriodEmployees(context.Background(), period, func(employee payroll.Employee) error {
		out = append(out, employee)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func monthIDs(t *testing.T, a *App, period string) map[string]int64 {
	t.Helper()
	ids := map[string]int64{}
	for _, employee := range monthEmployees(t, a, period) {
		ids[employee.ID] = employee.GrossCentimes
	}
	return ids
}

func decoded(t *testing.T, b64 string) string {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
