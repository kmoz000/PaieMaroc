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

// closedMonthFixture: SITE-01 and SITE-02 employees, one closed month 2025-01
// and one draft month 2025-02.
func closedMonthFixture(t *testing.T, app *App) {
	t.Helper()
	ctx := context.Background()
	if _, err := app.store.SaveSite(ctx, store.Site{ID: "SITE-02", Name: "Agadir", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2025-01"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		site := "SITE-01"
		if i%3 == 0 {
			site = "SITE-02"
		}
		employee := payroll.Employee{
			ID: fmt.Sprintf("EMP-%04d", i+1), FirstName: "Nadia", LastName: fmt.Sprintf("Idrissi%d", i), DaysWorked: 26,
			GrossCentimes: int64(600_000 + i*1000), SiteID: site, HireDate: "2024-01-01",
		}
		if err := app.store.Upsert(ctx, employee); err != nil {
			t.Fatal(err)
		}
		if err := app.store.SavePeriodEmployee(ctx, "2025-01", employee); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.store.ClosePeriod(ctx, "2025-01"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2025-02"}); err != nil {
		t.Fatal(err)
	}
}

// A poste joining later receives the closed months (group seed): compressed
// chunks per site then the marker; closed and read-only there, identical
// frozen pays and closing time, within the receiver's sites; a month already
// closed is kept; the chunks survive a restart before the marker.
func TestRelaySeedSendsClosedMonthsToJoiners(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	app, room := ownerTestApp(t)
	closedMonthFixture(t, app)
	if err := app.relaySeed(ctx, app.relayEngine()); err != nil {
		t.Fatal(err)
	}
	seed := outboxChanges(t, app, room)
	var archives, markers int
	for i, change := range seed {
		switch change.Kind {
		case relaysync.KindPeriodSnapshots, relaysync.KindPeriodClose:
			t.Fatalf("seed uses the uncompressed close kinds: %s", change.Kind)
		case relaysync.KindPeriodArchive:
			archives++
			if markers > 0 {
				t.Fatal("archive chunk after its marker")
			}
			if len(change.Data) > 100<<10 {
				t.Fatalf("archive chunk of %d bytes", len(change.Data))
			}
			if change.Site != "SITE-01" && change.Site != "SITE-02" {
				t.Fatalf("archive chunk on site %q (must be a site domain)", change.Site)
			}
		case relaysync.KindPeriodArchiveClose:
			markers++
			if change.Site != "*" {
				t.Fatalf("marker site %q", change.Site)
			}
		}
		if change.At == 0 {
			t.Fatalf("change %d (%s) without origin time", i, change.Kind)
		}
	}
	if archives < 2 || markers != 1 {
		t.Fatalf("archives %d markers %d", archives, markers)
	}
	want, err := app.store.PeriodCloseSnapshots(ctx, "2025-01")
	if err != nil {
		t.Fatal(err)
	}
	if on, _ := app.store.ClosedMonthsOnChain(ctx, room); !on["2025-01"] {
		t.Fatal("closed month not marked as in the chain")
	}

	// All-sites joiner; the chunks are applied by one process, the marker by
	// another (restart in between: the staging is in the database).
	joiner := newTestApp(t).store
	var head, tail []relaysync.Change
	for _, change := range seed {
		if change.Kind == relaysync.KindPeriodArchiveClose {
			tail = append(tail, change)
		} else {
			head = append(head, change)
		}
	}
	applyAll(t, joiner, head, nil)
	if got, err := joiner.GetPeriod(ctx, "2025-01"); err == nil && got.Status == store.PeriodClosed {
		t.Fatal("month closed before its marker")
	}
	applyAll(t, joiner, tail, nil)
	got, err := joiner.PeriodCloseSnapshots(ctx, "2025-01")
	if err != nil {
		t.Fatal(err)
	}
	if got.ClosedAt != want.ClosedAt || store.SnapshotDigest(got.Snapshots) != store.SnapshotDigest(want.Snapshots) || len(got.Snapshots) != 30 {
		t.Fatalf("closed month differs: %d pays, closedAt %q want %q", len(got.Snapshots), got.ClosedAt, want.ClosedAt)
	}
	if draft, err := joiner.GetPeriod(ctx, "2025-02"); err != nil || draft.Status != store.PeriodDraft {
		t.Fatalf("draft month %+v %v", draft, err)
	}
	// Read-only like a local closed month.
	employee, _ := joiner.GetEmployee(ctx, "EMP-0002")
	employee.DaysWorked = 3
	if err := joiner.SavePeriodEmployee(ctx, "2025-01", employee); err == nil {
		t.Fatal("received closed month edited")
	}
	// A second archive of a month already closed here changes nothing.
	again, err := relaysync.PeriodArchiveChanges(store.PeriodCloseData{Period: "2025-01", ClosedAt: "2099-01-01 00:00:00",
		Snapshots: map[string]string{"EMP-0002": want.Snapshots["EMP-0002"]}})
	if err != nil {
		t.Fatal(err)
	}
	applyAll(t, joiner, again, nil)
	if kept, _ := joiner.PeriodCloseSnapshots(ctx, "2025-01"); kept.ClosedAt != want.ClosedAt || len(kept.Snapshots) != 30 {
		t.Fatalf("closed month overwritten: %d pays, closedAt %q", len(kept.Snapshots), kept.ClosedAt)
	}

	// Branch joiner (SITE-02 only): only its site's pays, including the pay
	// of an employee it does not hold (moved away since): a closed line is
	// history of the site where it was earned and stands on its snapshot.
	branch := newTestApp(t).store
	branchApplier := relaysync.StoreApplier{Target: branch, Blobs: relaysync.NewBlobReassembler(),
		Self: func() string { return "branch-kid" }, Sites: func() string { return "SITE-02" }}
	owner := relaysync.Member{Kid: "owner-kid", Label: "Siège", Role: relaysync.RoleOwner, Sites: "*"}
	for _, change := range seed {
		if change.Site != "SITE-02" && !relaysync.IsCommonKind(change.Kind) {
			continue // another site's domain: never delivered to a branch (V2.4)
		}
		if (change.Kind == relaysync.KindEmployeeSave || change.Kind == relaysync.KindPeriodEmployeeSave) &&
			strings.Contains(string(change.Data), `"EMP-0004"`) {
			continue // moved to another site before the branch joined
		}
		if err := branchApplier.Apply(ctx, owner, change); err != nil {
			t.Fatalf("branch %s: %v", change.Kind, err)
		}
	}
	mine, err := branch.PeriodCloseSnapshots(ctx, "2025-01")
	if err != nil {
		t.Fatal(err)
	}
	if len(mine.Snapshots) != 10 { // 10 SITE-02 pays, EMP-0004's included
		t.Fatalf("branch holds %d pays, want 10", len(mine.Snapshots))
	}
	for id, snapshot := range mine.Snapshots {
		if store.SnapshotSite(snapshot) != "SITE-02" {
			t.Fatalf("branch received %s of %s", id, store.SnapshotSite(snapshot))
		}
	}
}

// A poste of a group created by an older version: the first invitation adds
// the closed months missing from the chain, once.
func TestRelayInvitationBackfillsClosedMonthsOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	app, room := ownerTestApp(t)
	closedMonthFixture(t, app)
	app.relayBackfillClosedMonths()
	count := func() int {
		n := 0
		for _, change := range outboxChanges(t, app, room) {
			if change.Kind == relaysync.KindPeriodArchiveClose {
				n++
			}
		}
		return n
	}
	if count() != 1 {
		t.Fatalf("backfill markers %d", count())
	}
	app.relayBackfillClosedMonths()
	if count() != 1 {
		t.Fatal("closed month sent twice")
	}
	if on, _ := app.store.ClosedMonthsOnChain(ctx, "another-room"); len(on) != 0 {
		t.Fatal("marker not tied to its group")
	}
}

// Sync turned off: edits are queued with their origin time, survive a
// restart of the app, and stay queued until sync is turned back on.
func TestRelayPausedEditsAreQueuedAcrossRestart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	app, room := ownerTestApp(t)
	if err := app.relayEngine().SetEnabled(ctx, false); err != nil {
		t.Fatal(err)
	}
	// Restart: a new engine from the saved (disabled) identity.
	engine, err := relaysync.NewEngine(app.relayOptions())
	if err != nil {
		t.Fatal(err)
	}
	app.relay.engine = engine
	before := time.Now().UnixMilli()
	employee := payroll.Employee{ID: "EMP-0001", FirstName: "Nadia", LastName: "Hors synchro", DaysWorked: 26, GrossCentimes: 800_000, SiteID: "SITE-01"}
	if _, err := app.SaveEmployee(employee); err != nil {
		t.Fatal(err)
	}
	changes := outboxChanges(t, app, room)
	if len(changes) != 1 || changes[0].Kind != relaysync.KindEmployeeSave || changes[0].At < before {
		t.Fatalf("outbox while off: %+v", changes)
	}
	status, err := app.RelayStatus()
	if err != nil || status.Enabled || status.State != "off" || status.Pending != 1 {
		t.Fatalf("status while off %+v %v", status.Status, err)
	}
	if err := engine.SetEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	engine.Stop() // no relay here: the change waits in the outbox, it is not dropped
	if pending := app.relayEngine().Status(ctx).Pending; pending != 1 {
		t.Fatalf("pending after resume %d", pending)
	}
}

// makeGroupAccount makes username on app the group account created by
// ownerKid: on the owner itself, through a poste's published directory; on
// another poste, through the owner's user.command (temporary password).
func makeGroupAccount(t *testing.T, app *App, ownerKid, username, password string) string {
	t.Helper()
	ctx := context.Background()
	account := store.GroupAccountKey(ownerKid, username)
	if app.relayEngine().Status(ctx).Kid == ownerKid {
		if err := app.store.SaveRemoteUserDirectory(ctx, "kid-of-a-branch", "Agence", "SITE-02", time.Now().UTC().Format(time.RFC3339Nano),
			[]store.DirectoryUser{{Username: username, Role: "admin", Enabled: true, GroupAccount: account}}, nil); err != nil {
			t.Fatal(err)
		}
		return account
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	result, err := app.store.ApplyUserCommand(ctx, store.UserCommand{CommandID: "cmd-" + username, TargetKid: app.relayEngine().Status(ctx).Kid,
		Op: store.UserOpUpsert, Username: username, DisplayName: "Compte de groupe", Role: "admin", Enabled: true, PasswordHash: hash}, ownerKid, "Siège")
	if err != nil || result.Status != store.UserCmdApplied {
		t.Fatalf("group account on the poste: %+v %v", result, err)
	}
	return account
}

func queuedClaims(t *testing.T, app *App, room string) []relaysync.SessionClaim {
	t.Helper()
	var claims []relaysync.SessionClaim
	for _, change := range outboxChanges(t, app, room) {
		if change.Kind == relaysync.KindSessionClaim {
			var claim relaysync.SessionClaim
			_ = json.Unmarshal(change.Data, &claim)
			claims = append(claims, claim)
		}
	}
	return claims
}

// One session per group account across the group.
func TestRelaySessionClaimEndsTheOlderSessionOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	app, room := ownerTestApp(t)
	app.dbAppDir = t.TempDir()
	selfKid := app.relayEngine().Status(ctx).Kid
	if _, err := app.CreateUser(auth.CreateInput{Username: "kim.paie", DisplayName: "Kim", Password: "phrase secrète robuste", Role: "admin"}); err != nil {
		t.Fatal(err)
	}
	// A local account signing in claims nothing.
	if _, err := app.Login("kim.paie", "phrase secrète robuste"); err != nil {
		t.Fatal(err)
	}
	if claims := queuedClaims(t, app, room); len(claims) != 0 {
		t.Fatalf("local account claimed a session: %+v", claims)
	}
	account := makeGroupAccount(t, app, selfKid, "kim.paie", "")
	app.groupSession.lastClaim = nil
	// The relay of ownerTestApp is unreachable: the local sign-in still works
	// and its claim waits in the outbox.
	if _, err := app.Login("Kim.Paie", "phrase secrète robuste"); err != nil {
		t.Fatal(err)
	}
	claims := queuedClaims(t, app, room)
	if len(claims) != 1 || claims[0].Account != account || claims[0].At == 0 {
		t.Fatalf("claim not queued: %+v", claims)
	}
	claim := claims[0]
	// Repeated sign-ins within the interval are not sent again.
	if _, err := app.Login("kim.paie", "phrase secrète robuste"); err != nil {
		t.Fatal(err)
	}
	if n := len(queuedClaims(t, app, room)); n != 1 {
		t.Fatalf("%d claims queued for two sign-ins in a row", n)
	}
	kim, _ := app.currentUser()
	admin, err := app.store.ListUsers(ctx, kim.ID)
	if err != nil {
		t.Fatal(err)
	}
	var adminID int64
	for _, user := range admin {
		if user.Username == "admin.paie" {
			adminID = user.ID
		}
	}
	now := time.Now()
	if _, err := app.store.CreateRememberedSession(ctx, kim.ID, "dev", "Poste A", now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.CreateRememberedSession(ctx, adminID, "dev", "Poste A", now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	other := relaysync.Member{Kid: "kid-b", Label: "Agence B", Role: relaysync.RoleAdmin, Kind: relaysync.InstallClone, Sites: "*"}
	applier := relaysync.StoreApplier{Target: app.store, Self: func() string { return selfKid }, SessionClaimed: app.relaySessionClaimed}
	apply := func(author relaysync.Member, c relaysync.SessionClaim) {
		t.Helper()
		change, err := relaysync.NewChange(relaysync.KindSessionClaim, "SITE-01", c)
		if err != nil {
			t.Fatal(err)
		}
		if err := applier.Apply(ctx, author, change); err != nil {
			t.Fatal(err)
		}
	}
	// An older sign-in elsewhere (history replayed) and this poste's own
	// claim coming back end nothing.
	apply(other, relaysync.SessionClaim{Account: account, Username: "kim.paie", At: claim.At - 60_000})
	self := relaysync.Member{Kid: selfKid, Role: relaysync.RoleOwner, Sites: "*"}
	apply(self, relaysync.SessionClaim{Account: account, Username: "kim.paie", At: claim.At + 60_000})
	if !app.sessionStillOpen() {
		t.Fatal("session ended by an older or own claim")
	}
	// Another group account, the same username as another poste's local
	// account, or a claim without account: unaffected.
	apply(other, relaysync.SessionClaim{Account: store.GroupAccountKey(selfKid, "someone.else"), Username: "someone.else", At: claim.At + 60_000})
	apply(other, relaysync.SessionClaim{Account: store.GroupAccountKey("kid-b", "kim.paie"), Username: "kim.paie", At: claim.At + 60_000})
	apply(other, relaysync.SessionClaim{Username: "kim.paie", At: claim.At + 60_000})
	if !app.sessionStillOpen() {
		t.Fatal("session ended by another account")
	}
	if sessions, _ := app.store.ListRememberedSessions(ctx, time.Now()); len(sessions) != 2 {
		t.Fatalf("remembered sessions revoked by another account's claim: %+v", sessions)
	}
	// The same group account on poste B, later: this session ends, with the reason.
	apply(other, relaysync.SessionClaim{Account: account, Username: "kim.paie", At: claim.At + 60_000})
	if app.sessionStillOpen() {
		t.Fatal("session still open after a newer sign-in elsewhere")
	}
	state, err := app.GetAuthState()
	if err != nil || state.Authenticated || state.SessionEnded != SessionEndedOtherPoste {
		t.Fatalf("auth state %+v %v", state, err)
	}
	sessions, err := app.store.ListRememberedSessions(ctx, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 || sessions[0].UserID != adminID {
		t.Fatalf("remembered sessions after the claim: %+v (only the admin's must remain)", sessions)
	}
	// Signing in again clears the reason, and is stamped past the claim seen
	// (this poste's clock may be behind B's).
	app.groupSession.lastClaim = nil
	if state, err := app.Login("kim.paie", "phrase secrète robuste"); err != nil || state.SessionEnded != "" {
		t.Fatalf("login %+v %v", state, err)
	}
	claims = queuedClaims(t, app, room)
	if last := claims[len(claims)-1]; last.At <= claim.At+60_000 {
		t.Fatalf("sign-in after a newer claim stamped %d, not past %d", last.At, claim.At+60_000)
	}
}

// Two postes each with their own local "admin.paie": signing in on one never
// ends the other's session, and no claim is sent.
func TestRelayLocalAccountsOfTheSameNameNeverKick(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, roomA := ownerTestApp(t)
	b, roomB := ownerTestApp(t)
	for _, app := range []*App{a, b} {
		app.dbAppDir = t.TempDir()
		if _, err := app.Login("admin.paie", "phrase secrète robuste"); err != nil {
			t.Fatal(err)
		}
	}
	if len(queuedClaims(t, a, roomA))+len(queuedClaims(t, b, roomB)) != 0 {
		t.Fatal("a local account claimed a session")
	}
	kb := b.relayEngine().Status(ctx).Kid
	memberB := relaysync.Member{Kid: kb, Role: relaysync.RoleOwner, Kind: relaysync.InstallMain, Sites: "*"}
	later := time.Now().Add(time.Minute).UnixMilli()
	for _, claim := range []relaysync.SessionClaim{
		{Username: "admin.paie", At: later},
		{Account: store.GroupAccountKey(kb, "admin.paie"), Username: "admin.paie", At: later},
	} {
		if err := a.relaySessionClaimed(ctx, claim, memberB); err != nil {
			t.Fatal(err)
		}
	}
	if !a.sessionStillOpen() || !b.sessionStillOpen() {
		t.Fatalf("local admin kicked: A %v B %v", a.sessionStillOpen(), b.sessionStillOpen())
	}
}

// Two postes sign the same group account in at nearly the same time: exactly
// one session survives, whatever the order the claims arrive in.
func TestRelaySimultaneousSignInsKeepOneSession(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, _ := ownerTestApp(t)
	b, _ := ownerTestApp(t)
	ka, kb := a.relayEngine().Status(ctx).Kid, b.relayEngine().Status(ctx).Kid
	if _, err := a.CreateUser(auth.CreateInput{Username: "kim.paie", DisplayName: "Kim", Password: "phrase secrète robuste", Role: "admin"}); err != nil {
		t.Fatal(err)
	}
	account := makeGroupAccount(t, a, ka, "kim.paie", "")
	if got := makeGroupAccount(t, b, ka, "kim.paie", "phrase secrète robuste"); got != account {
		t.Fatalf("group accounts differ: %s %s", got, account)
	}
	for _, app := range []*App{a, b} {
		app.dbAppDir = t.TempDir()
		if _, err := app.Login("kim.paie", "phrase secrète robuste"); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Now().UnixMilli()
	a.groupSession.at, b.groupSession.at = at, at // same millisecond: rank then kid decide
	memberA := relaysync.Member{Kid: ka, Role: relaysync.RoleOwner, Sites: "*"}
	memberB := relaysync.Member{Kid: kb, Role: relaysync.RoleOwner, Sites: "*"}
	claim := relaysync.SessionClaim{Account: account, Username: "kim.paie", At: at}
	if err := a.relaySessionClaimed(ctx, claim, memberB); err != nil {
		t.Fatal(err)
	}
	if err := b.relaySessionClaimed(ctx, claim, memberA); err != nil {
		t.Fatal(err)
	}
	if a.sessionStillOpen() == b.sessionStillOpen() {
		t.Fatalf("sessions open: A %v, B %v (exactly one must survive)", a.sessionStillOpen(), b.sessionStillOpen())
	}
}

// A claim racing a sign-in on the same poste never ends the session opened
// after it was judged (run with -race).
func TestRelaySessionClaimRacingALogin(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	app, _ := ownerTestApp(t)
	app.dbAppDir = t.TempDir()
	selfKid := app.relayEngine().Status(ctx).Kid
	if _, err := app.CreateUser(auth.CreateInput{Username: "kim.paie", DisplayName: "Kim", Password: "phrase secrète robuste", Role: "admin"}); err != nil {
		t.Fatal(err)
	}
	account := makeGroupAccount(t, app, selfKid, "kim.paie", "")
	other := relaysync.Member{Kid: "kid-b", Label: "Agence B", Role: relaysync.RoleAdmin, Kind: relaysync.InstallClone, Sites: "*"}
	for round := 0; round < 20; round++ {
		if _, err := app.Login("kim.paie", "phrase secrète robuste"); err != nil {
			t.Fatal(err)
		}
		claimAt := time.Now().UnixMilli() + 1
		done := make(chan error, 1)
		go func() {
			done <- app.relaySessionClaimed(ctx, relaysync.SessionClaim{Account: account, Username: "kim.paie", At: claimAt}, other)
		}()
		// The admin (a local account) signs in on this poste meanwhile.
		state, err := app.Login("admin.paie", "phrase secrète robuste")
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if err != nil || !state.Authenticated {
			t.Fatalf("login %+v %v", state, err)
		}
		if user, err := app.currentUser(); err != nil || user.Username != "admin.paie" {
			t.Fatalf("round %d: the admin's new session was ended by kim's claim: %+v %v", round, user, err)
		}
	}
}
