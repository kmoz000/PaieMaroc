package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
)

// amoAccountInOD exports one employee with the saved settings (what
// App.sageConfig does) and returns the account the AMO line is posted to.
func amoAccountInOD(t *testing.T, db *Store) string {
	t.Helper()
	settings, err := db.GetCompanySettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	batch, issues := payroll.CalculateBatch([]payroll.Employee{{ID: "E1", FirstName: "Amine", LastName: "Alaoui", CIN: "AB123456",
		CNSS: "168764720", DaysWorked: 26, GrossCentimes: 800_000, Period: "2026-11", SiteID: "SIEGE"}})
	if len(issues) != 0 {
		t.Fatal(issues)
	}
	file, err := exporter.Generate(exporter.Request{Format: exporter.FormatSage100, Payroll: batch, Period: "2026-11",
		ExecutionAt: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), BatchNumber: 1, Sage: settings.Sage})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(file.Content), "\r\n") {
		fields := strings.Split(line, ";")
		if len(fields) > 6 && strings.HasPrefix(fields[6], "AMO ") {
			return fields[3]
		}
	}
	t.Fatalf("no AMO line:\n%s", file.Content)
	return ""
}

// The AMO matrix read back in the exported OD, not only in the settings:
// never-saved install, v0.5.29 row cleared in the form, a relay payload from a
// v0.5.29 peer (literal JSON, without sageDefaults) and one from a current peer.
func TestSageAMOMigrationReachesTheOD(t *testing.T) {
	t.Parallel()
	db, err := Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	// Never saved (fresh install, or an upgraded install that never opened
	// the company settings): the new default 4441, without a warning.
	if got := amoAccountInOD(t, db); got != "44410000" {
		t.Fatalf("never-saved install: AMO on %s", got)
	}

	// v0.5.29 row with AMO blank: the OD keeps 4445.
	legacy := `{"name":"ATLAS","sage":{"journalCode":"OD","accountLength":8,"amo":{"account":"","tiers":""}}}`
	if err := db.setSetting(ctx, "company", json.RawMessage(legacy)); err != nil {
		t.Fatal(err)
	}
	if got := amoAccountInOD(t, db); got != exporter.LegacyAMOAccount {
		t.Fatalf("v0.5.29 blank AMO exported on %s", got)
	}
	// The form shows 44450000; the user clears it and saves, then saves again.
	loaded, err := db.GetCompanySettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	loaded.Sage.AMO.Account = ""
	for i := range 2 {
		saved, err := db.SaveCompanySettings(ctx, loaded)
		if err != nil {
			t.Fatal(err)
		}
		if got := amoAccountInOD(t, db); got != exporter.LegacyAMOAccount {
			t.Fatalf("legacy row cleared, save %d: AMO on %s", i+1, got)
		}
		loaded = saved
	}
	// Typing the new account explicitly moves it.
	loaded.Sage.AMO.Account = "4441"
	if _, err := db.SaveCompanySettings(ctx, loaded); err != nil {
		t.Fatal(err)
	}
	if got := amoAccountInOD(t, db); got != "44410000" {
		t.Fatalf("explicit 4441: AMO on %s", got)
	}

	// Relay apply (relaysync.apply does json.Unmarshal then SaveCompanySettings).
	apply := func(payload string) {
		t.Helper()
		var settings CompanySettings
		if err := json.Unmarshal([]byte(payload), &settings); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SaveCompanySettings(ctx, settings); err != nil {
			t.Fatal(err)
		}
	}
	// A v0.5.29 peer: its form always sent the filled default 44450000.
	apply(`{"name":"ATLAS","sage":{"journalCode":"OD","accountLength":8,"amo":{"account":"44450000","tiers":""}}}`)
	if got := amoAccountInOD(t, db); got != exporter.LegacyAMOAccount {
		t.Fatalf("v0.5.29 peer explicit: AMO on %s", got)
	}
	// A v0.5.29 peer whose user blanked the AMO account: 4445 as there.
	apply(`{"name":"ATLAS","sage":{"journalCode":"OD","accountLength":8,"amo":{"account":"","tiers":""}}}`)
	if got := amoAccountInOD(t, db); got != exporter.LegacyAMOAccount {
		t.Fatalf("v0.5.29 peer blank: AMO on %s", got)
	}
	// A current peer that saved a blank AMO: its emitted payload carries
	// sageDefaults, so the blank stays the new default here too.
	current := CompanySettings{Name: "ATLAS", Sage: exporter.DefaultSageConfig(), SageDefaults: sageDefaultsVersion}
	current.Sage.AMO.Account = ""
	payload, err := json.Marshal(current)
	if err != nil {
		t.Fatal(err)
	}
	apply(string(payload))
	if got := amoAccountInOD(t, db); got != "44410000" {
		t.Fatalf("current peer blank: AMO on %s (payload %s)", got, payload)
	}
}

// An install that never saved its company settings: upgraded from v0.5.29
// with payroll data (data older than this version's first start), it keeps
// 4445; a fresh install gets 4441 and keeps it once it has data, also when
// the schema is re-applied by a later version.
func TestSageAMONeverSavedInstall(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	// reopen re-applies the schema (a later version starting); asUpgrade
	// makes it this version's first start on the existing data, as for a
	// v0.5.29 database.
	reopen := func(t *testing.T, dsn string, db *Store, asUpgrade bool) *Store {
		t.Helper()
		if asUpgrade { // as if this version had never started on it
			if _, err := db.db.ExecContext(ctx, `DROP TABLE paie_sage_defaults`); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.db.ExecContext(ctx, `UPDATE paie_schema SET hash = ''`); err != nil {
			t.Fatal(err)
		}
		_ = db.Close()
		next, err := Open(dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = next.Close() })
		return next
	}

	t.Run("fresh install keeps 4441 with data", func(t *testing.T) {
		dsn := pgtest.DSN(t)
		db, err := Open(dsn)
		if err != nil {
			t.Fatal(err)
		}
		if got := amoAccountInOD(t, db); got != "44410000" {
			t.Fatalf("fresh: AMO on %s", got)
		}
		if _, err := db.CreatePeriod(ctx, CreatePeriodInput{Period: "2026-10"}); err != nil {
			t.Fatal(err)
		}
		db = reopen(t, dsn, db, false)
		if got := amoAccountInOD(t, db); got != "44410000" {
			t.Fatalf("fresh install with data after a schema update: AMO on %s", got)
		}
		// A month from before this install (restored or imported backup).
		if _, err := db.db.ExecContext(ctx, `UPDATE payroll_periods SET created_at = '2025-01-01 00:00:00'`); err != nil {
			t.Fatal(err)
		}
		if got := amoAccountInOD(t, db); got != exporter.LegacyAMOAccount {
			t.Fatalf("restored older month, never saved: AMO on %s", got)
		}
	})

	t.Run("upgraded without data is fresh", func(t *testing.T) {
		dsn := pgtest.DSN(t)
		db, err := Open(dsn)
		if err != nil {
			t.Fatal(err)
		}
		db = reopen(t, dsn, db, true)
		if got := amoAccountInOD(t, db); got != "44410000" {
			t.Fatalf("upgraded, no data: AMO on %s", got)
		}
	})

	t.Run("upgraded with payroll data keeps 4445", func(t *testing.T) {
		dsn := pgtest.DSN(t)
		db, err := Open(dsn)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.CreatePeriod(ctx, CreatePeriodInput{Period: "2026-10"}); err != nil {
			t.Fatal(err)
		}
		db = reopen(t, dsn, db, true)
		if got := amoAccountInOD(t, db); got != exporter.LegacyAMOAccount {
			t.Fatalf("upgraded with data: AMO on %s", got)
		}
		// The form shows 44450000; saving it keeps it, also after a later
		// schema update.
		loaded, err := db.GetCompanySettings(ctx)
		if err != nil {
			t.Fatal(err)
		}
		loaded.Name = "ATLAS"
		if _, err := db.SaveCompanySettings(ctx, loaded); err != nil {
			t.Fatal(err)
		}
		db = reopen(t, dsn, db, false)
		if got := amoAccountInOD(t, db); got != exporter.LegacyAMOAccount {
			t.Fatalf("upgraded, saved, schema re-applied: AMO on %s", got)
		}
	})
}

// An upgraded install (4445 by default) emptied by the hidden reset to zero,
// or by the group join that empties the synchronised tables (« repartir »),
// is a fresh install again: 4441. The marker is read-only over MCP SQL.
func TestSageAMOResetAndJoinCountAsFresh(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	if !slicesContains(mcpReadOnlyTables, "paie_sage_defaults") {
		t.Fatal("paie_sage_defaults writable by the MCP SQL write role")
	}
	for _, clear := range []struct {
		name string
		run  func(*Store) error
	}{
		{"reset to zero", func(db *Store) error { return db.ResetToZero(ctx) }},
		{"group join (repartir)", func(db *Store) error {
			_, err := db.ClearForGroupJoin(ctx, "room-test", true)
			return err
		}},
	} {
		dsn := pgtest.DSN(t)
		db, err := Open(dsn)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.CreatePeriod(ctx, CreatePeriodInput{Period: "2026-10"}); err != nil {
			t.Fatal(err)
		}
		// As upgraded from v0.5.29 with data.
		if _, err := db.db.ExecContext(ctx, `UPDATE paie_sage_defaults SET legacy = true`); err != nil {
			t.Fatal(err)
		}
		if got := amoAccountInOD(t, db); got != exporter.LegacyAMOAccount {
			t.Fatalf("%s: setup AMO on %s", clear.name, got)
		}
		if err := clear.run(db); err != nil {
			t.Fatalf("%s: %v", clear.name, err)
		}
		if got := amoAccountInOD(t, db); got != "44410000" {
			t.Fatalf("%s: AMO on %s, want the fresh default", clear.name, got)
		}
		_ = db.Close()
	}
}
