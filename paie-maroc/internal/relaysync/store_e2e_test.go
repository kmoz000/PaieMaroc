package relaysync

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

var pgAvailable bool

// TestMain starts a throwaway PostgreSQL only when one is configured; the
// crypto and engine tests do not need it.
func TestMain(m *testing.M) {
	for _, name := range []string{"PAIEMAROC_PG_BIN", "PAIEMAROC_PG_ARCHIVE", "PAIEMAROC_TEST_PG_DSN"} {
		if strings.TrimSpace(os.Getenv(name)) != "" {
			pgAvailable = true
		}
	}
	if !pgAvailable && pgserver.FindArchive() != "" {
		pgAvailable = true
	}
	if !pgAvailable {
		os.Exit(m.Run())
	}
	os.Exit(pgtest.Main(m))
}

func openStore(t *testing.T) *store.Store {
	t.Helper()
	if !pgAvailable {
		t.Skip("PostgreSQL de test non configuré (PAIEMAROC_PG_BIN)")
	}
	database, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return database
}

// Two real databases synchronised through the fake relay: the owner's
// changes land in the twin's tables, and the cursor/outbox live in PostgreSQL.
func TestStoreToStoreSync(t *testing.T) {
	ctx := context.Background()
	relay := newFakeRelay(t)
	ownerDB, twinDB := openStore(t), openStore(t)
	options := func(db *store.Store) Options {
		return Options{Protocol: 1, ConfigPath: ConfigPath(t.TempDir()), State: StoreState{db}, Applier: StoreApplier{Target: db}}
	}
	owner, err := CreateGroup(ctx, options(ownerDB), relay.server.URL, "Société", "Siège")
	if err != nil {
		t.Fatal(err)
	}
	employee := payroll.Employee{
		ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456", CNSS: "123456784",
		RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000, SiteID: "SITE-01",
	}
	if err := ownerDB.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	settings := store.CompanySettings{Name: "Valori SARL", City: "Casablanca"}
	period := store.CreatePeriodInput{Period: "2026-11"}
	if _, err := ownerDB.CreatePeriod(ctx, period); err != nil {
		t.Fatal(err)
	}
	employee.DaysWorked = 20
	changes := []Change{}
	for _, c := range []struct {
		kind, site string
		data       any
	}{
		{KindSettingsSave, "*", settings},
		{KindSiteSave, "SITE-02", SiteData{ID: "SITE-02", Name: "Tanger", Enabled: true}},
		{KindEmployeeSave, "SITE-01", employee},
		{KindPeriodCreate, "*", period},
		{KindPeriodEmployeeSave, "SITE-01", PeriodEmployee{Period: "2026-11", Employee: employee}},
		{KindNavetteSave, "SITE-01", NavetteData{SiteID: "SITE-01", Month: "2026-11", Entries: []store.NavetteEntry{{EmployeeID: "EMP-0001", Day: 3, Code: "CGE"}}}},
	} {
		change, err := NewChange(c.kind, c.site, c.data)
		if err != nil {
			t.Fatal(err)
		}
		changes = append(changes, change)
	}
	if err := owner.Enqueue(ctx, changes...); err != nil {
		t.Fatal(err)
	}
	if err := owner.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if pending, _ := ownerDB.CountRelayOutbox(ctx, relay.room); pending != 0 {
		t.Fatalf("owner outbox %d", pending)
	}
	token, _, err := owner.IssueToken(ctx, "", RolePaie, nil, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	twin, err := JoinGroup(ctx, options(twinDB), token, "Site 2")
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if err := twin.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if status := twin.Status(ctx); status.Skipped != 0 || status.LastError != "" {
		t.Fatalf("twin apply errors: %+v", status)
	}
	got, err := twinDB.GetEmployee(ctx, "EMP-0001")
	if err != nil || got.LastName != "Idrissi" || got.RIB != employee.RIB {
		t.Fatalf("employee not synced: %+v %v", got, err)
	}
	if synced, _ := twinDB.GetCompanySettings(ctx); synced.Name != "Valori SARL" {
		t.Fatalf("settings not synced: %+v", synced)
	}
	if site, err := twinDB.SiteByID(ctx, "SITE-02"); err != nil || site.Name != "Tanger" {
		t.Fatalf("site not synced: %+v %v", site, err)
	}
	if _, err := twinDB.GetPeriod(ctx, "2026-11"); err != nil {
		t.Fatalf("period not synced: %v", err)
	}
	rows, err := twinDB.ListNavette(ctx, "SITE-01", "2026-11")
	if err != nil || len(rows) == 0 || rows[0].Days[3] != "CGE" {
		t.Fatalf("navette not synced: %+v %v", rows, err)
	}
	page, err := twinDB.ListPeriodEmployees(ctx, "2026-11", "", "", 10)
	if err != nil || len(page.Items) != 1 || page.Items[0].DaysWorked != 20 {
		t.Fatalf("period employee not synced: %+v %v", page.Items, err)
	}
	if seq, _, _, _ := twinDB.RelayCursor(ctx, relay.room); seq != relay.head.Seq {
		t.Fatalf("twin cursor %d, head %d", seq, relay.head.Seq)
	}
}
