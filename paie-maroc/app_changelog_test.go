package main

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// ListChangeLog reads the decoded change log, filters it and pages it by cursor.
func TestListChangeLogReadsDecodedLogWithCursor(t *testing.T) {
	app := newTestApp(t)
	if _, err := app.ListChangeLog(ChangeLogFilter{}); err == nil {
		t.Fatal("change log served without a session")
	}
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	var entries []store.ChangeLogEntry
	for i := 0; i < 5; i++ {
		entries = append(entries, store.ChangeLogEntry{Seq: int64(i + 1), Kind: "talent.save", EntityID: fmt.Sprintf("T-%d", i),
			Site: "SITE-01", AuthorKid: "kid-main", AuthorLabel: "Siège", At: "2026-12-10 10:00:00", Summary: "Talent enregistré"})
	}
	entries = append(entries, store.ChangeLogEntry{Origin: store.ChangeLogLocal, Kind: "employee.save", EntityID: "EMP-1", Site: "SITE-02", AuthorLabel: "Ici"})
	if err := app.store.RecordChangeLogBatch(app.ctx, entries); err != nil {
		t.Fatal(err)
	}
	rows, err := app.ListChangeLog(ChangeLogFilter{Kind: "talent", Limit: 3})
	if err != nil || len(rows) != 3 {
		t.Fatalf("first page: %+v %v", rows, err)
	}
	if rows[0].Source != "remote" || rows[0].EntityID != "T-4" || rows[0].Seq != 5 || rows[0].At != "2026-12-10T10:00:00Z" {
		t.Fatalf("row: %+v", rows[0])
	}
	next, err := app.ListChangeLog(ChangeLogFilter{Kind: "talent", Limit: 3, Cursor: strconv.FormatInt(rows[2].ID, 10)})
	if err != nil || len(next) != 2 || next[1].EntityID != "T-0" {
		t.Fatalf("second page: %+v %v", next, err)
	}
	local, err := app.ListChangeLog(ChangeLogFilter{Site: "site-02"})
	if err != nil || len(local) != 1 || local[0].Source != "local" || local[0].Kind != "employee.save" {
		t.Fatalf("site filter: %+v %v", local, err)
	}
	// Nothing matches: an empty list, never nil (JSON null broke callers).
	if none, err := app.ListChangeLog(ChangeLogFilter{Kind: "aucun-type"}); err != nil || none == nil || len(none) != 0 {
		t.Fatalf("empty result: %#v %v", none, err)
	}
	if _, err := app.ListChangeLog(ChangeLogFilter{Cursor: "abc"}); err == nil {
		t.Fatal("invalid cursor accepted")
	}
}
