package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Never the production relay: an unreachable local address.
const joinTestRelayURL = "http://127.0.0.1:9"
const joinTestRoom = "0123456789abcdef0123456789abcdef"

// joinTestApp: an admin signed in and local data on two sites (SITE-01 and
// SITE-02), a draft month with navette, a manager limited to SITE-02, and the
// snapshot manager (no schedule). Not parallel: the snapshot runtime and the
// single-flight flag are per process.
func joinTestApp(t *testing.T) (*App, string) {
	t.Helper()
	ctx := context.Background()
	app := newTestApp(t)
	dir := t.TempDir()
	app.dbAppDir = dir
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: resetTestPassword}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.SaveSite(ctx, store.Site{ID: "SITE-02", Name: "Agadir", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreatePeriod(store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	for _, employee := range []payroll.Employee{
		{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456", RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000, SiteID: "SITE-01"},
		{ID: "EMP-0002", FirstName: "Omar", LastName: "Bennani", CIN: "AB654321", RIB: "022780000098765432109887", DaysWorked: 26, GrossCentimes: 700_000, SiteID: "SITE-02"},
		{ID: "EMP-0003", FirstName: "Salma", LastName: "Tazi", CIN: "AB111222", RIB: "011780000000000000000150", DaysWorked: 26, GrossCentimes: 650_000, SiteID: "SITE-01"},
	} {
		if _, err := app.SavePeriodEmployee("2026-10", employee); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.store.SaveNavetteEntry(ctx, store.NavetteEntry{SiteID: "SITE-01", Month: "2026-10", EmployeeID: "EMP-0001", Day: 3, Code: "MAL"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreateUser(auth.CreateInput{Username: "paie.agadir", DisplayName: "Paie Agadir", Password: resetTestPassword,
		Role: auth.RoleManager, SiteIDs: []string{"SITE-02"}}); err != nil {
		t.Fatal(err)
	}
	app.relay = &relayRuntime{dataDir: dir, ctx: ctx}
	snapshotState.Store(&snapshotRuntime{manager: store.NewSnapshots(snapshotDir(dir), app.store)})
	t.Cleanup(func() {
		snapshotState.Store(nil)
		relayJoinRunning.Store(false)
	})
	return app, dir
}

func joinTestToken(t *testing.T) string {
	t.Helper()
	return relaysync.NewJoinToken(joinTestRelayURL, joinTestRoom).String()
}

func employeeIDs(t *testing.T, app *App) map[string]string {
	t.Helper()
	ids := map[string]string{}
	if err := app.store.WalkPayroll(context.Background(), func(result payroll.Result) error {
		ids[result.Employee.ID] = result.Employee.SiteID
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return ids
}

// activeEngine stands for an admitted instance (claim sites) with a plan.
func activeEngine(t *testing.T, app *App, sites string, plan *relayJoinPlan) *relaysync.Engine {
	t.Helper()
	cfg := &relaysync.Config{
		Version: 1, RelayURL: joinTestRelayURL, Room: joinTestRoom, Seeds: relaysync.NewIdentity().Seeds(),
		Enabled: true, Status: relaysync.StatusActive, Role: relaysync.RoleAdmin, Sites: sites, Label: "Agence Tanger",
	}
	if err := relaysync.SaveConfig(relaysync.ConfigPath(app.relay.dataDir), cfg); err != nil {
		t.Fatal(err)
	}
	if err := app.saveJoinPlan(plan); err != nil {
		t.Fatal(err)
	}
	app.loadJoinPlan()
	// The account directory and installation code (published in the
	// background once admitted) are not under test here.
	app.joinState().activated = true
	engine, err := relaysync.NewEngine(app.relayOptions())
	if err != nil {
		t.Fatal(err)
	}
	app.relay.engine = engine
	return engine
}

// groupApply applies changes as the group's owner would send them.
func groupApply(t *testing.T, app *App, changes ...relaysync.Change) {
	t.Helper()
	applier := app.relayOptions().Applier
	owner := relaysync.Member{Kid: "owner", Label: "Siège", Role: relaysync.RoleOwner, Sites: "*"}
	for _, change := range changes {
		if err := applier.Apply(context.Background(), owner, change); err != nil {
			t.Fatalf("%s: %v", change.Kind, err)
		}
	}
}

func groupChange(t *testing.T, kind, site string, data any) relaysync.Change {
	t.Helper()
	change, err := relaysync.NewChange(kind, site, data)
	if err != nil {
		t.Fatal(err)
	}
	return change
}

func groupData(t *testing.T) []relaysync.Change {
	return []relaysync.Change{
		groupChange(t, relaysync.KindSiteSave, "SITE-01", relaysync.SiteData{ID: "SITE-01", Name: "Siège Casablanca", Enabled: true}),
		groupChange(t, relaysync.KindSiteSave, "SITE-02", relaysync.SiteData{ID: "SITE-02", Name: "Rabat", Enabled: true}),
		// Same matricule as a local employee, another person.
		groupChange(t, relaysync.KindEmployeeSave, "SITE-01", payroll.Employee{ID: "EMP-0003", FirstName: "Youssef", LastName: "Alami",
			CIN: "ZZ999888", RIB: "011780000012345678901393", DaysWorked: 26, GrossCentimes: 900_000, SiteID: "SITE-01"}),
		groupChange(t, relaysync.KindEmployeeSave, "SITE-02", payroll.Employee{ID: "EMP-0100", FirstName: "Hind", LastName: "Saidi",
			CIN: "ZZ111000", RIB: "011780000099999999999903", DaysWorked: 26, GrossCentimes: 600_000, SiteID: "SITE-02"}),
		groupChange(t, relaysync.KindPeriodCreate, "*", store.CreatePeriodInput{Period: "2026-10"}),
	}
}

// Joining with data: no choice is refused; a failed safety snapshot refuses
// with nothing changed (no identity, no plan, data intact); a second join
// while one runs is refused.
func TestRelayJoinWithDataGuards(t *testing.T) {
	app, dir := joinTestApp(t)
	token := joinTestToken(t)
	preview, err := app.RelayJoinPreview(token)
	if err != nil || !preview.NeedsChoice || preview.Employees != 3 || preview.Periods != 1 || len(preview.Sites) != 2 {
		t.Fatalf("preview %+v / %v", preview, err)
	}
	if _, err := app.RelayJoin(RelayJoinInput{Token: token, InstanceLabel: "Agence"}); err == nil || !strings.Contains(err.Error(), "choisissez") {
		t.Fatalf("join without a choice: %v", err)
	}
	if _, err := app.RelayJoin(RelayJoinInput{Token: token, Mode: "merge"}); err == nil {
		t.Fatal("unknown mode accepted")
	}
	// Snapshot failure: the snapshot folder is a file.
	blocker := filepath.Join(dir, "not-a-folder")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	snapshotState.Store(&snapshotRuntime{manager: store.NewSnapshots(blocker, app.store)})
	if _, err := app.RelayJoin(RelayJoinInput{Token: token, Mode: JoinReplace}); err == nil || !strings.Contains(err.Error(), "snapshot") {
		t.Fatalf("join with a failed snapshot: %v", err)
	}
	if _, err := os.Stat(relaysync.ConfigPath(dir)); !os.IsNotExist(err) {
		t.Fatalf("identity written after a failed snapshot: %v", err)
	}
	if _, err := os.Stat(joinPlanPath(dir)); !os.IsNotExist(err) {
		t.Fatalf("plan written after a failed snapshot: %v", err)
	}
	if got := employeeIDs(t, app); len(got) != 3 {
		t.Fatalf("data changed: %v", got)
	}
	// No snapshot runtime at all: refused too (never « continue without backup »).
	snapshotState.Store(nil)
	if _, err := app.RelayJoin(RelayJoinInput{Token: token, Mode: JoinMigrate}); err == nil || !strings.Contains(err.Error(), "snapshots") {
		t.Fatalf("join without snapshots: %v", err)
	}
	// Single flight.
	relayJoinRunning.Store(true)
	if _, err := app.RelayJoin(RelayJoinInput{Token: token, Mode: JoinMigrate}); err == nil || !strings.Contains(err.Error(), "déjà en cours") {
		t.Fatalf("second concurrent join: %v", err)
	}
	relayJoinRunning.Store(false)
	// MCP callers cannot choose.
	if _, err := (&App{appCore: app.appCore, principal: &auth.User{ID: 1}}).RelayJoinPreview(token); err == nil {
		t.Fatal("preview allowed over MCP")
	}
	// With a working snapshot the network step is reached (a local, closed
	// port): nothing joined, the safety snapshot remains.
	snapshotState.Store(&snapshotRuntime{manager: store.NewSnapshots(snapshotDir(dir), app.store)})
	if _, err := app.RelayJoin(RelayJoinInput{Token: token, Mode: JoinMigrate}); err == nil {
		t.Fatal("joined an unreachable relay")
	}
	if _, err := os.Stat(relaysync.ConfigPath(dir)); !os.IsNotExist(err) {
		t.Fatalf("identity written although the join failed: %v", err)
	}
	if _, err := os.Stat(joinPlanPath(dir)); !os.IsNotExist(err) {
		t.Fatalf("plan kept although the join failed: %v", err)
	}
	if list, _ := store.ListSnapshots(snapshotDir(dir)); len(list) != 1 {
		t.Fatalf("safety snapshots: %d", len(list))
	}
}

// Migrate: once admitted the local data is parked and the tables emptied
// before the group's chain; at the head it is merged back with remapped site
// ids, the colliding matricule is reported (the group's record kept, the local
// one stays in the snapshot), nothing else is lost, and the merged data is
// queued for the group with change log entries — on the running engine.
func TestRelayJoinMigrate(t *testing.T) {
	app, dir := joinTestApp(t)
	ctx := context.Background()
	engine := activeEngine(t, app, "*", &relayJoinPlan{Mode: JoinMigrate, Room: joinTestRoom, TargetSiteName: "Agence Tanger",
		PrimarySite: "SITE-01", SafetySnapshot: "x", Phase: joinWaiting})
	hook := relayJoinHook{app: app}
	if err := hook.BeforeApply(ctx, engine.Status(ctx)); err != nil {
		t.Fatal(err)
	}
	if got := employeeIDs(t, app); len(got) != 0 {
		t.Fatalf("tables not emptied before the chain: %v", got)
	}
	if hasUsers, err := app.store.HasUsers(ctx); err != nil || !hasUsers {
		t.Fatal("user accounts removed")
	}
	view := app.currentJoinView()
	if view == nil || view.Phase != joinCleared || view.ParkedSnapshot == "" {
		t.Fatalf("plan after preparation: %+v", view)
	}
	if _, _, err := snapshotState.Load().manager.Verify(ctx, view.ParkedSnapshot); err != nil {
		t.Fatalf("parked snapshot: %v", err)
	}
	groupApply(t, app, groupData(t)...)
	if err := hook.AfterCatchUp(ctx, engine.Status(ctx)); err != nil {
		t.Fatal(err)
	}
	view = app.currentJoinView()
	if view.Phase != joinDone || view.Report == nil {
		t.Fatalf("plan after the catch-up: %+v", view)
	}
	sites := map[string]string{}
	for _, remap := range view.Report.Sites {
		sites[remap.From] = remap.To
	}
	if sites["SITE-01"] != "SITE-03" || sites["SITE-02"] != "SITE-04" {
		t.Fatalf("site map %+v", view.Report.Sites)
	}
	got := employeeIDs(t, app)
	want := map[string]string{"EMP-0001": "SITE-03", "EMP-0002": "SITE-04", "EMP-0003": "SITE-01", "EMP-0100": "SITE-02"}
	for id, site := range want {
		if got[id] != site {
			t.Fatalf("employees %v, want %v", got, want)
		}
	}
	if kept, err := app.store.GetEmployee(ctx, "EMP-0003"); err != nil || kept.LastName != "Alami" {
		t.Fatalf("group's record overwritten: %+v / %v", kept, err)
	}
	if len(view.Report.Collisions) != 1 || view.Report.Collisions[0].ID != "EMP-0003" {
		t.Fatalf("collisions %+v", view.Report.Collisions)
	}
	// Nothing lost: merged + reported = every local employee.
	if len(view.Report.Employees)+len(view.Report.Collisions) != 3 {
		t.Fatalf("report %+v", view.Report)
	}
	site, err := app.store.SiteByID(ctx, "SITE-03")
	if err != nil || site.Name != "Agence Tanger" {
		t.Fatalf("target site %+v / %v", site, err)
	}
	if site, _ := app.store.SiteByID(ctx, "SITE-01"); site.Name != "Siège Casablanca" {
		t.Fatalf("group site overwritten: %+v", site)
	}
	rows, err := app.store.ListNavette(ctx, "SITE-03", "2026-10")
	if err != nil || len(rows) != 1 || rows[0].Days[3] != "MAL" {
		t.Fatalf("navette %+v / %v", rows, err)
	}
	var inMonth int
	if err := app.store.WalkPeriodEmployees(ctx, "2026-10", func(employee payroll.Employee) error {
		inMonth++
		return nil
	}); err != nil || inMonth != 4 { // the group's two (period.create) + the two merged
		t.Fatalf("month employees %d / %v", inMonth, err)
	}
	users, err := app.ListUsers()
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range users {
		if user.Username == "paie.agadir" && (len(user.SiteIDs) != 1 || user.SiteIDs[0] != "SITE-04") {
			t.Fatalf("account sites not remapped: %+v", user.SiteIDs)
		}
	}
	// Published through the normal outbox and change log.
	if count, _ := app.store.CountRelayOutbox(ctx, joinTestRoom); count == 0 {
		t.Fatal("merged data not queued for the group")
	}
	entries, err := app.store.ListChangeLogEntries(ctx, store.ChangeLogFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var local int
	for _, entry := range entries {
		if entry.Origin == store.ChangeLogLocal {
			local++
		}
	}
	if local == 0 {
		t.Fatal("no change log entry for the migration")
	}
	if _, err := os.Stat(joinParkedPath(dir)); !os.IsNotExist(err) {
		t.Fatalf("parked copy kept after the migration: %v", err)
	}
	// Idempotent: another round does nothing more.
	before, _ := app.store.CountRelayOutbox(ctx, joinTestRoom)
	if err := hook.AfterCatchUp(ctx, engine.Status(ctx)); err != nil {
		t.Fatal(err)
	}
	if after, _ := app.store.CountRelayOutbox(ctx, joinTestRoom); after != before {
		t.Fatalf("published twice: %d → %d", before, after)
	}
	// Persisted: a restart reads the same finished plan.
	raw, _ := os.ReadFile(joinPlanPath(dir))
	var saved relayJoinPlan
	if json.Unmarshal(raw, &saved) != nil || saved.Phase != joinDone {
		t.Fatalf("plan file %s", raw)
	}
}

// Replace: a verified snapshot, the tables emptied before the chain, then the
// base holds exactly the group's data; accounts stay.
func TestRelayJoinReplace(t *testing.T) {
	app, _ := joinTestApp(t)
	ctx := context.Background()
	engine := activeEngine(t, app, "*", &relayJoinPlan{Mode: JoinReplace, Room: joinTestRoom, SafetySnapshot: "x", Phase: joinWaiting})
	hook := relayJoinHook{app: app}
	if err := hook.BeforeApply(ctx, engine.Status(ctx)); err != nil {
		t.Fatal(err)
	}
	view := app.currentJoinView()
	snapshot, _, err := snapshotState.Load().manager.Verify(ctx, view.ParkedSnapshot)
	if err != nil || snapshot.Employees != 3 {
		t.Fatalf("snapshot before replacement %+v / %v", snapshot, err)
	}
	groupApply(t, app, groupData(t)...)
	if err := hook.AfterCatchUp(ctx, engine.Status(ctx)); err != nil {
		t.Fatal(err)
	}
	if view := app.currentJoinView(); view.Phase != joinDone {
		t.Fatalf("plan %+v", view)
	}
	got := employeeIDs(t, app)
	if len(got) != 2 || got["EMP-0003"] != "SITE-01" || got["EMP-0100"] != "SITE-02" {
		t.Fatalf("employees %v, want the group's", got)
	}
	if kept, _ := app.store.GetEmployee(ctx, "EMP-0003"); kept.LastName != "Alami" {
		t.Fatalf("EMP-0003 %+v", kept)
	}
	sites, err := app.store.ListSites(ctx)
	if err != nil || len(sites) != 2 {
		t.Fatalf("sites %+v / %v", sites, err)
	}
	rows, _ := app.store.ListNavette(ctx, "", "2026-10")
	for _, row := range rows {
		if len(row.Days) != 0 || row.EmployeeID == "EMP-0001" {
			t.Fatalf("local navette left: %+v", rows)
		}
	}
	if hasUsers, err := app.store.HasUsers(ctx); err != nil || !hasUsers {
		t.Fatal("user accounts removed")
	}
	if count, _ := app.store.CountRelayOutbox(ctx, joinTestRoom); count != 0 {
		t.Fatalf("replace queued %d changes", count)
	}
	// The account limited to the local SITE-02 would now see the group's SITE-02: paused.
	if view := app.currentJoinView(); view.Cleared == nil || len(view.Cleared.PausedUsers) != 1 || view.Cleared.PausedUsers[0] != "paie.agadir" {
		t.Fatalf("paused accounts %+v", view.Cleared)
	}
	users, err := app.ListUsers()
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range users {
		if user.Username == "paie.agadir" && !user.Paused {
			t.Fatal("site-limited account still active after the replacement")
		}
	}
}

// While the base is prepared or merged, relayed local writes are refused
// (they would land beside the parked data); a reset midway keeps the parked
// copy and names the snapshot.
func TestRelayJoinWriteGateAndResetMidway(t *testing.T) {
	app, dir := joinTestApp(t)
	ctx := context.Background()
	engine := activeEngine(t, app, "*", &relayJoinPlan{Mode: JoinMigrate, Room: joinTestRoom, SafetySnapshot: "x", Phase: joinWaiting})
	if err := (relayJoinHook{app: app}).BeforeApply(ctx, engine.Status(ctx)); err != nil {
		t.Fatal(err)
	}
	employee := payroll.Employee{ID: "EMP-0009", FirstName: "Rita", LastName: "Amrani", CIN: "AB999111",
		RIB: "011780000099998888777797", DaysWorked: 26, GrossCentimes: 500_000, SiteID: "SITE-01"}
	if _, err := app.SaveEmployee(employee); err == nil || !strings.Contains(err.Error(), "adhésion au groupe en cours") {
		t.Fatalf("write during the join: %v", err)
	}
	if _, err := app.RelayReset(); err != nil {
		t.Fatal(err)
	}
	view := app.currentJoinView()
	if view == nil || view.Phase != "abandoned" || !strings.Contains(view.Error, view.ParkedSnapshot) || view.ParkedSnapshot == "" {
		t.Fatalf("reset midway: %+v", view)
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "relay", "join-parked-interrompu-*"+store.BackupExtension))
	if len(matches) != 1 {
		t.Fatalf("parked copy not kept: %v", matches)
	}
	// Writes are possible again (no group any more).
	if _, err := app.SaveEmployee(employee); err != nil {
		t.Fatal(err)
	}
}

// A different matricule with a RIB the group already uses is reported, not
// merged (every member would refuse it); a month closed here but draft in the
// group keeps the group's month and leaves the local entries in the snapshot.
func TestRelayJoinMigrateIdentifierAndMonthConflicts(t *testing.T) {
	app, _ := joinTestApp(t)
	ctx := context.Background()
	if _, err := app.CreatePeriod(store.CreatePeriodInput{Period: "2026-09"}); err != nil {
		t.Fatal(err)
	}
	if err := app.ClosePeriod("2026-09"); err != nil {
		t.Fatal(err)
	}
	engine := activeEngine(t, app, "*", &relayJoinPlan{Mode: JoinMigrate, Room: joinTestRoom, SafetySnapshot: "x", Phase: joinWaiting})
	hook := relayJoinHook{app: app}
	if err := hook.BeforeApply(ctx, engine.Status(ctx)); err != nil {
		t.Fatal(err)
	}
	changes := groupData(t)
	changes = append(changes,
		// Another matricule, the RIB of the local EMP-0001.
		groupChange(t, relaysync.KindEmployeeSave, "SITE-01", payroll.Employee{ID: "EMP-0200", FirstName: "Adil", LastName: "Kettani",
			CIN: "ZZ555444", RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 610_000, SiteID: "SITE-01"}),
		groupChange(t, relaysync.KindPeriodCreate, "*", store.CreatePeriodInput{Period: "2026-09"}),
	)
	groupApply(t, app, changes...)
	if err := hook.AfterCatchUp(ctx, engine.Status(ctx)); err != nil {
		t.Fatal(err)
	}
	report := app.currentJoinView().Report
	found := false
	for _, collision := range report.Collisions {
		if collision.ID == "EMP-0001" && collision.Field == "rib" && collision.With == "EMP-0200" {
			found = true
		}
	}
	if !found {
		t.Fatalf("RIB collision not reported: %+v", report.Collisions)
	}
	if got := employeeIDs(t, app); got["EMP-0001"] != "" {
		t.Fatalf("EMP-0001 merged despite the RIB collision: %v", got)
	}
	if len(report.MonthsKept) != 1 || report.MonthsKept[0] != "2026-09" {
		t.Fatalf("months kept %+v", report.MonthsKept)
	}
	var september int
	if err := app.store.WalkPeriodEmployees(ctx, "2026-09", func(employee payroll.Employee) error {
		if employee.ID == "EMP-0002" {
			september++
		}
		return nil
	}); err != nil || september != 0 {
		t.Fatalf("closed local entries merged into the group's draft month: %d / %v", september, err)
	}
}

// The preparation's snapshot fails: nothing is emptied, the plan stays at
// « waiting » and the engine retries later.
func TestRelayJoinPreparationSnapshotFailure(t *testing.T) {
	app, dir := joinTestApp(t)
	ctx := context.Background()
	engine := activeEngine(t, app, "*", &relayJoinPlan{Mode: JoinMigrate, Room: joinTestRoom, SafetySnapshot: "x", Phase: joinWaiting})
	blocker := filepath.Join(dir, "not-a-folder")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	snapshotState.Store(&snapshotRuntime{manager: store.NewSnapshots(blocker, app.store)})
	if err := (relayJoinHook{app: app}).BeforeApply(ctx, engine.Status(ctx)); err == nil {
		t.Fatal("preparation went on without its snapshot")
	}
	if got := employeeIDs(t, app); len(got) != 3 {
		t.Fatalf("data changed: %v", got)
	}
	if view := app.currentJoinView(); view.Phase != joinWaiting {
		t.Fatalf("plan moved: %+v", view)
	}
	// A plan for another room is refused as unclear.
	status := engine.Status(ctx)
	status.Room = "ffffffffffffffffffffffffffffffff"
	if err := (relayJoinHook{app: app}).BeforeApply(ctx, status); err == nil {
		t.Fatal("plan of another group accepted")
	}
}
