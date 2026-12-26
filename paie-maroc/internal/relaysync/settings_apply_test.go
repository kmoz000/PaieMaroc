package relaysync

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// settingsApplyStore opens a store with a senior employee in a draft month,
// and a direct connection to the same database.
func settingsApplyStore(t *testing.T) (*store.Store, *pgx.Conn) {
	t.Helper()
	if !pgAvailable {
		t.Skip("PostgreSQL de test non configuré (PAIEMAROC_PG_BIN)")
	}
	ctx := context.Background()
	dsn := pgtest.DSN(t)
	db, err := store.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	senior := payroll.Employee{ID: "EMP-0009", FirstName: "Karim", LastName: "Tazi", CIN: "AB111222", CNSS: "111222333",
		DaysWorked: 26, HireDate: "2018-01-01", BaseSalaryCentimes: 500_000, SiteID: "SITE-01"}
	if err := db.Upsert(ctx, senior); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-12"}); err != nil {
		t.Fatal(err)
	}
	return db, conn
}

func draftGross(t *testing.T, conn *pgx.Conn) int64 {
	t.Helper()
	var gross int64
	if err := conn.QueryRow(context.Background(), `SELECT gross_centimes FROM payroll_entries WHERE period = '2026-12' AND employee_id = 'EMP-0009'`).Scan(&gross); err != nil {
		t.Fatal(err)
	}
	return gross
}

// settings.save received from the group: applied with its fiches, the
// draft month recomputed once the apply returns; a failure on the fiches
// is a quarantined *Fault and leaves the settings as they were.
func TestSettingsApplyAtomicAndDraftsRecomputed(t *testing.T) {
	ctx := context.Background()
	author := Member{Kid: "owner", Role: RoleAdmin, Sites: "*", Kind: InstallMain}

	db, conn := settingsApplyStore(t)
	before := draftGross(t, conn)
	settings, _ := db.GetCompanySettings(ctx)
	settings.SeniorityBonusOff = true
	change, _ := NewChange(KindSettingsSave, "*", settings)
	if err := (StoreApplier{Target: db}).Apply(ctx, author, change); err != nil {
		t.Fatal(err)
	}
	if after := draftGross(t, conn); after >= before {
		t.Fatalf("draft month not recomputed after the apply: %d -> %d", before, after)
	}

	failing, conn := settingsApplyStore(t)
	for _, statement := range []string{
		`CREATE FUNCTION refuse_employee_update() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refus de test'; END $$`,
		`CREATE TRIGGER refuse_employee_update BEFORE UPDATE ON employees FOR EACH ROW EXECUTE FUNCTION refuse_employee_update()`,
	} {
		if _, err := conn.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	settings, _ = failing.GetCompanySettings(ctx)
	settings.SeniorityBonusOff, settings.City = true, "Agadir"
	change, _ = NewChange(KindSettingsSave, "*", settings)
	err := (StoreApplier{Target: failing}).Apply(ctx, author, change)
	var fault *Fault
	if !errors.As(err, &fault) || fault.Code != FaultApplyRefused {
		t.Fatalf("failed apply: %v", err)
	}
	if count, _ := failing.CountQuarantinedChanges(ctx); count != 1 {
		t.Fatalf("quarantined %d", count)
	}
	if got, _ := failing.GetCompanySettings(ctx); got.SeniorityBonusOff || got.City == "Agadir" {
		t.Fatalf("settings applied without their fiches: off %v city %q", got.SeniorityBonusOff, got.City)
	}
}
