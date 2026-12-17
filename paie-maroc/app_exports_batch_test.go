package main

import (
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// The period list of a multi-period / analytics export reaches a zip entry name
// and a filename and may come from MCP, so normalizeExportPeriods trims,
// de-duplicates, sorts and validates it against the store.
func TestNormalizeExportPeriodsDedupSortsAndValidates(t *testing.T) {
	app := newTestApp(t)
	if state, err := app.CreateInitialAdmin(auth.CreateInput{
		Username: "admin.paie", DisplayName: "Admin Paie", Password: "phrase secrète robuste",
	}); err != nil || !state.Authenticated {
		t.Fatalf("CreateInitialAdmin() = %+v, %v", state, err)
	}
	for _, period := range []string{"2026-01", "2026-03"} {
		if _, err := app.CreatePeriod(store.CreatePeriodInput{Period: period}); err != nil {
			t.Fatalf("CreatePeriod(%s): %v", period, err)
		}
	}

	got, err := app.normalizeExportPeriods([]string{" 2026-03 ", "2026-01", "2026-03", ""})
	if err != nil {
		t.Fatalf("normalizeExportPeriods() error = %v", err)
	}
	if len(got) != 2 || got[0] != "2026-01" || got[1] != "2026-03" {
		t.Fatalf("got %v, want sorted unique [2026-01 2026-03]", got)
	}

	if _, err := app.normalizeExportPeriods([]string{"2099-12"}); err == nil {
		t.Fatal("unknown period accepted, want a store error")
	}
	if _, err := app.normalizeExportPeriods(nil); err == nil {
		t.Fatal("empty selection accepted, want an error")
	}
}
