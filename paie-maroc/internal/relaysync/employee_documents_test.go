package relaysync

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// docPNG is a PNG-signed document of n bytes (random-looking enough not to
// matter: only the signature is sniffed).
func docPNG(n int) []byte {
	head := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	return append(head, bytes.Repeat([]byte{7, 1, 9}, n/3)...)
}

func addDoc(t *testing.T, db *store.Store, employeeID string, content []byte) store.EmployeeDocument {
	t.Helper()
	saved, err := db.AddEmployeeDocument(context.Background(), employeeID, "cin.png", "CIN", content)
	if err != nil {
		t.Fatal(err)
	}
	full, err := db.GetEmployeeDocument(context.Background(), saved.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	return full
}

func docContent(t *testing.T, db *store.Store, id string) string {
	t.Helper()
	doc, err := db.GetEmployeeDocument(context.Background(), id, true)
	if err != nil {
		return "<absent>"
	}
	if doc.Deleted {
		return "<deleted>"
	}
	return doc.Content
}

// A document over one event is sliced as blob.site_chunk on its employee's
// site domain (never the common key every branch holds), in the payroll
// scope; blob.site_chunk carries employee documents only.
func TestEmployeeDocumentChunksStayOnTheirSite(t *testing.T) {
	content := docPNG(300 << 10)
	doc := store.EmployeeDocument{ID: "doc-1", EmployeeID: "EMP-0002", FileName: "cin.png", Mime: "image/png",
		Size: int64(len(content)), SHA256: store.DocumentSHA256(content), Content: base64.StdEncoding.EncodeToString(content)}
	changes, err := EmployeeDocumentChanges("SITE-02", doc)
	if err != nil || len(changes) < 2 {
		t.Fatalf("changes: %d %v", len(changes), err)
	}
	for _, change := range changes {
		if change.Kind != KindSiteBlobChunk || DomainOf(change) != "SITE-02" || ScopeOf(change.Kind) != ScopePayroll {
			t.Fatalf("slice %s on %q", change.Kind, DomainOf(change))
		}
		if fault := CheckChange(change); fault != nil {
			t.Fatal(fault)
		}
		if err := CheckWrite(RolePaie, "SITE-02", change); err != nil {
			t.Fatalf("paie role refused: %v", err)
		}
		if CheckWrite(RolePaie, "SITE-03", change) == nil {
			t.Fatal("another site's writer accepted")
		}
	}
	other, _ := NewChange(KindSiteBlobChunk, "SITE-02", BlobChunk{BlobID: "b", Inner: KindLetterheadSave, Site: "SITE-02", Total: 1})
	if CheckChange(other) == nil {
		t.Fatal("blob.site_chunk accepted a common kind")
	}
	small, _ := ChunkedChanges(KindEmployeeDocumentSave, "SITE-02", store.EmployeeDocument{ID: "doc-2", EmployeeID: "EMP-0002", Deleted: true})
	if len(small) != 1 || small[0].Kind != KindEmployeeDocumentSave || CheckChange(small[0]) != nil {
		t.Fatalf("tombstone: %+v", small)
	}
	forged := doc
	forged.Size++
	bad, _ := NewChange(KindEmployeeDocumentSave, "SITE-02", forged)
	if CheckChange(bad) == nil {
		t.Fatal("content not matching its size accepted")
	}
}

// Upload, rename (no content sent) and delete reach the branch of the
// employee's site; a document of another site never does.
func TestEmployeeDocumentSyncToBranchRenameAndTombstone(t *testing.T) {
	ctx := context.Background()
	owner, branch, _ := aeStoreGroup(t, true)
	mine := addDoc(t, owner.db, "EMP-0002", docPNG(300<<10))
	foreign := addDoc(t, owner.db, "EMP-0001", docPNG(1000))
	var changes []Change
	for _, item := range []struct {
		site string
		doc  store.EmployeeDocument
	}{{"SITE-02", mine}, {"SITE-01", foreign}} {
		parts, err := EmployeeDocumentChanges(item.site, item.doc)
		if err != nil {
			t.Fatal(err)
		}
		changes = append(changes, parts...)
	}
	sync := func() {
		t.Helper()
		if err := owner.engine.Enqueue(ctx, changes...); err != nil {
			t.Fatal(err)
		}
		for _, engine := range []*Engine{owner.engine, branch.engine} {
			if err := engine.SyncOnce(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if status := branch.engine.Status(ctx); status.LastError != "" || status.Skipped != 0 {
			t.Fatalf("branch: %+v", status)
		}
	}
	sync()
	if got := docContent(t, branch.db, mine.ID); got != mine.Content {
		t.Fatal("document not received by its site's branch")
	}
	if got := docContent(t, branch.db, foreign.ID); got != "<absent>" {
		t.Fatal("another site's document reached the branch")
	}

	renamed, err := owner.db.RenameEmployeeDocument(ctx, mine.ID, "cin-recto.png", "CIN recto")
	if err != nil {
		t.Fatal(err)
	}
	change, _ := NewChange(KindEmployeeDocumentSave, "SITE-02", renamed)
	changes = []Change{change}
	sync()
	if got, _ := branch.db.GetEmployeeDocument(ctx, mine.ID, true); got.FileName != "cin-recto.png" || got.Label != "CIN recto" || got.Content != mine.Content {
		t.Fatalf("rename: %q %q", got.FileName, got.Label)
	}

	tomb, err := owner.db.DeleteEmployeeDocument(ctx, mine.ID)
	if err != nil {
		t.Fatal(err)
	}
	change, _ = NewChange(KindEmployeeDocumentSave, "SITE-02", tomb)
	changes = []Change{change}
	sync()
	if got := docContent(t, branch.db, mine.ID); got != "<deleted>" {
		t.Fatal("delete not applied on the branch")
	}
	// The older upload arriving again (a replay) does not bring it back.
	replay, _ := EmployeeDocumentChanges("SITE-02", mine)
	for _, part := range replay {
		part.At = 1
		if err := (StoreApplier{Target: branch.db, Blobs: NewBlobReassembler()}).Apply(ctx, memberOf(owner.engine), part); err != nil {
			t.Fatal(err)
		}
	}
	if got := docContent(t, branch.db, mine.ID); got != "<deleted>" {
		t.Fatal("an older save revived a deleted document")
	}
}

// A 0.5.33 poste does not know employee_document.save nor blob.site_chunk:
// it skips them (no error, no quarantine, cursor at the head). Once it is
// updated, the anti-entropy repair brings it the documents it skipped.
func TestOldPosteSkipsEmployeeDocumentsThenCatchesUpAfterUpdate(t *testing.T) {
	ctx := context.Background()
	owner, clone, _ := aeStoreGroup(t, false)
	big := addDoc(t, owner.db, "EMP-0002", docPNG(300<<10))
	small := addDoc(t, owner.db, "EMP-0001", docPNG(900))
	var changes []Change
	for site, doc := range map[string]store.EmployeeDocument{"SITE-02": big, "SITE-01": small} {
		parts, err := EmployeeDocumentChanges(site, doc)
		if err != nil {
			t.Fatal(err)
		}
		changes = append(changes, parts...)
	}
	if err := owner.engine.Enqueue(ctx, changes...); err != nil {
		t.Fatal(err)
	}
	if err := owner.engine.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}

	// The clone runs the old version: the two kinds are unknown to it.
	saved := map[string]string{}
	for _, kind := range []string{KindEmployeeDocumentSave, KindSiteBlobChunk} {
		saved[kind] = kindScope[kind]
		delete(kindScope, kind)
	}
	restore := func() {
		for kind, scope := range saved {
			kindScope[kind] = scope
		}
	}
	t.Cleanup(restore)
	if err := clone.engine.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	status := clone.engine.Status(ctx)
	if status.LastError != "" || status.Skipped != 0 || status.LastSeq != status.HeadSeq {
		t.Fatalf("old poste: %+v", status)
	}
	if count, err := clone.db.CountQuarantinedChanges(ctx); err != nil || count != 0 {
		t.Fatalf("old poste quarantined %d (%v)", count, err)
	}
	if docContent(t, clone.db, big.ID) != "<absent>" {
		t.Fatal("old poste applied a kind it does not know")
	}

	// Updated: the digest differs on « edoc », the owner sends them again.
	restore()
	startNodes(t, &node{engine: owner.engine}, &node{engine: clone.engine})
	converge(t, owner, func() bool {
		return docContent(t, clone.db, big.ID) == big.Content && docContent(t, clone.db, small.ID) == small.Content
	})
	if status := clone.engine.Status(ctx); status.LastError != "" {
		t.Fatalf("after catch-up: %+v", status)
	}
	waitFor(t, func() bool {
		return sameDigests(owner.digestOf(t), clone.digestOf(t), DomainCommon, "SITE-01", "SITE-02") == nil
	})
}

// A full-size document (5 MB, about 90 slices) crosses the relay whole; an
// employee then moved to a site the branch does not hold takes its documents
// with it on the branch (employee.delete with To).
func TestEmployeeDocumentFullSizeThenMoveDropsItOnTheBranch(t *testing.T) {
	ctx := context.Background()
	owner, branch, _ := aeStoreGroup(t, true)
	content := docPNG(store.MaxEmployeeDocumentBytes - 8)
	for len(content) < store.MaxEmployeeDocumentBytes {
		content = append(content, 5)
	}
	doc := addDoc(t, owner.db, "EMP-0002", content)
	changes, err := EmployeeDocumentChanges("SITE-02", doc)
	if err != nil || len(changes) < 80 {
		t.Fatalf("slices: %d %v", len(changes), err)
	}
	if err := owner.engine.Enqueue(ctx, changes...); err != nil {
		t.Fatal(err)
	}
	rounds := 0
	for ; rounds < 40 && docContent(t, branch.db, doc.ID) != doc.Content; rounds++ {
		for _, engine := range []*Engine{owner.engine, branch.engine} {
			if err := engine.SyncOnce(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	if status := branch.engine.Status(ctx); status.LastError != "" || status.Skipped != 0 {
		t.Fatalf("branch: %+v", status)
	}
	if docContent(t, branch.db, doc.ID) != doc.Content {
		t.Fatalf("5 MB document not received whole after %d rounds", rounds)
	}
	t.Logf("5 MB document: %d slices, %d sync rounds", len(changes), rounds)
	if parts, err := branch.db.CountRelayBlobParts(ctx); err != nil || parts != 0 {
		t.Fatalf("slices left behind: %d %v", parts, err)
	}

	data, _ := json.Marshal(EmployeeDelete{ID: "EMP-0002", To: "SITE-01"})
	move := Change{Kind: KindEmployeeDelete, Site: "SITE-02", Data: data, At: time.Now().UnixMilli()}
	if err := (StoreApplier{Target: branch.db, Sites: func() string { return "SITE-02" }}).Apply(ctx, memberOf(owner.engine), move); err != nil {
		t.Fatal(err)
	}
	if lastName(t, branch.db, "EMP-0002") != "<absent>" {
		t.Fatal("setup: employee still on the branch")
	}
	if docContent(t, branch.db, doc.ID) != "<absent>" {
		t.Fatal("documents left on the old branch")
	}
}

// A poste missing an employee and its document gets both from a repair, the
// employee first: no document refused for an unknown employee.
func TestAntiEntropySendsTheEmployeeBeforeItsDocuments(t *testing.T) {
	ctx := context.Background()
	owner, clone, _ := aeStoreGroup(t, false)
	doc := addDoc(t, owner.db, "EMP-0003", docPNG(2000))
	changes, _ := EmployeeDocumentChanges("SITE-02", doc)
	if err := owner.engine.Enqueue(ctx, changes...); err != nil {
		t.Fatal(err)
	}
	for _, engine := range []*Engine{owner.engine, clone.engine} {
		if err := engine.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if docContent(t, clone.db, doc.ID) != doc.Content {
		t.Fatal("setup: document not synced")
	}
	if err := clone.db.Delete(ctx, "EMP-0003"); err != nil { // lost row and its documents, no tombstone
		t.Fatal(err)
	}
	startNodes(t, &node{engine: owner.engine}, &node{engine: clone.engine})
	converge(t, owner, func() bool { return docContent(t, clone.db, doc.ID) == doc.Content })
	if lastName(t, clone.db, "EMP-0003") != "Alaoui" {
		t.Fatal("employee not repaired")
	}
	if count, err := clone.db.CountQuarantinedChanges(ctx); err != nil || count != 0 {
		t.Fatalf("quarantined %d (%v): the document arrived before its employee", count, err)
	}
}

// A group mixing an updated poste and a 0.5.33 poste (simulated: digest wire
// version 1, no SV in its summary) keeps repairing every entity 0.5.33
// knows (employee, navette, template), and never compares documents with it.
func TestAntiEntropyMixedGroupWithOldPosteRepairsAllButDocuments(t *testing.T) {
	ctx := context.Background()
	owner, old, _ := aeStoreGroup(t, false)
	old.ae.mu.Lock()
	old.ae.legacy = true
	old.ae.mu.Unlock()
	for _, db := range []*store.Store{owner.db, old.db} {
		if _, err := db.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-12"}); err != nil {
			t.Fatal(err)
		}
	}
	// Written on the owner only, never sent: the drifts a repair must fix.
	if _, err := owner.db.SaveNavetteBulk(ctx, "SITE-01", "2026-12", []store.NavetteEntry{{SiteID: "SITE-01", Month: "2026-12", EmployeeID: "EMP-0001", Day: 3, Code: "P"}}); err != nil {
		t.Fatal(err)
	}
	template := hrdocs.Template{ID: "perso_mixte", Title: "Modèle mixte", Format: "html", Body: "<p>Clause.</p>"}
	if err := owner.db.ApplyDocumentTemplate(ctx, template.ID, &template); err != nil {
		t.Fatal(err)
	}
	doc, err := owner.db.AddEmployeeDocument(ctx, "EMP-0001", "cin.png", "", docPNG(900))
	if err != nil {
		t.Fatal(err)
	}
	drifted := aeEmployees[0]
	drifted.LastName = "Écart"
	if err := old.db.Upsert(ctx, drifted); err != nil {
		t.Fatal(err)
	}
	navette := func() string {
		rows, err := old.db.ListNavette(ctx, "", "2026-12")
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.EmployeeID == "EMP-0001" {
				return row.Days[3]
			}
		}
		return ""
	}
	hasTemplate := func() bool {
		_, found, err := old.db.SyncedDocumentTemplate(ctx, template.ID)
		return err == nil && found
	}
	startNodes(t, &node{engine: owner.engine}, &node{engine: old.engine})
	converge(t, owner, func() bool {
		return lastName(t, old.db, "EMP-0001") == "Idrissi" && navette() == "P" && hasTemplate()
	})
	if docContent(t, old.db, doc.ID) != "<absent>" {
		t.Fatal("documents compared with a 0.5.33 poste")
	}
}
