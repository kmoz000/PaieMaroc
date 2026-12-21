package store

import (
	"context"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
)

// The situation chosen for a préétabli employee is kept per period and CNSS
// number, survives a reload (new connection), can be cleared, and only the
// e-BDS codes are accepted.
func TestCNSSSituationsPersistPerPeriod(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dsn := pgtest.DSN(t)
	db, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][3]string{{"2026-13", "170000001", "SO"}, {"2026-10", "17000", "SO"}, {"2026-10", "170000001", "XX"}} {
		if err := db.SaveCNSSSituation(ctx, bad[0], bad[1], bad[2]); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
	for _, item := range [][3]string{{"2026-10", "170000001", "so"}, {"2026-10", "168764720", "CS"}, {"2026-11", "170000001", "MS"}} {
		if err := db.SaveCNSSSituation(ctx, item[0], item[1], item[2]); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveCNSSSituation(ctx, "2026-10", "168764720", "IL"); err != nil { // changed
		t.Fatal(err)
	}
	_ = db.Close()
	db, err = Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	got, err := db.CNSSSituations(ctx, "2026-10")
	if err != nil || len(got) != 2 || got["170000001"] != "SO" || got["168764720"] != "IL" {
		t.Fatalf("after reload: %v, %v", got, err)
	}
	if err := db.SaveCNSSSituation(ctx, "2026-10", "170000001", ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.CNSSSituations(ctx, "2026-10"); len(got) != 1 {
		t.Fatalf("after clearing: %v", got)
	}
	if got, _ := db.CNSSSituations(ctx, "2026-11"); got["170000001"] != "MS" {
		t.Fatalf("other period: %v", got)
	}
}
