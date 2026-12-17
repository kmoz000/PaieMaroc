package relaysync

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/talents"
)

func talentChange(t *testing.T, kind, site string, data any) Change {
	t.Helper()
	change, err := NewChange(kind, site, data)
	if err != nil {
		t.Fatal(err)
	}
	return change
}

// Talents and onboarding cross the chain between two real databases.
func TestTalentRoundTripThroughRelay(t *testing.T) {
	ctx := context.Background()
	relay := newFakeRelay(t)
	ownerDB, twinDB := openStore(t), openStore(t)
	options := func(db *store.Store) Options {
		return Options{Protocol: 1, ConfigPath: ConfigPath(t.TempDir()), State: StoreState{db}, Applier: StoreApplier{Target: db, Journal: db}}
	}
	var enqueued []string
	ownerOptions := options(ownerDB)
	ownerOptions.Enqueued = func(_ context.Context, author Member, changes []Change) {
		for _, change := range changes {
			enqueued = append(enqueued, author.Label+":"+change.Kind)
		}
	}
	owner, err := CreateGroup(ctx, ownerOptions, relay.server.URL, "Société", "Siège")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := owner.IssueToken(ctx, "", RoleAdmin, nil, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	twin, err := JoinGroup(ctx, options(twinDB), token, "Jumeau")
	if err != nil {
		t.Fatal(err)
	}
	sync := func() {
		t.Helper()
		if err := owner.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if err := twin.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if status := twin.Status(ctx); status.Skipped != 0 || status.LastError != "" {
			t.Fatalf("twin apply errors: %+v", status)
		}
	}
	sync()

	saved, err := ownerDB.SaveTalent(ctx, talents.Talent{Kind: talents.KindStagiaire, FirstName: "Salma", LastName: "Amrani", CIN: "AB123456", SiteID: "SITE-01"})
	if err != nil {
		t.Fatal(err)
	}
	onboarding, err := ownerDB.SaveTalentOnboarding(ctx, talents.NewOnboarding(saved))
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.Enqueue(ctx,
		talentChange(t, KindTalentSave, saved.SiteID, saved),
		talentChange(t, KindTalentOnboardingSave, saved.SiteID, onboarding)); err != nil {
		t.Fatal(err)
	}
	sync()
	if strings.Join(enqueued, ",") != "Siège:talent.save,Siège:talent_onboarding.save" {
		t.Fatalf("enqueue callback: %v", enqueued)
	}
	got, err := twinDB.GetTalent(ctx, saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.FirstName != "Salma" || got.Kind != talents.KindStagiaire || got.UpdatedAt != saved.UpdatedAt || got.PersonUID != saved.PersonUID {
		t.Fatalf("twin talent %+v, owner %+v", got, saved)
	}
	if o, err := twinDB.GetTalentOnboarding(ctx, saved.ID); err != nil || len(o.Steps) != len(onboarding.Steps) {
		t.Fatalf("twin onboarding %+v %v", o, err)
	}

	// The conversion reaches the twin.
	converted, err := ownerDB.MarkTalentConverted(ctx, saved.ID, "EMP-0042")
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.Enqueue(ctx, talentChange(t, KindTalentSave, converted.SiteID, converted)); err != nil {
		t.Fatal(err)
	}
	sync()
	if got, _ := twinDB.GetTalent(ctx, saved.ID); got.Status != talents.StatusConverted || got.ConvertedEmployeeID != "EMP-0042" {
		t.Fatalf("conversion not synced: %+v", got)
	}

	// The twin logged the remote changes with their chain seq and author.
	entries, err := twinDB.ListChangeLogEntries(ctx, store.ChangeLogFilter{Kind: "talent"})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("twin change log: %+v", entries)
	}
	for _, entry := range entries {
		if entry.Origin != store.ChangeLogRemote || entry.Seq == 0 || entry.AuthorLabel != "Siège" || entry.EntityID != saved.ID || entry.Site != "SITE-01" {
			t.Fatalf("entry %+v", entry)
		}
		if strings.Contains(entry.Summary, "AB123456") || strings.Contains(entry.Summary, "Salma") {
			t.Fatalf("sensitive data in %+v", entry)
		}
	}
}

func talentApplier(db *store.Store, self string) StoreApplier {
	return StoreApplier{
		Target: db, Journal: db,
		Self:       func() string { return self },
		SelfMember: func() Member { return Member{Kid: self, Role: RoleAdmin, Kind: InstallClone} },
	}
}

var (
	mainAuthor   = Member{Kid: "kid-main", Label: "Siège", Role: RoleOwner, Sites: "*", Kind: InstallMain}
	cloneAuthor  = Member{Kid: "kid-clone-b", Label: "Clone B", Role: RoleAdmin, Sites: "*", Kind: InstallClone}
	cloneAuthor2 = Member{Kid: "kid-clone-a", Label: "Clone A", Role: RoleAdmin, Sites: "*", Kind: InstallClone}
	branchAuthor = Member{Kid: "kid-branch", Label: "Agadir", Role: RoleAdmin, Sites: "SITE-02", Kind: InstallBranch}
)

func remoteTalent(id, first, at string) talents.Talent {
	return talents.Talent{ID: id, Kind: talents.KindTalent, Status: talents.StatusActive, FirstName: first, LastName: "Amrani",
		SiteID: "SITE-01", PersonUID: "uid-" + id, UpdatedAt: at}
}

// Last-writer-wins on the origin UTC time; rank then kid on an exact tie.
func TestTalentApplyLastWriterWins(t *testing.T) {
	ctx := context.Background()
	db := openStore(t)
	applier := talentApplier(db, "kid-self")
	apply := func(author Member, talent talents.Talent) {
		t.Helper()
		if err := applier.Apply(ctx, author, talentChange(t, KindTalentSave, talent.SiteID, talent)); err != nil {
			t.Fatal(err)
		}
	}
	first := func() string {
		t.Helper()
		got, err := db.GetTalent(ctx, "T-1")
		if err != nil {
			t.Fatal(err)
		}
		return got.FirstName
	}
	apply(cloneAuthor, remoteTalent("T-1", "Newer", "2026-12-10 10:00:05"))
	apply(mainAuthor, remoteTalent("T-1", "Older", "2026-12-10 10:00:04"))
	if got := first(); got != "Newer" {
		t.Fatalf("older write applied: %s", got)
	}
	// RFC3339 with an offset is compared in UTC: 11:00:06+01:00 = 10:00:06Z.
	apply(cloneAuthor, remoteTalent("T-1", "Offset", "2026-12-10T11:00:06+01:00"))
	if got := first(); got != "Offset" {
		t.Fatalf("newer offset write not applied: %s", got)
	}
	// Tie: a branch (rank 2) loses to the stored clone write (rank 1)...
	apply(branchAuthor2(), remoteTalent("T-1", "Branch", "2026-12-10 10:00:06"))
	if got := first(); got != "Offset" {
		t.Fatalf("lower-rank tie applied: %s", got)
	}
	// ...a clone with a smaller kid wins over clone B...
	apply(cloneAuthor2, remoteTalent("T-1", "CloneA", "2026-12-10 10:00:06"))
	if got := first(); got != "CloneA" {
		t.Fatalf("smaller kid tie not applied: %s", got)
	}
	// ...and clone B no longer wins the same tie.
	apply(cloneAuthor, remoteTalent("T-1", "CloneB", "2026-12-10 10:00:06"))
	if got := first(); got != "CloneA" {
		t.Fatalf("larger kid tie applied: %s", got)
	}
	// The main site wins any tie.
	apply(mainAuthor, remoteTalent("T-1", "Main", "2026-12-10 10:00:06"))
	if got := first(); got != "Main" {
		t.Fatalf("main tie not applied: %s", got)
	}
	// The origin timestamp is stored as is (never re-stamped).
	if stored, err := db.GetTalent(ctx, "T-1"); err != nil || stored.UpdatedAt != "2026-12-10 10:00:06" {
		t.Fatalf("origin timestamp not kept: %+v %v", stored, err)
	}

	// Onboarding: same rule.
	applyOnboarding := func(author Member, notes, at string) {
		t.Helper()
		o := talents.Onboarding{TalentID: "T-1", Notes: notes, UpdatedAt: at}
		if err := applier.Apply(ctx, author, talentChange(t, KindTalentOnboardingSave, "SITE-01", o)); err != nil {
			t.Fatal(err)
		}
	}
	applyOnboarding(cloneAuthor, "v2", "2026-12-10 10:00:09")
	applyOnboarding(mainAuthor, "v1", "2026-12-10 10:00:08")
	if o, err := db.GetTalentOnboarding(ctx, "T-1"); err != nil || o.Notes != "v2" {
		t.Fatalf("onboarding LWW: %+v %v", o, err)
	}
	// An older onboarding delete keeps the newer checklist; a newer one removes it.
	del := func(kind, at string) {
		t.Helper()
		if err := applier.Apply(ctx, mainAuthor, talentChange(t, kind, "SITE-01", TalentDelete{ID: "T-1", At: at})); err != nil {
			t.Fatal(err)
		}
	}
	del(KindTalentOnboardingDelete, "2026-12-10 10:00:07")
	if _, err := db.GetTalentOnboarding(ctx, "T-1"); err != nil {
		t.Fatalf("older onboarding delete applied: %v", err)
	}
	applyOnboarding(cloneAuthor, "v3", "2026-12-10 10:00:10")
	// An older talent delete keeps the talent (and its checklist).
	del(KindTalentDelete, "2026-12-10 10:00:01")
	if _, err := db.GetTalent(ctx, "T-1"); err != nil {
		t.Fatalf("older talent delete applied: %v", err)
	}
	// A newer talent delete removes the talent and its checklist.
	del(KindTalentDelete, "2026-12-10 10:00:20")
	if _, err := db.GetTalent(ctx, "T-1"); err == nil {
		t.Fatal("newer talent delete not applied")
	}
	if _, err := db.GetTalentOnboarding(ctx, "T-1"); !errors.Is(err, store.ErrOnboardingNotFound) {
		t.Fatalf("onboarding kept after talent delete: %v", err)
	}
}

func branchAuthor2() Member {
	m := branchAuthor
	m.Sites = "*" // a tie test needs the site covered; the rank is what matters
	return m
}

// The conversion is a sticky latch, in both arrival orders, and a converted
// talent is never deleted.
func TestTalentApplyConvertedIsSticky(t *testing.T) {
	ctx := context.Background()
	db := openStore(t)
	applier := talentApplier(db, "kid-self")
	apply := func(talent talents.Talent) {
		t.Helper()
		if err := applier.Apply(ctx, cloneAuthor, talentChange(t, KindTalentSave, talent.SiteID, talent)); err != nil {
			t.Fatal(err)
		}
	}
	converted := func(id, first, at string) talents.Talent {
		talent := remoteTalent(id, first, at)
		talent.Status, talent.ConvertedEmployeeID = talents.StatusConverted, "EMP-0007"
		return talent
	}
	check := func(id, first string) {
		t.Helper()
		got, err := db.GetTalent(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != talents.StatusConverted || got.ConvertedEmployeeID != "EMP-0007" || got.FirstName != first {
			t.Fatalf("%s: %+v", id, got)
		}
	}
	// Converted first, then a newer non-converted edit: fields update, the
	// conversion stays.
	apply(converted("T-A", "Conv", "2026-12-10 09:00:00"))
	apply(remoteTalent("T-A", "Edited", "2026-12-10 09:30:00"))
	check("T-A", "Edited")
	// A newer non-converted edit first, then the older conversion: the edit's
	// fields stay, the conversion latches anyway.
	apply(remoteTalent("T-B", "Edited", "2026-12-10 09:30:00"))
	apply(converted("T-B", "Conv", "2026-12-10 09:00:00"))
	check("T-B", "Edited")
	// A locally converted talent ignores a remote non-converted write.
	if _, err := db.SaveTalent(ctx, talents.Talent{ID: "T-C", FirstName: "Local", LastName: "X", SiteID: "SITE-01"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.MarkTalentConverted(ctx, "T-C", "EMP-0007"); err != nil {
		t.Fatal(err)
	}
	apply(remoteTalent("T-C", "Remote", "2099-01-01 00:00:00"))
	check("T-C", "Remote")
	// A converted talent survives a newer delete.
	if err := applier.Apply(ctx, mainAuthor, talentChange(t, KindTalentDelete, "SITE-01", TalentDelete{ID: "T-A", At: "2099-01-01 00:00:00"})); err != nil {
		t.Fatal(err)
	}
	check("T-A", "Edited")
}

// Site scoping: a branch cannot write a talent of another site, nor move one
// out of a site it does not cover.
func TestTalentApplySiteScope(t *testing.T) {
	ctx := context.Background()
	db := openStore(t)
	applier := talentApplier(db, "kid-self")
	err := applier.Apply(ctx, branchAuthor, talentChange(t, KindTalentSave, "SITE-01", remoteTalent("T-S", "X", "2026-12-10 09:00:00")))
	if !errors.Is(err, errOutsideSites) {
		t.Fatalf("outside site accepted: %v", err)
	}
	if err := applier.Apply(ctx, mainAuthor, talentChange(t, KindTalentSave, "SITE-01", remoteTalent("T-S", "X", "2026-12-10 09:00:00"))); err != nil {
		t.Fatal(err)
	}
	moved := remoteTalent("T-S", "Moved", "2026-12-10 09:10:00")
	moved.SiteID = "SITE-02"
	err = applier.Apply(ctx, branchAuthor, talentChange(t, KindTalentSave, "SITE-02", moved))
	if !errors.Is(err, errOutsideSites) {
		t.Fatalf("move out of an uncovered site accepted: %v", err)
	}
	if got, _ := db.GetTalent(ctx, "T-S"); got.SiteID != "SITE-01" || got.FirstName != "X" {
		t.Fatalf("talent changed: %+v", got)
	}
	// A refused change is not logged.
	if entries, _ := db.ListChangeLogEntries(ctx, store.ChangeLogFilter{Author: "Agadir"}); len(entries) != 0 {
		t.Fatalf("refused change logged: %+v", entries)
	}
}

// The change log records metadata only: the seq and time of the event, the
// author, the kind, the entity id and a summary — never salary, CIN or RIB —
// and skips this instance's own events.
func TestChangeLogAtApplyHasNoSensitiveData(t *testing.T) {
	ctx := context.Background()
	db := openStore(t)
	applier := talentApplier(db, "kid-self")
	employee := payroll.Employee{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "ZX987654", CNSS: "123456784",
		RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 777_777, SiteID: "SITE-01"}
	eventCtx := withEventMeta(ctx, Event{Seq: 41, TS: 1765360800000}) // 2025-12-10T10:00:00Z
	if err := applier.Apply(eventCtx, mainAuthor, talentChange(t, KindEmployeeSave, "SITE-01", employee)); err != nil {
		t.Fatal(err)
	}
	talent := remoteTalent("T-Z", "Nadia", "2026-12-10 09:00:00")
	talent.CIN, talent.Notes = "ZX987654", "salaire 777777 RIB 011780000012345678901296"
	if err := applier.Apply(eventCtx, mainAuthor, talentChange(t, KindTalentSave, "SITE-01", talent)); err != nil {
		t.Fatal(err)
	}
	// Own event (author == Self): not logged by the applier.
	self := cloneAuthor
	self.Kid = "kid-self"
	if err := applier.Apply(eventCtx, self, talentChange(t, KindTalentSave, "SITE-01", remoteTalent("T-Y", "Own", "2026-12-10 09:00:00"))); err != nil {
		t.Fatal(err)
	}
	entries, err := db.ListChangeLogEntries(ctx, store.ChangeLogFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries: %+v", entries)
	}
	for _, entry := range entries {
		raw, _ := json.Marshal(entry)
		for _, secret := range []string{"ZX987654", "011780000012345678901296", "777777", "7777", "Nadia", "Idrissi", "123456784"} {
			if strings.Contains(string(raw), secret) {
				t.Fatalf("sensitive %q in change log row %s", secret, raw)
			}
		}
		if entry.Seq != 41 || entry.At != "2025-12-10T10:00:00Z" || entry.AuthorKid != "kid-main" || entry.Origin != store.ChangeLogRemote {
			t.Fatalf("entry %+v", entry)
		}
	}
	if entries[0].Kind != KindTalentSave || entries[0].EntityID != "T-Z" || entries[1].Kind != KindEmployeeSave || entries[1].EntityID != "EMP-0001" {
		t.Fatalf("kinds/ids: %+v", entries)
	}
}

// DescribeChange never echoes a data field other than identifiers.
func TestDescribeChangeOnlyIdentifiers(t *testing.T) {
	secret := "SECRET-ZX987654"
	for kind := range kindScope {
		data := map[string]any{"id": "ID-1", "cin": secret, "rib": secret, "grossCentimes": secret, "firstName": secret,
			"notes": secret, "name": secret, "employee": map[string]any{"id": "EMP-1", "cin": secret}}
		raw, _ := json.Marshal(data)
		entityID, summary := DescribeChange(Change{Kind: kind, Site: "SITE-01", Data: raw})
		if strings.Contains(entityID+summary, secret) {
			t.Fatalf("%s leaks data: %q %q", kind, entityID, summary)
		}
		if summary == "" {
			t.Fatalf("%s has no summary", kind)
		}
	}
}
