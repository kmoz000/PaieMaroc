package store

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/talents"
)

func openChangeLogStore(t *testing.T) *Store {
	t.Helper()
	db, err := Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// The log keeps only the newest ChangeLogRetention rows, filters by kind,
// site and author, and pages newest first by id.
func TestChangeLogRetentionFiltersAndCursor(t *testing.T) {
	ctx := context.Background()
	db := openChangeLogStore(t)
	const extra = 25
	batch := make([]ChangeLogEntry, 0, ChangeLogRetention+extra)
	for i := 0; i < ChangeLogRetention+extra; i++ {
		kind, site, label := "employee.save", "SITE-01", "Siège"
		if i%2 == 1 {
			kind, site, label = "talent.save", "SITE-02", "Agadir"
		}
		batch = append(batch, ChangeLogEntry{Seq: int64(i + 1), Kind: kind, EntityID: fmt.Sprintf("E-%d", i), Site: site,
			AuthorKid: "kid-" + label, AuthorLabel: label, At: "2026-12-10 10:00:00", Summary: "s"})
	}
	if err := db.RecordChangeLogBatch(ctx, batch); err != nil {
		t.Fatal(err)
	}
	var count, minSeq int64
	if err := db.db.QueryRowContext(ctx, `SELECT COUNT(*), MIN(seq) FROM change_log`).Scan(&count, &minSeq); err != nil {
		t.Fatal(err)
	}
	if count != ChangeLogRetention || minSeq != extra+1 {
		t.Fatalf("retention: %d rows, oldest seq %d", count, minSeq)
	}
	// One more insert keeps the bound.
	if err := db.RecordChangeLog(ctx, ChangeLogEntry{Kind: "site.save", Site: "site-03", AuthorLabel: "Siège", At: "2026-12-11T10:00:00+01:00"}); err != nil {
		t.Fatal(err)
	}
	if err := db.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM change_log`).Scan(&count); err != nil || count != ChangeLogRetention {
		t.Fatalf("retention after insert: %d %v", count, err)
	}

	newest, err := db.ListChangeLogEntries(ctx, ChangeLogFilter{Limit: 2})
	if err != nil || len(newest) != 2 {
		t.Fatalf("newest: %+v %v", newest, err)
	}
	if newest[0].Kind != "site.save" || newest[0].Site != "SITE-03" || newest[0].At != "2026-12-11T09:00:00Z" || newest[0].Origin != ChangeLogRemote {
		t.Fatalf("newest row: %+v", newest[0])
	}
	next, err := db.ListChangeLogEntries(ctx, ChangeLogFilter{Limit: 2, Before: newest[1].ID})
	if err != nil || len(next) != 2 || next[0].ID >= newest[1].ID {
		t.Fatalf("cursor page: %+v %v", next, err)
	}
	for _, filter := range []ChangeLogFilter{{Kind: "TALENT"}, {Site: "site-02"}, {Author: "agadir"}} {
		filter.Limit = 50
		rows, err := db.ListChangeLogEntries(ctx, filter)
		if err != nil || len(rows) != 50 {
			t.Fatalf("filter %+v: %d %v", filter, len(rows), err)
		}
		for _, row := range rows {
			if row.Kind != "talent.save" || row.Site != "SITE-02" || row.AuthorLabel != "Agadir" {
				t.Fatalf("filter %+v returned %+v", filter, row)
			}
		}
	}
}

// The table has no column for a payload: a summary is the only free text and
// is bounded.
func TestChangeLogSchemaHasNoPayloadColumn(t *testing.T) {
	ctx := context.Background()
	db := openChangeLogStore(t)
	rows, err := db.db.QueryContext(ctx, `SELECT column_name FROM information_schema.columns WHERE table_name = 'change_log' ORDER BY column_name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var columns []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		columns = append(columns, name)
	}
	if got := strings.Join(columns, ","); got != "at,author_kid,author_label,entity_id,id,kind,origin,seq,site,summary" {
		t.Fatalf("change_log columns: %s", got)
	}
	long := strings.Repeat("x", 1000)
	if err := db.RecordChangeLog(ctx, ChangeLogEntry{Kind: "employee.save", Summary: long, EntityID: long}); err != nil {
		t.Fatal(err)
	}
	entries, err := db.ListChangeLogEntries(ctx, ChangeLogFilter{})
	if err != nil || len(entries) != 1 || len(entries[0].Summary) > 300 || len(entries[0].EntityID) > 128 || entries[0].At == "" {
		t.Fatalf("bounded row: %+v %v", entries, err)
	}
}

// Store-level talent sync: origin timestamp kept, LWW, sticky conversion.
func TestTalentRemoteApplyStore(t *testing.T) {
	ctx := context.Background()
	db := openChangeLogStore(t)
	self := SyncWriter{Rank: 1, Kid: "kid-self"}
	clone := SyncWriter{Rank: 1, Kid: "kid-b"}
	talent := talents.Talent{ID: "T-1", FirstName: "A", LastName: "B", SiteID: "SITE-01", UpdatedAt: "2026-12-10 10:00:00"}
	if changed, err := db.ApplyRemoteTalent(ctx, talent, clone, self); err != nil || !changed {
		t.Fatalf("insert: %v %v", changed, err)
	}
	talent.FirstName, talent.UpdatedAt = "Old", "2026-12-10 09:00:00"
	if changed, err := db.ApplyRemoteTalent(ctx, talent, clone, self); err != nil || changed {
		t.Fatalf("older applied: %v %v", changed, err)
	}
	talent.Status, talent.ConvertedEmployeeID = talents.StatusConverted, "EMP-1"
	if changed, err := db.ApplyRemoteTalent(ctx, talent, clone, self); err != nil || !changed {
		t.Fatalf("older conversion not latched: %v %v", changed, err)
	}
	got, err := db.GetTalent(ctx, "T-1")
	if err != nil || got.Status != talents.StatusConverted || got.ConvertedEmployeeID != "EMP-1" || got.FirstName != "A" || got.UpdatedAt != "2026-12-10 10:00:00" {
		t.Fatalf("after latch: %+v %v", got, err)
	}
	talent.Status, talent.ConvertedEmployeeID, talent.FirstName, talent.UpdatedAt = talents.StatusActive, "", "New", "2026-12-10 11:00:00"
	if _, err := db.ApplyRemoteTalent(ctx, talent, clone, self); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetTalent(ctx, "T-1"); got.Status != talents.StatusConverted || got.ConvertedEmployeeID != "EMP-1" || got.FirstName != "New" {
		t.Fatalf("un-converted: %+v", got)
	}
	if deleted, err := db.ApplyRemoteTalentDelete(ctx, "T-1", SyncWriter{At: "2099-01-01 00:00:00", Rank: 0, Kid: "kid-main"}, self); err != nil || deleted {
		t.Fatalf("converted deleted: %v %v", deleted, err)
	}
	if _, err := db.ApplyRemoteTalent(ctx, talents.Talent{ID: "T-2", FirstName: "A", LastName: "B"}, clone, self); err == nil {
		t.Fatal("talent without origin timestamp accepted")
	}
}
