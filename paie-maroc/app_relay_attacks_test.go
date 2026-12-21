package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// largeClosedMonth closes 2025-01 with n employees on two sites, each pay
// with variables (the largest month a poste sends to a joiner).
func largeClosedMonth(t *testing.T, db *store.Store, n int) []payroll.Employee {
	t.Helper()
	ctx := context.Background()
	if _, err := db.SaveSite(ctx, store.Site{ID: "SITE-02", Name: "Agadir", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2025-01"}); err != nil {
		t.Fatal(err)
	}
	employees := make([]payroll.Employee, n)
	for i := range employees {
		site := "SITE-01"
		if i%4 == 0 {
			site = "SITE-02"
		}
		employees[i] = payroll.Employee{
			ID: fmt.Sprintf("EMP-%04d", i+1), FirstName: "Nadia", LastName: fmt.Sprintf("Idrissi%d", i), DaysWorked: 26,
			GrossCentimes: int64(600_000 + i*1000), SiteID: site, HireDate: "2024-01-01", JobTitle: "Réceptionniste de nuit",
			CIN: fmt.Sprintf("AB%06d", i), Dependants: i % 4, AdvanceCentimes: int64(i%3) * 50_000,
		}
		if err := db.Upsert(ctx, employees[i]); err != nil {
			t.Fatal(err)
		}
		if err := db.SavePeriodEmployee(ctx, "2025-01", employees[i]); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.ClosePeriod(ctx, "2025-01"); err != nil {
		t.Fatal(err)
	}
	return employees
}

// The archive of a 500-employee month: every change under the event budget;
// delivered across a restart, with duplicates and in another order, it
// closes the month with exactly the frozen pays; a second copy of the month
// (a live close racing the seed for a poste joining during a close) changes
// nothing, in either order.
func TestRelayArchiveOfALargeMonth(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	owner := newTestApp(t).store
	employees := largeClosedMonth(t, owner, 500)
	want, err := owner.PeriodCloseSnapshots(ctx, "2025-01")
	if err != nil || len(want.Snapshots) != 500 {
		t.Fatalf("closed month %d %v", len(want.Snapshots), err)
	}
	changes, err := relaysync.PeriodArchiveChanges(want)
	if err != nil {
		t.Fatal(err)
	}
	marker := changes[len(changes)-1]
	chunks := changes[:len(changes)-1]
	if marker.Kind != relaysync.KindPeriodArchiveClose || len(chunks) < 2 {
		t.Fatalf("%d chunks, last %s", len(chunks), marker.Kind)
	}
	for _, change := range changes {
		raw, _ := json.Marshal(change)
		if len(raw) > 160<<10 {
			t.Fatalf("%s of %d bytes over the event budget", change.Kind, len(raw))
		}
	}
	t.Logf("500 pays: %d archive chunks", len(chunks))

	joiner := func() *store.Store {
		db := newTestApp(t).store
		if _, err := db.SaveSite(ctx, store.Site{ID: "SITE-02", Name: "Agadir", Enabled: true}); err != nil {
			t.Fatal(err)
		}
		for _, employee := range employees {
			if err := db.Upsert(ctx, employee); err != nil {
				t.Fatal(err)
			}
		}
		return db
	}
	// Restart mid-way (a new applier on the same base), duplicates, reversed order.
	db := joiner()
	half := len(chunks) / 2
	applyAll(t, db, chunks[:half], nil)
	var rest []relaysync.Change
	for i := len(chunks) - 1; i >= half; i-- {
		rest = append(rest, chunks[i])
	}
	rest = append(rest, chunks[0], chunks[len(chunks)-1])
	applyAll(t, db, rest, nil)
	applyAll(t, db, []relaysync.Change{marker, marker}, nil)
	got, err := db.PeriodCloseSnapshots(ctx, "2025-01")
	if err != nil || got.ClosedAt != want.ClosedAt || store.SnapshotDigest(got.Snapshots) != store.SnapshotDigest(want.Snapshots) {
		t.Fatalf("archive across a restart: %d pays %v", len(got.Snapshots), err)
	}

	// Marker before the last chunk (impossible in one chain): refused, month
	// left open, never half closed.
	early := joiner()
	applier := relaysync.StoreApplier{Target: early, Self: func() string { return "self" }}
	author := relaysync.Member{Kid: "owner-kid", Role: relaysync.RoleOwner, Sites: "*"}
	for _, chunk := range chunks[1:] {
		if err := applier.Apply(ctx, author, chunk); err != nil {
			t.Fatal(err)
		}
	}
	if err := applier.Apply(ctx, author, marker); err == nil {
		t.Fatal("marker with a missing chunk closed the month")
	}
	if period, err := early.GetPeriod(ctx, "2025-01"); err == nil && period.Status == store.PeriodClosed {
		t.Fatal("month closed from an incomplete archive")
	}

	// A poste joining during a close receives the live close and the archive.
	live, err := relaysync.PeriodCloseChangesV2(want)
	if err != nil {
		t.Fatal(err)
	}
	for name, order := range map[string][]relaysync.Change{
		"live then archive": append(append([]relaysync.Change{}, live...), changes...),
		"archive then live": append(append([]relaysync.Change{}, changes...), live...),
	} {
		db := joiner()
		applyAll(t, db, order, nil)
		got, err := db.PeriodCloseSnapshots(ctx, "2025-01")
		if err != nil || store.SnapshotDigest(got.Snapshots) != store.SnapshotDigest(want.Snapshots) || got.ClosedAt != want.ClosedAt {
			t.Fatalf("%s: %d pays %v", name, len(got.Snapshots), err)
		}
	}
}

// A closed month arriving where the month is still open: the month is
// closed with the group's frozen pays; the local lines are kept in a
// snapshot first and a notice tells how many were replaced, listing those of
// sites the archive does not carry.
func TestRelayClosedMonthArrivingWhereOpenLocally(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	owner := newTestApp(t).store
	employees := largeClosedMonth(t, owner, 20)
	want, _ := owner.PeriodCloseSnapshots(ctx, "2025-01")
	changes, err := relaysync.PeriodArchiveChanges(want)
	if err != nil {
		t.Fatal(err)
	}
	app := newTestApp(t)
	db := app.store
	for _, site := range []string{"SITE-02", "SITE-03"} {
		if _, err := db.SaveSite(ctx, store.Site{ID: site, Name: site, Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2025-01"}); err != nil {
		t.Fatal(err)
	}
	for _, employee := range employees {
		if err := db.Upsert(ctx, employee); err != nil {
			t.Fatal(err)
		}
	}
	edited := employees[1]
	edited.DaysWorked = 3
	if err := db.SavePeriodEmployee(ctx, "2025-01", edited); err != nil {
		t.Fatal(err)
	}
	local := payroll.Employee{ID: "LOCAL-1", FirstName: "Karim", LastName: "Local", DaysWorked: 26, GrossCentimes: 500_000, SiteID: "SITE-01", HireDate: "2024-01-01"}
	if err := db.Upsert(ctx, local); err != nil {
		t.Fatal(err)
	}
	if err := db.SavePeriodEmployee(ctx, "2025-01", local); err != nil {
		t.Fatal(err)
	}
	// A line of a site the archive does not carry (the joiner's own site).
	own := payroll.Employee{ID: "LOCAL-3", FirstName: "Sara", LastName: "Fès", DaysWorked: 26, GrossCentimes: 450_000, SiteID: "SITE-03", HireDate: "2024-01-01"}
	if err := db.Upsert(ctx, own); err != nil {
		t.Fatal(err)
	}
	if err := db.SavePeriodEmployee(ctx, "2025-01", own); err != nil {
		t.Fatal(err)
	}
	before, err := db.OpenMonthLines(ctx, "2025-01")
	if err != nil || len(before) < 3 {
		t.Fatalf("open month lines %v %v", before, err)
	}
	applier := relaysync.StoreApplier{Target: db, Self: func() string { return "self" }, ArchiveClosing: app.relayArchiveClosing}
	author := relaysync.Member{Kid: "owner-kid", Label: "Siège", Role: relaysync.RoleOwner, Sites: "*"}
	for _, change := range changes {
		if err := applier.Apply(ctx, author, change); err != nil {
			t.Fatal(err)
		}
	}
	notices, err := db.OpenSyncConflicts(ctx)
	if err != nil || len(notices) != 1 || notices[0].Kind != store.ConflictClosedMonth {
		t.Fatalf("notices %+v %v", notices, err)
	}
	prefix := fmt.Sprintf("Mois 2025-01 clôturé par le groupe : %d lignes locales remplacées", len(before))
	if !strings.HasPrefix(notices[0].Detail, prefix) || !strings.Contains(notices[0].Detail, "LOCAL-3") || strings.Contains(notices[0].Detail, "LOCAL-1") {
		t.Fatalf("notice %q, want %q… listing LOCAL-3 only", notices[0].Detail, prefix)
	}
	if _, err := db.GetPeriodEmployee(ctx, "2025-01", own.ID); err == nil {
		t.Fatal("the month is closed with a line the group's month does not hold")
	}
	// The same archive again (month already closed here): no new notice.
	for _, change := range changes {
		if err := applier.Apply(ctx, author, change); err != nil {
			t.Fatal(err)
		}
	}
	if again, _ := db.OpenSyncConflicts(ctx); len(again) != 1 {
		t.Fatalf("notices after a second archive: %d", len(again))
	}
	got, err := db.PeriodCloseSnapshots(ctx, "2025-01")
	if err != nil || got.ClosedAt != want.ClosedAt || store.SnapshotDigest(got.Snapshots) != store.SnapshotDigest(want.Snapshots) {
		t.Fatalf("open month closed with %d pays (%v), want the group's %d", len(got.Snapshots), err, len(want.Snapshots))
	}
	if pay, _ := db.GetPeriodEmployee(ctx, "2025-01", edited.ID); pay.DaysWorked != 26 {
		t.Fatalf("local open edit kept in the closed month: %d days", pay.DaysWorked)
	}
	if _, err := db.GetPeriodEmployee(ctx, "2025-01", local.ID); err == nil {
		t.Fatal("a local pay line not in the group's month stayed in the closed month")
	}
	if _, err := db.GetEmployee(ctx, local.ID); err != nil {
		t.Fatal("the local employee itself was removed")
	}
}

// « Rester connecté » tokens of a group account are revoked by a newer
// sign-in elsewhere (the restarted window shows the login screen); a stale
// claim replayed after a newer sign-in here leaves its token alone; the
// tokens of local accounts are never touched.
func TestRelaySessionClaimRevokesRememberedTokens(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	app, _ := ownerTestApp(t)
	app.dbAppDir = t.TempDir()
	selfKid := app.relayEngine().Status(ctx).Kid
	if _, err := app.CreateUser(auth.CreateInput{Username: "kim.paie", DisplayName: "Kim", Password: rememberTestPassword, Role: "admin"}); err != nil {
		t.Fatal(err)
	}
	account := makeGroupAccount(t, app, selfKid, "kim.paie", "")
	other := relaysync.Member{Kid: "kid-b", Label: "Agence B", Role: relaysync.RoleAdmin, Kind: relaysync.InstallClone, Sites: "*"}

	// A local account's token survives a claim of the same username.
	if _, err := app.LoginRemember("admin.paie", rememberTestPassword, true); err != nil {
		t.Fatal(err)
	}
	if err := app.relaySessionClaimed(ctx, relaysync.SessionClaim{Account: "kid-x/admin.paie", Username: "admin.paie",
		At: time.Now().Add(time.Minute).UnixMilli()}, other); err != nil {
		t.Fatal(err)
	}
	requireRestored(t, app, true)

	if _, err := app.LoginRemember("kim.paie", rememberTestPassword, true); err != nil {
		t.Fatal(err)
	}
	// Stale claim (older than this sign-in), replayed: token kept.
	if err := app.relaySessionClaimed(ctx, relaysync.SessionClaim{Account: account, Username: "kim.paie",
		At: time.Now().Add(-time.Hour).UnixMilli()}, other); err != nil {
		t.Fatal(err)
	}
	if !app.sessionStillOpen() {
		t.Fatal("stale claim ended the session")
	}
	requireRestored(t, app, true)
	// Newer sign-in elsewhere: session ended, token gone, restart shows the login screen.
	if err := app.relaySessionClaimed(ctx, relaysync.SessionClaim{Account: account, Username: "kim.paie",
		At: time.Now().Add(2 * time.Second).UnixMilli()}, other); err != nil {
		t.Fatal(err)
	}
	if app.sessionStillOpen() {
		t.Fatal("session open after a newer sign-in elsewhere")
	}
	requireRestored(t, app, false)
}

// Clock skew: the sign-in is stamped past a claim seen here from a poste
// ahead; its remembered token carries that stamped time, so a claim between
// the local clock and the stamped time ends neither the session nor the
// token, and a newer one ends both.
func TestRelaySessionClaimTokenFollowsStampedTime(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	app, _ := ownerTestApp(t)
	app.dbAppDir = t.TempDir()
	selfKid := app.relayEngine().Status(ctx).Kid
	if _, err := app.CreateUser(auth.CreateInput{Username: "kim.paie", DisplayName: "Kim", Password: rememberTestPassword, Role: "admin"}); err != nil {
		t.Fatal(err)
	}
	account := makeGroupAccount(t, app, selfKid, "kim.paie", "")
	other := relaysync.Member{Kid: "kid-b", Label: "Agence B", Role: relaysync.RoleAdmin, Kind: relaysync.InstallClone, Sites: "*"}
	ahead := time.Now().Add(time.Minute).UnixMilli()
	if err := app.store.AdvanceEntityClocks(ctx, []string{sessionClockKey(account)}, store.EntityClock{At: ahead, Rank: 1, Kid: "kid-b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.LoginRemember("kim.paie", rememberTestPassword, true); err != nil {
		t.Fatal(err)
	}
	if err := app.relaySessionClaimed(ctx, relaysync.SessionClaim{Account: account, Username: "kim.paie",
		At: ahead - 30_000}, other); err != nil {
		t.Fatal(err)
	}
	if !app.sessionStillOpen() {
		t.Fatal("claim older than the stamped sign-in ended the session")
	}
	requireRestored(t, app, true)
	if err := app.relaySessionClaimed(ctx, relaysync.SessionClaim{Account: account, Username: "kim.paie",
		At: ahead + 60_000}, other); err != nil {
		t.Fatal(err)
	}
	if app.sessionStillOpen() {
		t.Fatal("session open after a newer sign-in elsewhere")
	}
	requireRestored(t, app, false)
}

// The situation chosen for a préétabli employee reaches the other postes on
// the employee's site domain; an older choice never overwrites a newer one;
// a branch of another site refuses it.
func TestRelayCNSSSituationSyncs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	app, room := ownerTestApp(t)
	if _, err := app.store.SaveSite(ctx, store.Site{ID: "SITE-02", Name: "Agadir", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := app.store.Upsert(ctx, payroll.Employee{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CNSS: "123456784",
		DaysWorked: 26, GrossCentimes: 800_000, SiteID: "SITE-02", HireDate: "2024-01-01"}); err != nil {
		t.Fatal(err)
	}
	if err := app.SaveCNSSSituation("2026-10", "123456784", "so"); err != nil {
		t.Fatal(err)
	}
	var sent []relaysync.Change
	for _, change := range outboxChanges(t, app, room) {
		if change.Kind == relaysync.KindCNSSSituationSave {
			sent = append(sent, change)
		}
	}
	if len(sent) != 1 || sent[0].Site != "SITE-02" || sent[0].At == 0 {
		t.Fatalf("situation changes %+v", sent)
	}
	other := newTestApp(t).store
	applyAll(t, other, sent, nil)
	if got, _ := other.CNSSSituations(ctx, "2026-10"); got["123456784"] != "SO" {
		t.Fatalf("received %v", got)
	}
	newer := sent[0]
	newer.At += 60_000
	newer.Data, _ = json.Marshal(relaysync.CNSSSituation{Period: "2026-10", CNSS: "123456784", Code: "CS"})
	older := sent[0]
	older.At -= 60_000
	older.Data, _ = json.Marshal(relaysync.CNSSSituation{Period: "2026-10", CNSS: "123456784", Code: ""})
	applyAll(t, other, []relaysync.Change{newer, older}, nil)
	if got, _ := other.CNSSSituations(ctx, "2026-10"); got["123456784"] != "CS" {
		t.Fatalf("older choice won: %v", got)
	}
	// A branch author of another site may not set it.
	branch := relaysync.StoreApplier{Target: other, Self: func() string { return "self" }}
	author := relaysync.Member{Kid: "branch-kid", Role: relaysync.RoleAdmin, Kind: relaysync.InstallBranch, Sites: "SITE-03"}
	newer.At += 60_000
	if err := branch.Apply(ctx, author, newer); err == nil {
		t.Fatal("a branch of another site set the situation")
	}
}
