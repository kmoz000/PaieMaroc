package relaysync

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// A rename arriving before the document's content (or a document before its
// employee) is skipped quietly: nothing written, no clock, no quarantine, no
// error; the content applies when it comes. A document id held here for
// another employee is a conflict: quarantined.
func TestEmployeeDocumentBeforeItsContentIsSkippedQuietly(t *testing.T) {
	ctx := context.Background()
	owner, clone, _ := aeStoreGroup(t, false)
	applier := StoreApplier{Target: clone.db, Blobs: NewBlobReassembler()}
	author := memberOf(owner.engine)
	doc := addDoc(t, owner.db, "EMP-0001", docPNG(900))
	at := time.Now().UnixMilli()

	rename := doc
	rename.Content, rename.FileName = "", "renomme.png"
	change, _ := NewChange(KindEmployeeDocumentSave, "SITE-01", rename)
	change.At = at + 5000
	if err := applier.Apply(ctx, author, change); err != nil {
		t.Fatalf("rename before content: %v", err)
	}
	unknown := doc
	unknown.ID, unknown.EmployeeID = "doc-sans-salarie", "EMP-0999"
	early, _ := NewChange(KindEmployeeDocumentSave, "SITE-01", unknown)
	early.At = at
	if err := applier.Apply(ctx, author, early); err != nil {
		t.Fatalf("document before its employee: %v", err)
	}
	if count, err := clone.db.CountQuarantinedChanges(ctx); err != nil || count != 0 {
		t.Fatalf("quarantined %d (%v)", count, err)
	}
	if docContent(t, clone.db, doc.ID) != "<absent>" {
		t.Fatal("a rename without its content wrote a document")
	}
	// The content, older than the rename: applies (no clock was kept).
	full, _ := NewChange(KindEmployeeDocumentSave, "SITE-01", doc)
	full.At = at
	if err := applier.Apply(ctx, author, full); err != nil {
		t.Fatal(err)
	}
	if docContent(t, clone.db, doc.ID) != doc.Content {
		t.Fatal("content not applied after the skipped rename")
	}

	// Held here for another employee: a conflict, quarantined.
	other := doc
	other.EmployeeID = "EMP-0002"
	conflict, _ := NewChange(KindEmployeeDocumentSave, "SITE-02", other)
	conflict.At = at + 9000
	err := applier.Apply(ctx, author, conflict)
	var fault *Fault
	if !errors.As(err, &fault) || !errors.Is(err, store.ErrEmployeeDocumentConflict) {
		t.Fatalf("conflict: %v", err)
	}
	if count, _ := clone.db.CountQuarantinedChanges(ctx); count != 1 {
		t.Fatalf("conflict quarantined %d", count)
	}
}
