package relaysync

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// A chunked letterhead refused when its last slice arrives: the refusal is
// listed once in quarantine (written after the apply's rollback, not lost
// with it) and no slice of the refused change is left behind.
func TestRefusedChunkedLetterheadQuarantinedOnce(t *testing.T) {
	ctx := context.Background()
	db := openStore(t)
	applier := StoreApplier{Target: db}
	owner := Member{Kid: "kid-owner", Role: RoleOwner, Sites: "*"}
	big := strings.Repeat("iVBORw0KGgo", 30<<10)
	letterhead := map[string]any{"logoPng": big, "stampPng": big + "A", "champInconnu": "x"}
	changes, err := ChunkedChanges(KindLetterheadSave, "ALL", letterhead)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) < 2 {
		t.Fatalf("expected a chunked change, got %d", len(changes))
	}
	var last error
	for i, change := range changes {
		change.At, change.SV = 1000, SchemaVersion
		eventCtx := context.WithValue(ctx, eventMetaKey{}, eventMeta{seq: int64(100 + i)})
		last = applier.ApplyStrict(eventCtx, owner, change)
		if last != nil && i < len(changes)-1 {
			t.Fatalf("slice %d refused early: %v", i, last)
		}
	}
	var fault *Fault
	if !errors.As(last, &fault) {
		t.Fatalf("refused letterhead not reported as a fault: %v", last)
	}
	if n, err := db.CountQuarantinedChanges(ctx); err != nil || n != 1 {
		t.Fatalf("quarantine rows = %d (%v), want 1", n, err)
	}
	if n, err := db.CountRelayBlobParts(ctx); err != nil || n != 0 {
		t.Fatalf("orphan blob slices = %d (%v), want 0", n, err)
	}
}

// employee.delete{To} moves an employee: refused (quarantined, nothing
// removed) unless the signed author may place employees on To; the Siège
// (all sites) may.
func TestEmployeeMoveRefusedOutsideAuthorScope(t *testing.T) {
	ctx := context.Background()
	db := openStore(t)
	for _, site := range []string{"SITE-02", "SITE-03"} {
		if _, err := db.SaveSite(ctx, store.Site{ID: site, Name: site}); err != nil {
			t.Fatal(err)
		}
	}
	employee := payroll.Employee{ID: "EMP-0031", FirstName: "Omar", LastName: "Tazi", CIN: "AB112233",
		DaysWorked: 26, GrossCentimes: 450_000, SiteID: "SITE-02"}
	if err := db.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	applier := StoreApplier{Target: db, Sites: func() string { return "SITE-02" }}
	member := Member{Kid: "kid-site02", Role: RoleAdmin, Sites: "SITE-02", Kind: InstallBranch}
	data, _ := json.Marshal(EmployeeDelete{ID: employee.ID, To: "SITE-09"})
	change := Change{Kind: KindEmployeeDelete, Site: "SITE-02", Data: data, At: 2000, SV: SchemaVersion}
	err := applier.ApplyStrict(ctx, member, change)
	var fault *Fault
	if !errors.As(err, &fault) || fault.Code != FaultApplyRefused {
		t.Fatalf("move outside the author's sites not refused: %v", err)
	}
	if _, err := db.GetEmployee(ctx, employee.ID); err != nil {
		t.Fatal("employee removed by a refused move")
	}
	if n, _ := db.CountQuarantinedChanges(ctx); n != 1 {
		t.Fatalf("quarantine rows = %d, want 1", n)
	}
	siege := Member{Kid: "kid-siege", Role: RoleOwner, Sites: "*"}
	data, _ = json.Marshal(EmployeeDelete{ID: employee.ID, To: "SITE-03"})
	change = Change{Kind: KindEmployeeDelete, Site: "SITE-02", Data: data, At: 3000, SV: SchemaVersion}
	if err := applier.ApplyStrict(ctx, siege, change); err != nil {
		t.Fatalf("Siège move refused: %v", err)
	}
	if _, err := db.GetEmployee(ctx, employee.ID); err == nil {
		t.Fatal("moved employee still held on a poste not covering SITE-03")
	}
}

// oldPoste simulates a 0.5.32 poste: it ignores doc_template.save, applies a
// whole set by replacing its own, and on each save re-sends its whole set
// with a fresh clock.
type oldPoste struct{ set []hrdocs.Template }

func (p *oldPoste) receive(change Change) {
	if change.Kind != KindDocTemplatesSave {
		return
	}
	var set []hrdocs.Template
	if json.Unmarshal(change.Data, &set) == nil {
		p.set = set
	}
}

func (p *oldPoste) save(t *testing.T, at int64, template hrdocs.Template) Change {
	t.Helper()
	next := []hrdocs.Template{}
	replaced := false
	for _, current := range p.set {
		if current.ID == template.ID {
			current, replaced = template, true
		}
		next = append(next, current)
	}
	if !replaced {
		next = append(next, template)
	}
	p.set = next
	return templateSetChange(t, at, next)
}

// Mixed versions: an edit and a delete made on 0.5.33 postes are not
// reverted when a 0.5.32 poste later saves another template and re-sends
// its whole set (fresh clock); a later per-template edit is not hidden by
// the old set; a deleted template the old poste still holds stays deleted.
func TestOldPosteWholeSetDoesNotRevertTemplates(t *testing.T) {
	ctx := context.Background()
	b, c := openStore(t), openStore(t)
	appliers := []StoreApplier{{Target: b}, {Target: c}}
	admin := Member{Kid: "kid-b", Role: RoleAdmin, Sites: "*"}
	otherAdmin := Member{Kid: "kid-c", Role: RoleAdmin, Sites: "*"}
	oldAdmin := Member{Kid: "kid-old", Role: RoleAdmin, Sites: "*"}
	both := func(author Member, change Change) {
		t.Helper()
		for _, applier := range appliers {
			if err := applier.ApplyStrict(ctx, author, change); err != nil {
				t.Fatal(err)
			}
		}
	}
	legacy := func(db *store.Store, at int64) Change { // the debounced copy a 0.5.33 poste sends
		t.Helper()
		set, err := db.SyncedDocumentTemplates(ctx)
		if err != nil {
			t.Fatal(err)
		}
		change := templateSetChange(t, at, set)
		change.SV = SchemaVersion
		return change
	}
	old := &oldPoste{}
	for _, id := range []string{"tpl_1", "tpl_2", "tpl_3"} {
		change := templateChange(t, 1000, DocTemplateData{ID: id, Template: custom(id, id+" v1")})
		both(admin, change)
	}
	old.receive(legacy(b, 1001))

	// B edits t1 (v2), C deletes t2; their legacy copies: the old poste
	// gets B's, C's is still on its way.
	both(admin, templateChange(t, 2000, DocTemplateData{ID: "tpl_1", Template: custom("tpl_1", "tpl_1 v2")}))
	old.receive(legacy(b, 2001))
	both(otherAdmin, templateChange(t, 3000, DocTemplateData{ID: "tpl_2", Deleted: true}))
	lateC := legacy(c, 3001)
	both(otherAdmin, lateC) // ignored by 0.5.33 postes

	// B edits t1 again (v3) at 3500; it reaches C only after the old set.
	v3 := templateChange(t, 3500, DocTemplateData{ID: "tpl_1", Template: custom("tpl_1", "tpl_1 v3")})
	if err := appliers[0].ApplyStrict(ctx, admin, v3); err != nil {
		t.Fatal(err)
	}
	// The old poste (t1 v2, t2 v1 deleted elsewhere) saves t3 at 4000.
	oldSet := old.save(t, 4000, *custom("tpl_3", "tpl_3 ancien poste"))
	both(oldAdmin, oldSet)
	if err := appliers[1].ApplyStrict(ctx, admin, v3); err != nil {
		t.Fatal(err)
	}
	old.receive(lateC)

	for i, db := range []*store.Store{b, c} {
		got := storedTemplates(t, db)
		if got["tpl_1"] != "tpl_1 v3" {
			t.Fatalf("poste %d: t1 = %q, want the newest per-template edit", i, got["tpl_1"])
		}
		if _, back := got["tpl_2"]; back {
			t.Fatalf("poste %d: deleted t2 brought back by the old poste's set", i)
		}
		if got["tpl_3"] != "tpl_3 ancien poste" {
			t.Fatalf("poste %d: the old poste's own edit lost: %q", i, got["tpl_3"])
		}
	}
	// A deleted template re-created with new content by the old poste comes back.
	recreated := old.save(t, 5000, *custom("tpl_2", "tpl_2 recréé"))
	both(oldAdmin, recreated)
	if got := storedTemplates(t, c); got["tpl_2"] != "tpl_2 recréé" {
		t.Fatalf("new content of a deleted template refused: %q", got["tpl_2"])
	}
}
