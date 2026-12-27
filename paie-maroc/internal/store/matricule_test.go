package store_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// newHire is a valid employee without matricule (unique CIN / RIB per tag).
func newHire(tag string) payroll.Employee {
	employee := validEmployee(tag, "")
	employee.ID = ""
	return employee
}

func saveScheme(t *testing.T, database *store.Store, scheme store.MatriculeScheme) {
	t.Helper()
	if _, err := database.SaveMatriculeScheme(context.Background(), scheme); err != nil {
		t.Fatalf("SaveMatriculeScheme: %v", err)
	}
}

func TestMatriculeDefaultSchemeNumbersAfterExisting(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	if err := database.Upsert(ctx, validEmployee("EMP-0007", "")); err != nil {
		t.Fatal(err)
	}
	preview, err := database.PeekMatricule(ctx, "SITE-01", "")
	if err != nil || preview.Value != "EMP-0008" || !preview.Editable {
		t.Fatalf("peek = %+v, %v; want EMP-0008 editable", preview, err)
	}
	// Peeking reserves nothing.
	if again, _ := database.PeekMatricule(ctx, "SITE-01", ""); again.Value != "EMP-0008" {
		t.Fatalf("second peek = %s", again.Value)
	}
	created, err := database.CreateEmployee(ctx, newHire("A1"))
	if err != nil || created.ID != "EMP-0008" {
		t.Fatalf("create = %q, %v; want EMP-0008", created.ID, err)
	}
	next, err := database.CreateEmployee(ctx, newHire("A2"))
	if err != nil || next.ID != "EMP-0009" {
		t.Fatalf("create = %q, %v; want EMP-0009", next.ID, err)
	}
}

func TestMatriculePaddingYearAndPerSitePrefixes(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	saveScheme(t, database, store.MatriculeScheme{
		Mode: "auto", Prefix: "M", Separator: "-", SiteSegment: true,
		SiteCodes: map[string]string{"SITE-02": "TNG"}, YearSegment: true, Width: 6, Start: 41, AllowEdit: true,
	})
	cases := []struct {
		site, hire, want string
	}{
		{"SITE-01", "2025-03-01", "M-SITE-01-2025-000041"},
		{"SITE-01", "2025-06-01", "M-SITE-01-2025-000042"},
		{"SITE-02", "2025-06-01", "M-TNG-2025-000041"}, // own counter per site
		{"SITE-01", "2026-01-05", "M-SITE-01-2026-000041"},
	}
	for i, c := range cases {
		hire := newHire(fmt.Sprintf("P%d", i))
		hire.SiteID, hire.HireDate = c.site, c.hire
		created, err := database.CreateEmployee(ctx, hire)
		if err != nil || created.ID != c.want {
			t.Fatalf("case %d: got %q, %v; want %s", i, created.ID, err, c.want)
		}
	}
	// Width is a minimum: numbers past it grow instead of being cut.
	scheme := store.MatriculeScheme{Mode: "auto", Prefix: "X", Width: 2, Start: 99}
	prefix := scheme.RenderPrefix("SITE-01", "", time.Now())
	if id, _ := scheme.Render(prefix, 100); id != "X100" {
		t.Fatalf("render = %s, want X100", id)
	}
	if id, _ := scheme.Render(prefix, 7); id != "X07" {
		t.Fatalf("render = %s, want X07", id)
	}
}

func TestMatriculeTooLongIsRefused(t *testing.T) {
	scheme := store.MatriculeScheme{Mode: "auto", Prefix: "ABCDEFGHIJKL", Separator: "-", SiteSegment: true,
		SiteCodes: map[string]string{"SITE-01": "MMMMMMMMMMMM"}, YearSegment: true, Width: 9, Start: 1}
	if _, err := scheme.Render(scheme.RenderPrefix("SITE-01", "", time.Now()), 1); err == nil {
		t.Fatal("a 40-character matricule must be refused")
	}
}

func TestMatriculeManualOverrideAndCollision(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	existing := validEmployee("EMP-0001", "")
	if err := database.Upsert(ctx, existing); err != nil {
		t.Fatal(err)
	}
	// Typed matricule (scheme editable): kept as is.
	typed := newHire("M1")
	typed.ID = "CHAUF-12"
	created, err := database.CreateEmployee(ctx, typed)
	if err != nil || created.ID != "CHAUF-12" {
		t.Fatalf("manual override = %q, %v", created.ID, err)
	}
	// Typed matricule already used: refused, the existing record untouched.
	clash := newHire("M2")
	clash.ID, clash.FirstName = "EMP-0001", "Intrus"
	_, err = database.CreateEmployee(ctx, clash)
	var taken *store.ErrMatriculeTaken
	if !errors.As(err, &taken) || !strings.HasPrefix(err.Error(), "id: ") {
		t.Fatalf("collision err = %v; want ErrMatriculeTaken with id field", err)
	}
	stored, err := database.GetEmployee(ctx, "EMP-0001")
	if err != nil || stored.FirstName != existing.FirstName {
		t.Fatalf("existing record changed: %+v, %v", stored, err)
	}
	// Not editable: the typed value is ignored and the scheme numbers it.
	saveScheme(t, database, store.MatriculeScheme{Mode: "auto", Prefix: "EMP", Separator: "-", Width: 4, Start: 1, AllowEdit: false})
	forced := newHire("M3")
	forced.ID = "WHATEVER"
	created, err = database.CreateEmployee(ctx, forced)
	if err != nil || created.ID != "EMP-0002" {
		t.Fatalf("non-editable scheme = %q, %v; want EMP-0002", created.ID, err)
	}
	// Manual mode: an empty matricule is refused.
	saveScheme(t, database, store.MatriculeScheme{Mode: "manual", Width: 4, Start: 1})
	if _, err := database.CreateEmployee(ctx, newHire("M4")); err == nil || !strings.HasPrefix(err.Error(), "id: ") {
		t.Fatalf("manual mode without matricule: err = %v", err)
	}
	if preview, err := database.PeekMatricule(ctx, "SITE-01", ""); err != nil || preview.Value != "" || preview.Mode != "manual" {
		t.Fatalf("manual peek = %+v, %v", preview, err)
	}
}

func TestMatriculeSkipsNumbersTakenAfterCounterStarted(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	if created, err := database.CreateEmployee(ctx, newHire("S1")); err != nil || created.ID != "EMP-0001" {
		t.Fatalf("first = %q, %v", created.ID, err)
	}
	// Arrives by sync / import / manual entry, outside the counter.
	if err := database.Upsert(ctx, validEmployee("EMP-0002", "")); err != nil {
		t.Fatal(err)
	}
	if created, err := database.CreateEmployee(ctx, newHire("S2")); err != nil || created.ID != "EMP-0003" {
		t.Fatalf("after taken number = %q, %v; want EMP-0003", created.ID, err)
	}
}

func TestMatriculeConcurrentCreationsGetDistinctNumbers(t *testing.T) {
	dsn := pgtest.DSN(t)
	// Two stores = two connections, as two users on the same database.
	var stores []*store.Store
	for i := 0; i < 2; i++ {
		database, err := store.Open(dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = database.Close() })
		stores = append(stores, database)
	}
	const perStore = 6
	ids := make(chan string, 2*perStore)
	errs := make(chan error, 2*perStore)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for s, database := range stores {
		wg.Add(1)
		go func(s int, database *store.Store) {
			defer wg.Done()
			<-start
			for i := 0; i < perStore; i++ {
				created, err := database.CreateEmployee(context.Background(), newHire(fmt.Sprintf("C%d-%d", s, i)))
				if err != nil {
					errs <- err
					continue
				}
				ids <- created.ID
			}
		}(s, database)
	}
	close(start)
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Errorf("concurrent create: %v", err)
	}
	seen := map[string]bool{}
	for id := range ids {
		if seen[id] {
			t.Fatalf("matricule %s given twice", id)
		}
		seen[id] = true
	}
	if len(seen) != 2*perStore {
		t.Fatalf("got %d matricules, want %d", len(seen), 2*perStore)
	}
	for n := 1; n <= 2*perStore; n++ {
		if id := fmt.Sprintf("EMP-%04d", n); !seen[id] {
			t.Errorf("missing %s (numbers must stay contiguous)", id)
		}
	}
}

func TestMatriculeSchemeValidation(t *testing.T) {
	database := openStore(t)
	for _, scheme := range []store.MatriculeScheme{
		{Mode: "bogus", Width: 4, Start: 1},
		{Mode: "auto", Prefix: "-EMP", Width: 4, Start: 1},
		{Mode: "auto", Prefix: "EMP", Separator: "#", Width: 4, Start: 1},
		{Mode: "auto", Width: 0, Start: 1},
		{Mode: "auto", Width: 4, Start: 0},
		{Mode: "auto", Width: 4, Start: 1, InstallationCode: "TOO-LONG"},
	} {
		if _, err := database.SaveMatriculeScheme(context.Background(), scheme); err == nil {
			t.Errorf("scheme %+v accepted", scheme)
		}
	}
	saved, err := database.SaveMatriculeScheme(context.Background(), store.MatriculeScheme{Mode: " AUTO ", Prefix: " emp ", Separator: "/", InstallationCode: "ca1", Width: 3, Start: 5})
	if err != nil || saved.Mode != "auto" || saved.Prefix != "EMP" || saved.InstallationCode != "CA1" {
		t.Fatalf("normalised = %+v, %v", saved, err)
	}
	if got, _ := database.GetMatriculeScheme(context.Background()); got.Prefix != "EMP" || got.Width != 3 {
		t.Fatalf("reloaded = %+v", got)
	}
}

func TestMatriculeInstallationCodeSeparatesNamespaces(t *testing.T) {
	// Two installations of a sync group, both allowed to create for SITE-01.
	scheme := store.MatriculeScheme{Mode: "auto", Prefix: "EMP", Separator: "-", SiteSegment: true, Width: 4, Start: 1}
	hq, site := scheme, scheme
	hq.InstallationCode, site.InstallationCode = "HQ", "CA"
	now := time.Now()
	a, _ := hq.Render(hq.RenderPrefix("SITE-01", "", now), 1)
	b, _ := site.Render(site.RenderPrefix("SITE-01", "", now), 1)
	if a == b || a != "EMP-SITE-01-HQ-0001" {
		t.Fatalf("namespaces collide: %s / %s", a, b)
	}
}

func TestImportCSVNumbersRowsWithoutMatricule(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	if err := database.Upsert(ctx, validEmployee("EMP-0004", "")); err != nil {
		t.Fatal(err)
	}
	a, b := validEmployee("I1", ""), validEmployee("I2", "")
	csvText := "matricule;prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad\n" +
		fmt.Sprintf(";Sara;Idrissi;%s;;%s;26;0;5000\n", a.CIN, a.RIB) +
		fmt.Sprintf("KEEP-1;Omar;Tazi;%s;;%s;26;0;6000\n", b.CIN, b.RIB)
	stats, err := database.ImportCSV(ctx, strings.NewReader(csvText))
	if err != nil || stats.Imported != 2 {
		t.Fatalf("import = %+v, %v", stats, err)
	}
	if _, err := database.GetEmployee(ctx, "EMP-0005"); err != nil {
		t.Fatalf("row without matricule not numbered EMP-0005: %v", err)
	}
	if _, err := database.GetEmployee(ctx, "KEEP-1"); err != nil {
		t.Fatalf("given matricule not kept: %v", err)
	}
	// Importing the same file again updates the same people (matched by CIN).
	stats, err = database.ImportCSV(ctx, strings.NewReader(csvText))
	if err != nil || stats.Imported != 2 {
		t.Fatalf("re-import = %+v, %v", stats, err)
	}
	if page, err := database.List(ctx, "", "", 50); err != nil || len(page.Items) != 3 {
		t.Fatalf("re-import duplicated people: %d rows, %v", len(page.Items), err)
	}
	if _, err := database.GetEmployee(ctx, "EMP-0006"); err == nil {
		t.Fatal("re-import numbered a duplicate EMP-0006")
	}
	// Manual numbering: a row without matricule is rejected, the rest imported.
	saveScheme(t, database, store.MatriculeScheme{Mode: "manual", Width: 4, Start: 1})
	c := validEmployee("I3", "")
	stats, err = database.ImportCSV(ctx, strings.NewReader("prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad\n"+
		fmt.Sprintf("Lina;Amrani;%s;;%s;26;0;5000\n", c.CIN, c.RIB)))
	if err != nil || stats.Imported != 0 || stats.Rejected != 1 {
		t.Fatalf("manual import = %+v, %v", stats, err)
	}
}

func TestImportCSVNumbersInHireDateOrder(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	rows := []struct{ tag, first, last, hire string }{
		{"H1", "Zineb", "Berrada", "2021-03-01"}, // 3rd
		{"H2", "Omar", "Tazi", ""},               // unknown hire date: last
		{"H3", "Sara", "Idrissi", "15/06/2010"},  // oldest: 1st
		{"H4", "Ali", "Berrada", "2021-03-01"},   // same date, same name: first name decides (2nd)
	}
	var csvText strings.Builder
	csvText.WriteString("matricule;prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad;Date d'embauche\n")
	byCIN := map[string]string{}
	for _, row := range rows {
		e := validEmployee(row.tag, "")
		byCIN[e.CIN] = row.tag
		fmt.Fprintf(&csvText, ";%s;%s;%s;;%s;26;0;5000;%s\n", row.first, row.last, e.CIN, e.RIB, row.hire)
	}
	stats, err := database.ImportCSV(ctx, strings.NewReader(csvText.String()))
	if err != nil || stats.Imported != 4 {
		t.Fatalf("import = %+v, %v", stats, err)
	}
	want := map[string]string{"EMP-0001": "H3", "EMP-0002": "H4", "EMP-0003": "H1", "EMP-0004": "H2"}
	for id, tag := range want {
		got, err := database.GetEmployee(ctx, id)
		if err != nil || byCIN[got.CIN] != tag {
			t.Fatalf("%s = %s (%v), want %s", id, byCIN[got.CIN], err, tag)
		}
	}
	if got, _ := database.GetEmployee(ctx, "EMP-0001"); got.HireDate != "2010-06-15" {
		t.Fatalf("hire date not imported: %q", got.HireDate)
	}
}
