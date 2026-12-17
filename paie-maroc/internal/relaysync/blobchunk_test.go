package relaysync

import (
	"encoding/json"
	"strings"
	"testing"
)

type lhFixture struct {
	Logo string `json:"logo"`
	Name string `json:"name"`
}

// A letterhead with a big logo crosses the relay as blob.chunks and is
// reassembled byte-for-byte on the receiving side.
func TestChunkedChangesRoundTrip(t *testing.T) {
	orig := lhFixture{Logo: strings.Repeat("A", 500<<10), Name: "Société"} // ~500 KiB
	changes, err := ChunkedChanges(KindLetterheadSave, "ALL", orig)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) < 2 {
		t.Fatalf("over-size payload should split into chunks, got %d", len(changes))
	}
	for i, c := range changes {
		if c.Kind != KindBlobChunk {
			t.Fatalf("chunk %d kind = %q", i, c.Kind)
		}
		if len(c.Data) > blobChunkPayload+4096 {
			t.Fatalf("chunk %d marshalled size %d exceeds the event budget", i, len(c.Data))
		}
	}

	rb := NewBlobReassembler()
	var inner Change
	var ok bool
	for _, c := range changes {
		var chunk BlobChunk
		if err := json.Unmarshal(c.Data, &chunk); err != nil {
			t.Fatal(err)
		}
		if inner, ok, err = rb.add(chunk); err != nil {
			t.Fatal(err)
		}
	}
	if !ok {
		t.Fatal("reassembly never completed after the last chunk")
	}
	if inner.Kind != KindLetterheadSave {
		t.Fatalf("reassembled inner kind = %q", inner.Kind)
	}
	var got lhFixture
	if err := json.Unmarshal(inner.Data, &got); err != nil {
		t.Fatal(err)
	}
	if got != orig {
		t.Fatal("reassembled payload differs from the original")
	}
}

func TestChunkedChangesSmallStaysSingle(t *testing.T) {
	changes, err := ChunkedChanges(KindLetterheadSave, "ALL", lhFixture{Logo: "small", Name: "X"})
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0].Kind != KindLetterheadSave {
		t.Fatalf("small payload should stay one %s change, got %d of %q", KindLetterheadSave, len(changes), changes[0].Kind)
	}
}

// A site-scoped admin may write the company-wide document models (loosened edit
// rights), but readers cannot, and ordinary kinds stay site-gated.
func TestGlobalConfigKindWritableBySiteAdmin(t *testing.T) {
	if err := CheckWrite(RoleAdmin, "SITE-01", Change{Kind: KindLetterheadSave, Site: "*"}); err != nil {
		t.Fatalf("site-scoped admin should write global letterhead: %v", err)
	}
	if err := CheckWrite(RoleAdmin, "SITE-01", Change{Kind: KindDocTemplatesSave, Site: "*"}); err != nil {
		t.Fatalf("site-scoped admin should write global templates: %v", err)
	}
	if CheckWrite(RoleLecteur, "SITE-01", Change{Kind: KindLetterheadSave, Site: "*"}) == nil {
		t.Fatal("a reader must not write global config")
	}
	if CheckWrite(RoleAdmin, "SITE-01", Change{Kind: KindSiteSave, Site: "SITE-02"}) == nil {
		t.Fatal("ordinary kinds must stay site-gated for a site-scoped admin")
	}
}
