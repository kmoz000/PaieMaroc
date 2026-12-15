package store_test

import (
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestStoreUpsertAndKeysetPagination(t *testing.T) {
	t.Parallel()

	database, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer database.Close()
	ctx := context.Background()
	for index := 1; index <= 3; index++ {
		employee := validEmployee(fmt.Sprintf("EMP-%03d", index), fmt.Sprintf("%09d", index))
		if err := database.Upsert(ctx, employee); err != nil {
			t.Fatalf("Upsert() error = %v", err)
		}
	}
	first, err := database.List(ctx, "", "", 2)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(first.Items) != 2 || first.NextCursor != "EMP-002" || first.Total != 3 {
		t.Fatalf("first page = %+v", first)
	}
	second, err := database.List(ctx, first.NextCursor, "", 2)
	if err != nil {
		t.Fatalf("List(second) error = %v", err)
	}
	if len(second.Items) != 1 || second.Items[0].ID != "EMP-003" {
		t.Fatalf("second page = %+v", second)
	}
}

func TestImportCSVStreamsValidRows(t *testing.T) {
	t.Parallel()

	database, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer database.Close()
	csv := strings.Join([]string{
		"matricule;prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad;exonere_mad;avance_mad",
		"EMP-001;Amine;Alaoui;AB123456;168764720;011780000012345678901296;26;2;8000,50;0;500",
		"EMP-002;Sara;Bennani;BAD;765432103;022780000098765432109876;26;0;9000;0;0",
	}, "\n")
	stats, err := database.ImportCSV(context.Background(), strings.NewReader(csv))
	if err != nil {
		t.Fatalf("ImportCSV() error = %v", err)
	}
	if stats.Imported != 1 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestImportCSVForPeriodUpdatesRegisterAndMonth(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	csv := strings.Join([]string{
		"matricule;prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad;exonere_mad;avance_mad",
		"EMP-001;Amine;Alaoui;AB123456;168764720;011780000012345678901296;26;2;8000;0;500",
	}, "\n")
	stats, err := database.ImportCSVForPeriod(ctx, "2026-10", strings.NewReader(csv))
	if err != nil {
		t.Fatalf("ImportCSVForPeriod() error = %v", err)
	}
	page, err := database.ListPeriodEmployees(ctx, "2026-10", "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Imported != 1 || len(page.Items) != 1 || page.Items[0].AdvanceCentimes != 50_000 {
		t.Fatalf("stats = %+v, page = %+v", stats, page)
	}
}

// validEmployee returns a valid employee whose CIN and RIB are unique per id
// (EMP-001 keeps the historical fixture values used by CSV tests).
func validEmployee(id, cnss string) payroll.Employee {
	cin, rib := "AB123456", "011780000012345678901296"
	if id != "EMP-001" {
		sum := crc32.ChecksumIEEE([]byte(id))
		cin = fmt.Sprintf("AB%06d", sum%1_000_000)
		first := fmt.Sprintf("011780%016d", sum)
		key, _ := exporter.RIBKey(first)
		rib = first + key
	}
	return payroll.Employee{
		ID: id, FirstName: "Amine", LastName: "Alaoui", CIN: cin, CNSS: cnss,
		RIB: rib, DaysWorked: 26, GrossCentimes: 800_000,
	}
}

func TestDeleteUnknownEmployeeReportsNotFound(t *testing.T) {
	t.Parallel()
	database, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := database.Delete(context.Background(), "NOPE-404"); err == nil {
		t.Fatal("Delete(unknown) = nil, want salarié introuvable")
	}
}

// SQLite's LIKE had no escape character: a search ending in a backslash is a
// plain search, not an error.
func TestSearchTreatsBackslashLiterally(t *testing.T) {
	t.Parallel()
	database, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	ctx := context.Background()
	if err := database.Upsert(ctx, validEmployee("EMP-001", "168764720")); err != nil {
		t.Fatal(err)
	}
	if page, err := database.List(ctx, "", `EMP\`, 10); err != nil || len(page.Items) != 0 {
		t.Fatalf("List(backslash) = %d / %v", len(page.Items), err)
	}
	if page, err := database.List(ctx, "", "emp-0", 10); err != nil || len(page.Items) != 1 {
		t.Fatalf("List(lowercase prefix) = %d / %v", len(page.Items), err)
	}
}

// Deleting an employee with recorded payslips is refused with a French message,
// not the raw PostgreSQL foreign-key error (SQLSTATE 23503).
func TestDeleteEmployeeWithPayrollHistoryIsRefusedClearly(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	if err := database.Upsert(ctx, validEmployee("EMP-001", "168764720")); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	// EMP-003 is created after the month: it has no payroll entry and can go.
	if err := database.Upsert(ctx, validEmployee("EMP-003", "")); err != nil {
		t.Fatal(err)
	}
	if err := database.Delete(ctx, "EMP-003"); err != nil {
		t.Fatalf("employee without payroll history not deleted: %v", err)
	}
	err := database.Delete(ctx, "EMP-001")
	if !errors.Is(err, store.ErrEmployeeHasPayroll) {
		t.Fatalf("Delete error = %v, want ErrEmployeeHasPayroll", err)
	}
	if strings.Contains(err.Error(), "SQLSTATE") || !strings.Contains(err.Error(), "date de sortie") {
		t.Fatalf("Delete error not user-facing: %v", err)
	}
	if _, err := database.GetEmployee(ctx, "EMP-001"); err != nil {
		t.Fatalf("refused delete removed the employee: %v", err)
	}
}

// An employee saved before the CNSS key check (wrong key) must still load and
// calculate: only the save-time check (app layer) refuses the key.
func TestLegacyWrongCNSSKeyStillListsAndCalculates(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	if err := database.Upsert(ctx, validEmployee("EMP-001", "168764721")); err != nil {
		t.Fatalf("store refuses a legacy CNSS key: %v", err)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	page, err := database.ListPeriodEmployees(ctx, "2026-10", "", "", 50)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("ListPeriodEmployees = %+v, %v", page, err)
	}
	if _, issues := payroll.CalculateBatch(page.Items); len(issues) != 0 {
		t.Fatalf("legacy CNSS key blocks the payroll: %+v", issues)
	}
}

func TestImportCSVAcceptsRealCNSSNumbers(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	header := "matricule;prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad"
	body := strings.Join([]string{header,
		"EMP-001;Amine;Alaoui;AB123456;168764720;011780000012345678901296;26;0;8000",
		"EMP-002;Sara;Bennani;AB654321;168764721;011780000012345678901296;26;0;8000",
		"EMP-003;Omar;Tazi;AB111111;999999999;011780000012345678901296;26;0;8000",
		"EMP-004;Nora;Fassi;AB222222;12345;011780000012345678901296;26;0;8000",
	}, "\n")
	imports := map[string]func() (store.ImportStats, error){
		"register": func() (store.ImportStats, error) { return database.ImportCSV(ctx, strings.NewReader(body)) },
		"period": func() (store.ImportStats, error) {
			return database.ImportCSVForPeriod(ctx, "2026-10", strings.NewReader(body))
		},
	}
	for name, run := range imports {
		stats, err := run()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		// Any 9-digit number is accepted; a malformed one is still rejected.
		if stats.Imported != 3 || stats.Rejected != 1 || len(stats.Errors) != 1 || !strings.HasPrefix(stats.Errors[0], "ligne 5: cnss:") {
			t.Fatalf("%s: stats = %+v", name, stats)
		}
	}
	if _, err := database.GetEmployee(ctx, "EMP-002"); err != nil {
		t.Fatal("EMP-002 (real 9-digit CNSS) not imported")
	}
}

func TestDeleteSiteRefusesSiteWithEmployees(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	if _, err := database.SaveSite(ctx, store.Site{ID: "SITE-02", Name: "Agadir", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"EMP-001", "EMP-002"} {
		employee := validEmployee(id, "")
		employee.SiteID = "SITE-02"
		if err := database.Upsert(ctx, employee); err != nil {
			t.Fatal(err)
		}
	}
	err := database.DeleteSite(ctx, "site-02")
	var refused *store.SiteHasEmployeesError
	if !errors.As(err, &refused) || refused.Count != 2 ||
		err.Error() != "Ce site a encore 2 salarié(s) : déplacez-les ou supprimez-les d'abord." {
		t.Fatalf("DeleteSite() error = %v", err)
	}
	if _, err := database.SiteByID(ctx, "SITE-02"); err != nil {
		t.Fatalf("site deleted despite its employees: %v", err)
	}
	for _, id := range []string{"EMP-001", "EMP-002"} {
		employee := validEmployee(id, "")
		employee.SiteID = "SITE-01"
		if err := database.Upsert(ctx, employee); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.DeleteSite(ctx, "SITE-02"); err != nil {
		t.Fatalf("DeleteSite() after moving employees: %v", err)
	}
	if _, err := database.SiteByID(ctx, "SITE-02"); err == nil {
		t.Fatal("empty site not deleted")
	}
}
