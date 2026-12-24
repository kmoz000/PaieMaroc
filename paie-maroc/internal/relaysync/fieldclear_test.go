package relaysync

import (
	"encoding/json"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// A field emptied in a form is omitted from the record's JSON (omitempty):
// it is still a change, listed in Fields with no value, and the receiver
// clears it, whether the save names its edited fields (form) or not.
func TestFieldMergeClearedFieldsSync(t *testing.T) {
	for _, withEdited := range []bool{true, false} {
		a, b := newMergePoste(t, "kid-a", InstallMain), newMergePoste(t, "kid-b", InstallClone)
		start := baseEmployee()
		start.Phone, start.ChildrenCount = "0612345678", 2
		b.receive(t, a.member, a.saveEmployee(t, t0, start))
		if got, _ := b.employee(t, "EMP-0001"); got.Phone != "0612345678" || got.ChildrenCount != 2 {
			t.Fatalf("create: %q %d", got.Phone, got.ChildrenCount)
		}
		// B, offline, changes the phone before A's clear (older edit).
		onB, _ := b.employee(t, "EMP-0001")
		onB.Phone = "0700000000"
		stale := b.saveEmployee(t, t0+1000, onB)
		onA, _ := a.employee(t, "EMP-0001")
		onA.Phone, onA.ChildrenCount = "", 0
		var clear Change
		if withEdited {
			if err := a.db.Upsert(t.Context(), onA); err != nil {
				t.Fatal(err)
			}
			change, err := NewChange(KindEmployeeSave, onA.SiteID, onA)
			if err != nil {
				t.Fatal(err)
			}
			change.Edited = []string{"childrenCount", "phone"}
			clear = a.emit(t, t0+5000, change)[0]
		} else {
			clear = a.saveEmployee(t, t0+5000, onA)
		}
		if clear.Fields["phone"] == 0 || clear.Fields["childrenCount"] == 0 {
			t.Fatalf("edited=%v: emptied fields not listed: %v", withEdited, clear.Fields)
		}
		b.receive(t, a.member, clear)
		if got, _ := b.employee(t, "EMP-0001"); got.Phone != "" || got.ChildrenCount != 0 || got.LastName != "Idrissi" {
			t.Fatalf("edited=%v: B kept %q %d (%q)", withEdited, got.Phone, got.ChildrenCount, got.LastName)
		}
		// B's older offline edit of the phone loses against the clear.
		a.receive(t, b.member, stale)
		if got, _ := a.employee(t, "EMP-0001"); got.Phone != "" {
			t.Fatalf("edited=%v: an older edit beat the clear: %q", withEdited, got.Phone)
		}
	}
}

// An older client sends the whole record without Fields: a field held here
// and absent from its data is kept (an older version does not know the
// fields added since: its save must not wipe them on newer postes), while
// the fields it sends are applied.
func TestFieldMergeLegacyWholeRecordKeepsAbsentFields(t *testing.T) {
	a, b := newMergePoste(t, "kid-a", InstallMain), newMergePoste(t, "kid-b", InstallClone)
	start := baseEmployee()
	start.Phone = "0612345678"
	b.receive(t, a.member, a.saveEmployee(t, t0, start))
	older := baseEmployee()
	older.FirstName = "Yassine"
	legacy, err := NewChange(KindEmployeeSave, "SITE-01", older)
	if err != nil {
		t.Fatal(err)
	}
	legacy.At = t0 + 4000
	b.receive(t, a.member, wire(t, legacy))
	got, _ := b.employee(t, "EMP-0001")
	if got.Phone != "0612345678" {
		t.Fatalf("legacy save without the phone wiped it (%q)", got.Phone)
	}
	if got.FirstName != "Yassine" {
		t.Fatalf("legacy save not applied: first name %q", got.FirstName)
	}
}

// Outbox compaction keeps a field only the older queued save changed and
// the newer data lacks; a field the newer save lists while absent stays
// emptied.
func TestOutboxMergeQueuedKeepsOlderOnlyFields(t *testing.T) {
	record := func(fields map[string]any) json.RawMessage {
		raw, _ := json.Marshal(fields)
		return raw
	}
	older := Change{Kind: KindEmployeeSave, At: t0, Fields: map[string]int64{"photo": t0, "phone": t0},
		Data: record(map[string]any{"id": "EMP-0001", "photo": "data:image/png;base64,AAAA", "phone": "0612345678"})}
	newer := Change{Kind: KindEmployeeSave, At: t0 + 10, Fields: map[string]int64{"jobTitle": t0 + 10, "phone": t0 + 10},
		Data: record(map[string]any{"id": "EMP-0001", "jobTitle": "Chef"})}
	merged := mergeQueued(older, newer)
	var got map[string]any
	if err := json.Unmarshal(merged.Data, &got); err != nil {
		t.Fatal(err)
	}
	if got["photo"] != "data:image/png;base64,AAAA" || got["jobTitle"] != "Chef" {
		t.Fatalf("merged data lost a field: %v", got)
	}
	if _, kept := got["phone"]; kept {
		t.Fatalf("phone emptied by the newer save came back: %v", got)
	}
	if len(merged.Fields) != 3 {
		t.Fatalf("fields %v", merged.Fields)
	}
}

// Emptied fields of the other field-merged records: the company settings'
// pay frequency, the letterhead's stamp and signatories (cut into slices),
// a site identity's own letterhead.
func TestFieldMergeClearedFieldsOtherRecords(t *testing.T) {
	ctx := t.Context()
	a, b := newMergePoste(t, "kid-a", InstallMain), newMergePoste(t, "kid-b", InstallClone)

	settings, _ := a.db.GetCompanySettings(ctx)
	settings.City, settings.PayFrequency = "Rabat", "quinzaine"
	saved, err := a.db.SaveCompanySettings(ctx, settings)
	if err != nil {
		t.Fatal(err)
	}
	change, _ := NewChange(KindSettingsSave, "*", saved)
	b.receive(t, a.member, a.emit(t, t0, change)...)
	if got, _ := b.db.GetCompanySettings(ctx); got.PayFrequency != "quinzaine" {
		t.Fatalf("settings create: %q", got.PayFrequency)
	}
	cleared, _ := a.db.GetCompanySettings(ctx)
	cleared.PayFrequency = ""
	saved, _ = a.db.SaveCompanySettings(ctx, cleared)
	change, _ = NewChange(KindSettingsSave, "*", saved)
	change.Edited = []string{"payFrequency"}
	b.receive(t, a.member, a.emit(t, t0+1000, change)...)
	if got, _ := b.db.GetCompanySettings(ctx); got.PayFrequency != "" || got.City != "Rabat" {
		t.Fatalf("settings: pay frequency %q city %q", got.PayFrequency, got.City)
	}

	letterhead := hrdocs.Letterhead{Tagline: "Avant", LogoPNG: noisyLetterheadLogo(t), StampPNG: noisyLetterheadLogo(t),
		Signatories: []hrdocs.Signatory{{ID: "s1", Name: "Nadia", Title: "DRH"}}}
	if _, err := a.db.SaveLetterhead(ctx, letterhead); err != nil {
		t.Fatal(err)
	}
	stored, _ := a.db.GetLetterhead(ctx)
	chunks, _ := ChunkedChanges(KindLetterheadSave, "*", stored)
	b.receive(t, a.member, a.emit(t, t0+2000, chunks...)...)
	if got, _ := b.db.GetLetterhead(ctx); got.StampPNG == "" || len(got.Signatories) != 1 {
		t.Fatalf("letterhead create: stamp %d signatories %d", len(got.StampPNG), len(got.Signatories))
	}
	stored.StampPNG, stored.Signatories = "", nil
	savedL, err := a.db.SaveLetterhead(ctx, stored)
	if err != nil {
		t.Fatal(err)
	}
	chunks, _ = ChunkedChanges(KindLetterheadSave, "*", savedL)
	b.receive(t, a.member, a.emit(t, t0+3000, chunks...)...)
	if got, _ := b.db.GetLetterhead(ctx); got.StampPNG != "" || len(got.Signatories) != 0 || got.LogoPNG == "" {
		t.Fatalf("letterhead: stamp %d signatories %d logo %d", len(got.StampPNG), len(got.Signatories), len(got.LogoPNG))
	}

	identity, err := a.db.SaveSiteIdentity(ctx, "SITE-01", store.SiteIdentity{LegalName: "Société Agadir",
		Letterhead: &hrdocs.Letterhead{Tagline: "Site"}})
	if err != nil {
		t.Fatal(err)
	}
	change, _ = NewChange(KindSiteIdentitySave, "SITE-01", SiteIdentityData{SiteID: "SITE-01", Identity: identity})
	b.receive(t, a.member, a.emit(t, t0+4000, change)...)
	if got, _ := b.db.GetSiteIdentity(ctx, "SITE-01"); got.Letterhead == nil {
		t.Fatal("site identity create: no letterhead")
	}
	identity.Letterhead = nil
	identity, err = a.db.SaveSiteIdentity(ctx, "SITE-01", identity)
	if err != nil {
		t.Fatal(err)
	}
	change, _ = NewChange(KindSiteIdentitySave, "SITE-01", SiteIdentityData{SiteID: "SITE-01", Identity: identity})
	b.receive(t, a.member, a.emit(t, t0+5000, change)...)
	if got, _ := b.db.GetSiteIdentity(ctx, "SITE-01"); got.Letterhead != nil || got.LegalName != "Société Agadir" {
		t.Fatalf("site identity: letterhead %+v legal name %q", got.Letterhead, got.LegalName)
	}
}
