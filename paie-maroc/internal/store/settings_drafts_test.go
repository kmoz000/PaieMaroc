package store

import (
	"context"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
)

// senior is an employee with a seniority bonus (hired 2018, base salary).
func senior() payroll.Employee {
	return payroll.Employee{ID: "EMP-S01", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456", CNSS: "123456784",
		RIB: "011780000012345678901296", DaysWorked: 26, HireDate: "2018-01-01", BaseSalaryCentimes: 500_000, SiteID: "SITE-01"}
}

// seniorDraft opens a store holding senior() in the draft month 2026-09.
func seniorDraft(t *testing.T, dsn string) *Store {
	t.Helper()
	db, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	if err := db.Upsert(ctx, senior()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreatePeriod(ctx, CreatePeriodInput{Period: "2026-09"}); err != nil {
		t.Fatal(err)
	}
	return db
}

// storedGross is the gross stored for senior() in the draft month (the
// masse brute), read on ctx's transaction when it has one.
func storedGross(t *testing.T, ctx context.Context, db *Store) int64 {
	t.Helper()
	var gross int64
	if err := db.q().QueryRowContext(ctx, `SELECT gross_centimes FROM payroll_entries WHERE period = '2026-09' AND employee_id = 'EMP-S01'`).Scan(&gross); err != nil {
		t.Fatal(err)
	}
	return gross
}

func staleMarked(t *testing.T, ctx context.Context, db *Store) bool {
	t.Helper()
	var marked bool
	if err := db.q().QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM app_settings WHERE key = ?)`, draftsStaleKey).Scan(&marked); err != nil {
		t.Fatal(err)
	}
	return marked
}

// The settings and the fiches following them are saved in one transaction:
// a failure on the fiches leaves the settings as they were.
func TestSaveCompanySettingsIsAtomic(t *testing.T) {
	ctx := context.Background()
	db := seniorDraft(t, pgtest.DSN(t))
	if _, err := db.db.ExecContext(ctx, `CREATE FUNCTION refuse_employee_update() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'refus de test'; END $$`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.ExecContext(ctx, `CREATE TRIGGER refuse_employee_update BEFORE UPDATE ON employees
		FOR EACH ROW EXECUTE FUNCTION refuse_employee_update()`); err != nil {
		t.Fatal(err)
	}
	settings, _ := db.GetCompanySettings(ctx)
	settings.City, settings.SeniorityBonusOff = "Agadir", true
	if _, err := db.SaveCompanySettings(ctx, settings); err == nil {
		t.Fatal("the failure on the fiches was not reported")
	}
	if got, _ := db.GetCompanySettings(ctx); got.SeniorityBonusOff || got.City == "Agadir" {
		t.Fatalf("settings saved without their fiches: off %v city %q", got.SeniorityBonusOff, got.City)
	}
	if staleMarked(t, ctx, db) {
		t.Fatal("months marked by a change that did not commit")
	}
}

// Applied inside a transaction (a sync apply), the company default changes
// the fiches there; the draft months are recomputed only once it commits.
func TestSeniorityDefaultRecomputesDraftsAfterCommit(t *testing.T) {
	ctx := context.Background()
	db := seniorDraft(t, pgtest.DSN(t))
	before := storedGross(t, ctx, db)
	err := db.InTx(ctx, func(ctx context.Context) error {
		settings, _ := db.GetCompanySettings(ctx)
		settings.SeniorityBonusOff = true
		if _, err := db.SaveCompanySettings(ctx, settings); err != nil {
			return err
		}
		if got := storedGross(t, ctx, db); got != before {
			t.Errorf("draft month recomputed inside the apply transaction: %d -> %d", before, got)
		}
		if !staleMarked(t, ctx, db) {
			t.Error("draft months not marked with the change")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if after := storedGross(t, ctx, db); after >= before {
		t.Fatalf("draft month not recomputed after the commit: %d -> %d", before, after)
	}
	if staleMarked(t, ctx, db) {
		t.Fatal("mark left after a complete recompute")
	}
}

// A recompute lost to a quit (marked, never run) runs at the next start.
func TestStaleDraftsRecomputedAtNextStart(t *testing.T) {
	ctx := context.Background()
	dsn := pgtest.DSN(t)
	db := seniorDraft(t, dsn)
	before := storedGross(t, ctx, db)
	// The change committed, the app quit before the recompute.
	if _, err := db.db.ExecContext(ctx, `INSERT INTO app_settings (key, value_json) VALUES ('company', '{"seniorityBonusOff":true}')
		ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json`); err != nil {
		t.Fatal(err)
	}
	if changed, err := reconcileSeniorityAll(ctx, db.q()); err != nil || changed != 1 {
		t.Fatalf("reconcile: %d %v", changed, err)
	}
	if err := markDraftsStale(ctx, db.q()); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	reopened, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	deadline := time.Now().Add(10 * time.Second)
	for storedGross(t, ctx, reopened) == before || staleMarked(t, ctx, reopened) {
		if time.Now().After(deadline) {
			t.Fatal("stale draft months not recomputed at the next start")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// A sync snapshot (join) recomputes the draft months its profiles changed.
func TestSyncSnapshotRecomputesDrafts(t *testing.T) {
	ctx := context.Background()
	db := seniorDraft(t, pgtest.DSN(t))
	before := storedGross(t, ctx, db)
	received := senior()
	received.SeniorityMode = payroll.SeniorityOff // the fiche's choice on the origin
	if _, err := db.ApplySyncSnapshot(ctx, SyncSnapshot{OriginSiteID: "SITE-01", Employees: []payroll.Employee{received}}); err != nil {
		t.Fatal(err)
	}
	if after := storedGross(t, ctx, db); after >= before {
		t.Fatalf("draft month stale after the snapshot: %d -> %d", before, after)
	}
}

// Set-based: the fiches are read from the parsed profile, whatever its
// formatting (a bulk write stores jsonb text, "seniorityOff": true): the
// default back on reaches them too.
func TestSeniorityDefaultReadsAnyProfileFormat(t *testing.T) {
	ctx := context.Background()
	db := seniorDraft(t, pgtest.DSN(t))
	settings, _ := db.GetCompanySettings(ctx)
	settings.SeniorityBonusOff = true
	if _, err := db.SaveCompanySettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.ExecContext(ctx, `UPDATE employees SET profile_json = (profile_json::jsonb)::text`); err != nil {
		t.Fatal(err)
	}
	settings.SeniorityBonusOff = false
	if _, err := db.SaveCompanySettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetEmployee(ctx, "EMP-S01")
	if err != nil {
		t.Fatal(err)
	}
	if got.SeniorityOff {
		t.Fatal("default back on: a fiche stored as jsonb text still set aside")
	}
}
