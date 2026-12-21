package relaysync

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math/rand"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// A poste of a field-merge test: its own database, its member identity.
type mergePoste struct {
	db     *store.Store
	member Member
}

func newMergePoste(t *testing.T, kid, kind string) mergePoste {
	return mergePoste{db: openStore(t), member: Member{Kid: kid, Label: kid, Role: RoleAdmin, Sites: "*", Kind: kind}}
}

// wire round-trips a change through its JSON form (what the relay carries).
func wire(t *testing.T, change Change) Change {
	t.Helper()
	raw, err := json.Marshal(change)
	if err != nil {
		t.Fatal(err)
	}
	var out Change
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// emit stamps local changes as Engine.Enqueue does, at the poste's clock now.
func (poste mergePoste) emit(t *testing.T, now int64, changes ...Change) []Change {
	t.Helper()
	if err := stampLocal(context.Background(), StoreState{poste.db}, poste.member, now, changes); err != nil {
		t.Fatal(err)
	}
	out := make([]Change, len(changes))
	for i, change := range changes {
		out[i] = wire(t, change)
	}
	return out
}

func (poste mergePoste) saveEmployee(t *testing.T, now int64, employee payroll.Employee) Change {
	t.Helper()
	if err := poste.db.Upsert(context.Background(), employee); err != nil {
		t.Fatal(err)
	}
	saved, err := poste.db.GetEmployee(context.Background(), employee.ID)
	if err != nil {
		t.Fatal(err)
	}
	change, err := NewChange(KindEmployeeSave, saved.SiteID, saved)
	if err != nil {
		t.Fatal(err)
	}
	return poste.emit(t, now, change)[0]
}

func (poste mergePoste) receive(t *testing.T, author Member, changes ...Change) {
	t.Helper()
	applier := StoreApplier{Target: poste.db, Blobs: NewBlobReassembler(), Self: func() string { return poste.member.Kid }}
	for _, change := range changes {
		if err := applier.Apply(context.Background(), author, change); err != nil {
			t.Fatalf("%s on %s: %v", change.Kind, poste.member.Kid, err)
		}
	}
}

func (poste mergePoste) employee(t *testing.T, id string) (payroll.Employee, bool) {
	t.Helper()
	employee, err := poste.db.GetEmployee(context.Background(), id)
	return employee, err == nil
}

func baseEmployee() payroll.Employee {
	return payroll.Employee{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", DaysWorked: 26,
		GrossCentimes: 800_000, SiteID: "SITE-01", HireDate: "2024-01-01", JobTitle: "Agent"}
}

const t0 = int64(1_800_000_000_000) // a fixed UTC origin (Unix ms)

// Two postes edit different fields of one employee offline; the older edit
// arrives last. Both edits survive everywhere, in every delivery order.
func TestFieldMergeKeepsOfflineEditsOfDifferentFields(t *testing.T) {
	a, b, c := newMergePoste(t, "kid-a", InstallMain), newMergePoste(t, "kid-b", InstallClone), newMergePoste(t, "kid-c", InstallBranch)
	create := a.saveEmployee(t, t0, baseEmployee())
	b.receive(t, a.member, create)
	c.receive(t, a.member, create)

	// A (offline) changes the job title at t0+1000; B changes the pay at t0+5000.
	onA, _ := a.employee(t, "EMP-0001")
	onA.JobTitle = "Chef d'équipe"
	older := a.saveEmployee(t, t0+1000, onA)
	onB, _ := b.employee(t, "EMP-0001")
	onB.GrossCentimes = 950_000
	newer := b.saveEmployee(t, t0+5000, onB)
	if len(older.Fields) != 1 || older.Fields["jobTitle"] == 0 || len(newer.Fields) != 1 || newer.Fields["grossCentimes"] == 0 {
		t.Fatalf("changed fields: older %v newer %v", older.Fields, newer.Fields)
	}

	b.receive(t, a.member, older) // older, arriving after B's own newer save
	a.receive(t, b.member, newer)
	c.receive(t, b.member, newer)
	c.receive(t, a.member, older)
	for _, poste := range []mergePoste{a, b, c} {
		got, _ := poste.employee(t, "EMP-0001")
		if got.JobTitle != "Chef d'équipe" || got.GrossCentimes != 950_000 || got.LastName != "Idrissi" {
			t.Fatalf("%s: %q %d %q (both edits must survive)", poste.member.Kid, got.JobTitle, got.GrossCentimes, got.LastName)
		}
	}

	// Same field on both sides: the newer one wins, whatever the order.
	onA, _ = a.employee(t, "EMP-0001")
	onA.JobTitle = "Ancien titre (hors ligne)"
	stale := a.saveEmployee(t, t0+6000, onA)
	onB, _ = b.employee(t, "EMP-0001")
	onB.JobTitle = "Titre récent"
	fresh := b.saveEmployee(t, t0+9000, onB)
	b.receive(t, a.member, stale)
	a.receive(t, b.member, fresh)
	c.receive(t, b.member, fresh)
	c.receive(t, a.member, stale)
	for _, poste := range []mergePoste{a, b, c} {
		if got, _ := poste.employee(t, "EMP-0001"); got.JobTitle != "Titre récent" || got.GrossCentimes != 950_000 {
			t.Fatalf("%s: %q %d", poste.member.Kid, got.JobTitle, got.GrossCentimes)
		}
	}
}

// The same set of changes delivered in every order, some twice, leaves every
// replica in the same state (the merge does not depend on luck).
func TestFieldMergeConvergesInEveryOrder(t *testing.T) {
	a, b := newMergePoste(t, "kid-a", InstallMain), newMergePoste(t, "kid-b", InstallClone)
	create := a.saveEmployee(t, t0, baseEmployee())
	b.receive(t, a.member, create)
	edit := func(poste mergePoste, at int64, change func(*payroll.Employee)) Change {
		employee, _ := poste.employee(t, "EMP-0001")
		change(&employee)
		return poste.saveEmployee(t, at, employee)
	}
	type sent struct {
		author Member
		change Change
	}
	changes := []sent{
		{a.member, edit(a, t0+100, func(e *payroll.Employee) { e.JobTitle = "A1" })},
		{b.member, edit(b, t0+200, func(e *payroll.Employee) { e.GrossCentimes = 700_000 })},
		{a.member, edit(a, t0+300, func(e *payroll.Employee) { e.LastName = "Alaoui"; e.JobTitle = "A2" })},
		{b.member, edit(b, t0+250, func(e *payroll.Employee) { e.JobTitle = "B1" })},
	}
	var want string
	permutations := [][]int{{0, 1, 2, 3}, {3, 2, 1, 0}, {1, 3, 0, 2}, {2, 0, 3, 1, 2, 0}, {3, 3, 1, 0, 2, 1}}
	for i, order := range permutations {
		replica := newMergePoste(t, fmt.Sprintf("kid-r%d", i), InstallBranch)
		replica.receive(t, a.member, create)
		for _, index := range order {
			replica.receive(t, changes[index].author, changes[index].change)
		}
		got, _ := replica.employee(t, "EMP-0001")
		state := fmt.Sprintf("%s|%s|%d", got.LastName, got.JobTitle, got.GrossCentimes)
		if want == "" {
			want = state
		}
		if state != want {
			t.Fatalf("order %v: %s, want %s", order, state, want)
		}
	}
	if want != "Alaoui|A2|700000" {
		t.Fatalf("merged state %s", want)
	}
}

// A delete beats older field edits; an edit made after the delete brings
// the record back (as a newer whole save did before field merge), and an
// older edit arriving after the delete does not.
func TestFieldMergeDeleteAndResurrection(t *testing.T) {
	a, b := newMergePoste(t, "kid-a", InstallMain), newMergePoste(t, "kid-b", InstallClone)
	create := a.saveEmployee(t, t0, baseEmployee())
	b.receive(t, a.member, create)
	onB, _ := b.employee(t, "EMP-0001")
	onB.JobTitle = "Édité avant la suppression"
	olderEdit := b.saveEmployee(t, t0+1000, onB)

	if err := a.db.Delete(context.Background(), "EMP-0001"); err != nil {
		t.Fatal(err)
	}
	del, _ := NewChange(KindEmployeeDelete, "SITE-01", EmployeeDelete{ID: "EMP-0001"})
	deleted := a.emit(t, t0+2000, del)[0]
	b.receive(t, a.member, deleted)
	a.receive(t, b.member, olderEdit) // older than the delete: stays deleted
	for _, poste := range []mergePoste{a, b} {
		if _, found := poste.employee(t, "EMP-0001"); found {
			t.Fatalf("%s: deleted employee back from an older edit", poste.member.Kid)
		}
	}
	// A legacy (whole-record, no Fields) save older than the delete: dropped.
	legacy, _ := NewChange(KindEmployeeSave, "SITE-01", baseEmployee())
	legacy.At = t0 + 1500
	a.receive(t, b.member, wire(t, legacy))
	if _, found := a.employee(t, "EMP-0001"); found {
		t.Fatal("older whole save brought the deleted employee back")
	}
	// An edit made after the delete (B had not received it yet) resurrects.
	newerEdit := legacy
	newerEdit.At = t0 + 3000
	newerEdit.Data, _ = json.Marshal(func() payroll.Employee { e := baseEmployee(); e.JobTitle = "Recréé"; return e }())
	a.receive(t, b.member, wire(t, newerEdit))
	if got, found := a.employee(t, "EMP-0001"); !found || got.JobTitle != "Recréé" {
		t.Fatalf("newer save after the delete: %+v %v", got, found)
	}
	// A delete older than a field edit already here is dropped.
	if err := b.db.Upsert(context.Background(), baseEmployee()); err != nil {
		t.Fatal(err)
	}
	b.receive(t, a.member, wire(t, newerEdit))
	staleDelete := deleted
	staleDelete.At = t0 + 2500
	b.receive(t, a.member, staleDelete)
	if _, found := b.employee(t, "EMP-0001"); !found {
		t.Fatal("a delete older than the last edit removed the employee")
	}
}

// A change without Fields (older client) is whole-record last writer wins.
func TestFieldMergeLegacyWholeRecord(t *testing.T) {
	a, b := newMergePoste(t, "kid-a", InstallMain), newMergePoste(t, "kid-b", InstallClone)
	create := a.saveEmployee(t, t0, baseEmployee())
	b.receive(t, a.member, create)
	onB, _ := b.employee(t, "EMP-0001")
	onB.JobTitle = "B récent"
	b.saveEmployee(t, t0+5000, onB)
	old := baseEmployee()
	old.JobTitle, old.GrossCentimes = "Ancien client", 123_400
	legacy, _ := NewChange(KindEmployeeSave, "SITE-01", old)
	legacy.At = t0 + 4000
	b.receive(t, a.member, wire(t, legacy))
	got, _ := b.employee(t, "EMP-0001")
	if got.JobTitle != "B récent" || got.GrossCentimes != 123_400 {
		t.Fatalf("legacy older whole save: %q %d (title newer here kept, pay taken)", got.JobTitle, got.GrossCentimes)
	}
	legacy.At = t0 + 6000
	b.receive(t, a.member, wire(t, legacy))
	if got, _ := b.employee(t, "EMP-0001"); got.JobTitle != "Ancien client" {
		t.Fatalf("legacy newer whole save not applied: %q", got.JobTitle)
	}
	// Without a time (event time unknown) nothing is compared: applied as is.
	plain, _ := NewChange(KindEmployeeSave, "SITE-01", baseEmployee())
	b.receive(t, a.member, wire(t, plain))
	if got, _ := b.employee(t, "EMP-0001"); got.JobTitle != "Agent" {
		t.Fatalf("untimed save: %q", got.JobTitle)
	}
}

// A save that changes nothing carries "fields":{} and overwrites nothing.
func TestFieldMergeNoChangeSaveOverwritesNothing(t *testing.T) {
	a, b := newMergePoste(t, "kid-a", InstallMain), newMergePoste(t, "kid-b", InstallClone)
	create := a.saveEmployee(t, t0, baseEmployee())
	b.receive(t, a.member, create)
	onA, _ := a.employee(t, "EMP-0001")
	resave := a.saveEmployee(t, t0+9000, onA)
	raw, _ := json.Marshal(resave)
	if !strings.Contains(string(raw), `"fields":{}`) {
		t.Fatalf("no-change save on the wire: %s", raw)
	}
	onB, _ := b.employee(t, "EMP-0001")
	onB.JobTitle = "B plus ancien que la ré-sauvegarde"
	b.saveEmployee(t, t0+1000, onB)
	b.receive(t, a.member, resave)
	if got, _ := b.employee(t, "EMP-0001"); got.JobTitle != "B plus ancien que la ré-sauvegarde" {
		t.Fatalf("no-change save overwrote %q", got.JobTitle)
	}
	// A poste without the record takes it whole.
	c := newMergePoste(t, "kid-c", InstallBranch)
	c.receive(t, a.member, resave)
	if got, found := c.employee(t, "EMP-0001"); !found || got.LastName != "Idrissi" {
		t.Fatal("no-change save did not create the record where it is missing")
	}
}

// Clock skew: a poste 10 minutes behind edits a field after receiving a
// newer edit of it; its edit is stamped past what it saw and wins
// everywhere. A poste 10 minutes ahead wins until someone edits after it.
func TestFieldMergeClockSkew(t *testing.T) {
	a, b := newMergePoste(t, "kid-a", InstallMain), newMergePoste(t, "kid-b", InstallClone)
	const tenMinutes = 10 * 60 * 1000
	create := a.saveEmployee(t, t0, baseEmployee())
	b.receive(t, a.member, create)
	onA, _ := a.employee(t, "EMP-0001")
	onA.JobTitle = "A à l'heure"
	fromA := a.saveEmployee(t, t0+60_000, onA)
	b.receive(t, a.member, fromA)
	onB, _ := b.employee(t, "EMP-0001")
	onB.JobTitle = "B en retard de 10 min, mais après"
	fromB := b.saveEmployee(t, t0+60_000+1000-tenMinutes, onB) // B's clock is 10 min behind
	if fromB.Fields["jobTitle"] <= fromA.Fields["jobTitle"] || fromB.At <= fromA.At {
		t.Fatalf("B's later edit stamped %d, not past A's %d", fromB.Fields["jobTitle"], fromA.Fields["jobTitle"])
	}
	a.receive(t, b.member, fromB)
	if got, _ := a.employee(t, "EMP-0001"); got.JobTitle != onB.JobTitle {
		t.Fatalf("B's later edit lost on A: %q", got.JobTitle)
	}
	// A poste 10 minutes ahead (concurrent, unseen edits): its stamp wins.
	onA, _ = a.employee(t, "EMP-0001")
	onA.LastName = "Avance"
	ahead := a.saveEmployee(t, t0+120_000+tenMinutes, onA)
	onB, _ = b.employee(t, "EMP-0001")
	onB.LastName = "Concurrent"
	behind := b.saveEmployee(t, t0+120_000+5000, onB)
	a.receive(t, b.member, behind)
	b.receive(t, a.member, ahead)
	gotA, _ := a.employee(t, "EMP-0001")
	gotB, _ := b.employee(t, "EMP-0001")
	if gotA.LastName != "Avance" || gotB.LastName != "Avance" {
		t.Fatalf("skewed concurrent edits diverge: A %q B %q", gotA.LastName, gotB.LastName)
	}
}

// Settings, sites, site identities, the letterhead (cut into blob chunks),
// month employees and leaves are merged field by field too.
func TestFieldMergeOtherRecords(t *testing.T) {
	ctx := context.Background()
	a, b := newMergePoste(t, "kid-a", InstallMain), newMergePoste(t, "kid-b", InstallClone)

	// Settings.
	settings, _ := a.db.GetCompanySettings(ctx)
	settings.City = "Rabat"
	saved, _ := a.db.SaveCompanySettings(ctx, settings)
	change, _ := NewChange(KindSettingsSave, "*", saved)
	base := a.emit(t, t0, change)
	b.receive(t, a.member, base...)
	onA, _ := a.db.GetCompanySettings(ctx)
	onA.City = "Fès"
	savedA, _ := a.db.SaveCompanySettings(ctx, onA)
	changeA, _ := NewChange(KindSettingsSave, "*", savedA)
	olderA := a.emit(t, t0+1000, changeA)
	onB, _ := b.db.GetCompanySettings(ctx)
	onB.Address = "12 avenue Hassan II"
	savedB, _ := b.db.SaveCompanySettings(ctx, onB)
	changeB, _ := NewChange(KindSettingsSave, "*", savedB)
	newerB := b.emit(t, t0+5000, changeB)
	b.receive(t, a.member, olderA...)
	a.receive(t, b.member, newerB...)
	for _, poste := range []mergePoste{a, b} {
		got, _ := poste.db.GetCompanySettings(ctx)
		if got.City != "Fès" || got.Address != "12 avenue Hassan II" {
			t.Fatalf("settings on %s: %q %q", poste.member.Kid, got.City, got.Address)
		}
	}

	// Letterhead over the chunk budget: stamped whole, its slices carry the fields.
	letterhead := hrdocs.Letterhead{Tagline: "Avant", LogoPNG: noisyLetterheadLogo(t)}
	if _, err := a.db.SaveLetterhead(ctx, letterhead); err != nil {
		t.Fatal(err)
	}
	stored, _ := a.db.GetLetterhead(ctx)
	chunks, _ := ChunkedChanges(KindLetterheadSave, "*", stored)
	if len(chunks) < 2 {
		t.Fatalf("letterhead not chunked (%d)", len(chunks))
	}
	sent := a.emit(t, t0+10_000, chunks...)
	for _, chunk := range sent {
		if chunk.Fields == nil || chunk.At != sent[0].At {
			t.Fatalf("chunk without the whole's fields/time: %v %d", chunk.Fields, chunk.At)
		}
	}
	b.receive(t, a.member, sent...)
	onBL, _ := b.db.GetLetterhead(ctx)
	onBL.Tagline = "B plus récent"
	savedBL, _ := b.db.SaveLetterhead(ctx, onBL)
	bChunks, _ := ChunkedChanges(KindLetterheadSave, "*", savedBL)
	newerBL := b.emit(t, t0+20_000, bChunks...)
	onAL, _ := a.db.GetLetterhead(ctx)
	onAL.Phone = "0522000000"
	savedAL, _ := a.db.SaveLetterhead(ctx, onAL)
	aChunks, _ := ChunkedChanges(KindLetterheadSave, "*", savedAL)
	olderAL := a.emit(t, t0+15_000, aChunks...)
	b.receive(t, a.member, olderAL...)
	a.receive(t, b.member, newerBL...)
	for _, poste := range []mergePoste{a, b} {
		got, _ := poste.db.GetLetterhead(ctx)
		if got.Tagline != "B plus récent" || got.Phone != "0522000000" || got.LogoPNG != letterhead.LogoPNG {
			t.Fatalf("letterhead on %s: %q %q logo %d", poste.member.Kid, got.Tagline, got.Phone, len(got.LogoPNG))
		}
	}

	// Month employee.
	for _, poste := range []mergePoste{a, b} {
		if _, err := poste.db.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-10"}); err != nil {
			t.Fatal(err)
		}
	}
	create := a.saveEmployee(t, t0, baseEmployee())
	b.receive(t, a.member, create)
	month := func(poste mergePoste, at int64, edit func(*payroll.Employee)) Change {
		employee, err := poste.db.GetPeriodEmployee(ctx, "2026-10", "EMP-0001")
		if err != nil {
			employee, _ = poste.db.GetEmployee(ctx, "EMP-0001")
		}
		edit(&employee)
		if err := poste.db.SavePeriodEmployee(ctx, "2026-10", employee); err != nil {
			t.Fatal(err)
		}
		employee, _ = poste.db.GetPeriodEmployee(ctx, "2026-10", "EMP-0001")
		change, _ := NewChange(KindPeriodEmployeeSave, "SITE-01", PeriodEmployee{Period: "2026-10", Employee: employee})
		return poste.emit(t, at, change)[0]
	}
	first := month(a, t0+30_000, func(e *payroll.Employee) {})
	b.receive(t, a.member, first)
	olderDays := month(a, t0+31_000, func(e *payroll.Employee) { e.DaysWorked = 20 })
	newerAdvance := month(b, t0+35_000, func(e *payroll.Employee) { e.AdvanceCentimes = 50_000 })
	b.receive(t, a.member, olderDays)
	a.receive(t, b.member, newerAdvance)
	for _, poste := range []mergePoste{a, b} {
		got, _ := poste.db.GetPeriodEmployee(ctx, "2026-10", "EMP-0001")
		if got.DaysWorked != 20 || got.AdvanceCentimes != 50_000 {
			t.Fatalf("month employee on %s: days %d advance %d", poste.member.Kid, got.DaysWorked, got.AdvanceCentimes)
		}
	}
}

// The delete sent from the old site when an employee moves does not leave a
// tombstone where the employee lives on: an older edit still merges there.
func TestFieldMergeMoveDeleteLeavesNoTombstone(t *testing.T) {
	ctx := context.Background()
	a, b := newMergePoste(t, "kid-a", InstallMain), newMergePoste(t, "kid-b", InstallClone)
	if _, err := a.db.SaveSite(ctx, store.Site{ID: "SITE-02", Name: "Agadir", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.db.SaveSite(ctx, store.Site{ID: "SITE-02", Name: "Agadir", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	b.receive(t, a.member, a.saveEmployee(t, t0, baseEmployee()))
	onB, _ := b.employee(t, "EMP-0001")
	onB.JobTitle = "Édité sur B"
	edit := b.saveEmployee(t, t0+1000, onB)
	onA, _ := a.employee(t, "EMP-0001")
	onA.SiteID = "SITE-02"
	moved := a.saveEmployee(t, t0+2000, onA)
	del, _ := NewChange(KindEmployeeDelete, "SITE-01", EmployeeDelete{ID: "EMP-0001"})
	moveDelete := a.emit(t, t0+2000, del)[0]
	b.receive(t, a.member, moved, moveDelete)
	a.receive(t, b.member, edit)
	for _, poste := range []mergePoste{a, b} {
		got, found := poste.employee(t, "EMP-0001")
		if !found || got.SiteID != "SITE-02" || got.JobTitle != "Édité sur B" {
			t.Fatalf("%s after a move and an older edit: %+v %v", poste.member.Kid, got, found)
		}
	}
}

func noisyLetterheadLogo(t *testing.T) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 560, 280))
	random := rand.New(rand.NewSource(7))
	for i := range img.Pix {
		img.Pix[i] = byte(random.Intn(256))
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, img); err != nil {
		t.Fatal(err)
	}
	logo, err := hrdocs.NormalizeLogo(raw.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(logo)
}

// A poste with sync switched off queues 1 000 edits; meanwhile the other
// poste edits one of those employees (another field, later). On resume every
// queued edit arrives with its origin time and both edits of the contested
// employee survive on both postes.
func TestPausedQueueOfAThousandEditsThenResume(t *testing.T) {
	ctx := context.Background()
	relay := newFakeRelay(t)
	ownerDB, twinDB := openStore(t), openStore(t)
	options := func(db *store.Store) Options {
		return Options{Protocol: 1, ConfigPath: ConfigPath(t.TempDir()), State: StoreState{db},
			Applier: StoreApplier{Target: db, Blobs: NewBlobReassembler()}}
	}
	owner, err := CreateGroup(ctx, options(ownerDB), relay.server.URL, "Société", "Siège")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := owner.IssueToken(ctx, "", RoleAdmin, nil, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	twin, err := JoinGroup(ctx, options(twinDB), token, "Site 2")
	if err != nil {
		t.Fatal(err)
	}
	save := func(engine *Engine, db *store.Store, employee payroll.Employee) {
		t.Helper()
		if err := db.Upsert(ctx, employee); err != nil {
			t.Fatal(err)
		}
		saved, err := db.GetEmployee(ctx, employee.ID) // what the app sends: the saved record
		if err != nil {
			t.Fatal(err)
		}
		change, err := NewChange(KindEmployeeSave, saved.SiteID, saved)
		if err != nil {
			t.Fatal(err)
		}
		if err := engine.Enqueue(ctx, change); err != nil {
			t.Fatal(err)
		}
	}
	contested := baseEmployee()
	contested.ID = "EMP-0007"
	save(owner, ownerDB, contested)
	for _, engine := range []*Engine{owner, twin, owner, twin} {
		if err := engine.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := twinDB.GetEmployee(ctx, "EMP-0007"); err != nil {
		t.Fatal("contested employee not on the twin before the pause")
	}

	if err := owner.SetEnabled(ctx, false); err != nil {
		t.Fatal(err)
	}
	offline := contested
	offline.LastName = "Hors synchro"
	save(owner, ownerDB, offline)
	for i := 0; i < 1000; i++ {
		employee := baseEmployee()
		employee.ID = fmt.Sprintf("OFF-%04d", i)
		employee.LastName = fmt.Sprintf("Pause%d", i)
		save(owner, ownerDB, employee)
	}
	if pending, _ := ownerDB.CountRelayOutbox(ctx, relay.room); pending != 1001 {
		t.Fatalf("queued while off: %d", pending)
	}
	onTwin, _ := twinDB.GetEmployee(ctx, "EMP-0007")
	onTwin.JobTitle = "Twin, plus tard"
	save(twin, twinDB, onTwin)
	if err := twin.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}

	// Resume.
	for round := 0; round < 40; round++ {
		if err := owner.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if pending, _ := ownerDB.CountRelayOutbox(ctx, relay.room); pending == 0 {
			break
		}
	}
	if pending, _ := ownerDB.CountRelayOutbox(ctx, relay.room); pending != 0 {
		t.Fatalf("still queued after resume: %d", pending)
	}
	for round := 0; round < 100; round++ {
		if err := owner.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if err := twin.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if seq, _, _, _ := twinDB.RelayCursor(ctx, relay.room); seq == relay.head.Seq {
			break
		}
	}
	if status := twin.Status(ctx); status.Skipped != 0 || status.LastError != "" {
		t.Fatalf("twin errors: %+v", status)
	}
	page, err := twinDB.List(ctx, "", "", 10)
	if err != nil || page.Total != 1001 { // the 1 000 queued and the contested one
		t.Fatalf("twin holds %d employees (%v)", page.Total, err)
	}
	for name, db := range map[string]*store.Store{"owner": ownerDB, "twin": twinDB} {
		got, _ := db.GetEmployee(ctx, "EMP-0007")
		if got.LastName != "Hors synchro" || got.JobTitle != "Twin, plus tard" {
			seq, _, _, _ := db.RelayCursor(ctx, relay.room)
			t.Fatalf("%s: %q %q (both edits must survive); cursor %d head %d; owner error %q", name, got.LastName, got.JobTitle, seq, relay.head.Seq, owner.Status(ctx).LastError)
		}
	}
}
