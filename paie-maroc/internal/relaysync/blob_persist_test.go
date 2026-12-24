package relaysync

import (
	"context"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
)

// The slices of a big templates set arrive in several events; the poste is
// closed between two of them (a new applier, empty memory): the blob is still
// completed and applied, and its slices are cleaned up.
func TestBlobSlicesSurviveARestart(t *testing.T) {
	db := openStore(t)
	ctx := context.Background()
	big := hrdocs.Template{ID: "perso_big", Title: "Grand modèle", Format: "html",
		Body: "<p>" + strings.Repeat("Clause du contrat. ", 12000) + "</p>"}
	chunks, err := ChunkedChanges(KindDocTemplatesSave, "*", []hrdocs.Template{big})
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) < 2 {
		t.Fatalf("%d slice(s): the test needs a chunked blob", len(chunks))
	}
	author := Member{Kid: "kid-main", Role: RoleOwner, Sites: "*", Kind: InstallMain}
	before := StoreApplier{Target: db, Blobs: NewBlobReassembler()}
	if err := before.Apply(ctx, author, chunks[0]); err != nil {
		t.Fatalf("slice 0: %v", err)
	}
	after := StoreApplier{Target: db, Blobs: NewBlobReassembler()} // restarted
	for i, chunk := range chunks[1:] {
		if err := after.Apply(ctx, author, chunk); err != nil {
			t.Fatalf("slice %d: %v", i+1, err)
		}
	}
	saved, err := db.DocumentTemplate(ctx, "perso_big")
	if err != nil || saved.Body != big.Body {
		t.Fatalf("blob lost across the restart: %v (body %d bytes)", err, len(saved.Body))
	}
	if n, err := db.CountRelayBlobParts(ctx); err != nil || n != 0 {
		t.Fatalf("slices left behind: %d, %v", n, err)
	}
	// A slice replayed after the blob was applied starts a new partial blob,
	// never a second apply.
	if err := after.Apply(ctx, author, chunks[0]); err != nil {
		t.Fatal(err)
	}
	if n, _ := db.CountRelayBlobParts(ctx); n != 1 {
		t.Fatalf("replayed slice: %d parts", n)
	}
}
