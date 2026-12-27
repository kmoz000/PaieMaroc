package store_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func addSite(t *testing.T, database *store.Store, id, name string) {
	t.Helper()
	if _, err := database.SaveSite(context.Background(), store.Site{ID: id, Name: name, Enabled: true}); err != nil {
		t.Fatalf("SaveSite(%s): %v", id, err)
	}
}

// Mixed sites, rows without matricule numbered per site prefix in hire-date
// order, an unknown site refusing only its row, and an idempotent re-import.
func TestImportCSVSiteColumnMixedSitesAndReimport(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	addSite(t, database, "SITE-02", "Agadir Église")
	saveScheme(t, database, store.MatriculeScheme{Mode: "auto", Prefix: "M", Separator: "-", SiteSegment: true,
		SiteCodes: map[string]string{"SITE-01": "CAS", "SITE-02": "AGA"}, Width: 3, Start: 1, AllowEdit: true})
	rows := []struct{ tag, site, hire string }{
		{"S1", "agadir eglise", "2020-01-01"}, // by name, case and accents folded
		{"S2", "", "2019-01-01"},              // default site
		{"S3", " site-02 ", "2015-05-05"},     // by code, trimmed
		{"S4", "Rabat", "2018-01-01"},         // unknown: refused
		{"S5", "SITE-01", "2010-01-01"},
	}
	var text strings.Builder
	text.WriteString("prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad;Site;Date d'embauche\n")
	cinOf := map[string]string{}
	for _, row := range rows {
		e := validEmployee(row.tag, "")
		cinOf[row.tag] = e.CIN
		fmt.Fprintf(&text, "Ali;%s;%s;;%s;26;0;5000;%s;%s\n", row.tag, e.CIN, e.RIB, row.site, row.hire)
	}
	stats, err := database.ImportCSV(ctx, strings.NewReader(text.String()))
	if err != nil || stats.Imported != 4 || stats.Rejected != 1 {
		t.Fatalf("import = %+v, %v", stats, err)
	}
	if len(stats.Errors) != 1 || !strings.Contains(stats.Errors[0], "ligne 5") || !strings.Contains(stats.Errors[0], "« Rabat »") {
		t.Fatalf("unknown site error = %v", stats.Errors)
	}
	want := map[string]struct{ tag, site string }{
		"M-AGA-001": {"S3", "SITE-02"}, "M-AGA-002": {"S1", "SITE-02"},
		"M-CAS-001": {"S5", "SITE-01"}, "M-CAS-002": {"S2", "SITE-01"},
	}
	for id, w := range want {
		got, err := database.GetEmployee(ctx, id)
		if err != nil || got.CIN != cinOf[w.tag] || got.SiteID != w.site {
			t.Fatalf("%s = %s/%s (%v), want %s/%s", id, got.LastName, got.SiteID, err, w.tag, w.site)
		}
	}
	stats, err = database.ImportCSV(ctx, strings.NewReader(text.String()))
	if err != nil || stats.Imported != 4 {
		t.Fatalf("re-import = %+v, %v", stats, err)
	}
	if page, _ := database.List(ctx, "", "", 50); len(page.Items) != 4 {
		t.Fatalf("re-import duplicated people: %d rows", len(page.Items))
	}
}

// An export re-imported into an empty base gives the same employees, sites,
// matricules and hire dates.
func TestEmployeesCSVExportImportRoundTrip(t *testing.T) {
	source := openStore(t)
	ctx := context.Background()
	addSite(t, source, "SITE-02", "Tanger")
	for i, site := range []string{"SITE-01", "SITE-02", "SITE-02"} {
		e := validEmployee(fmt.Sprintf("RT-%d", i+1), "")
		e.SiteID, e.HireDate = site, fmt.Sprintf("201%d-0%d-1%d", i, i+1, i)
		if err := source.Upsert(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	var exported bytes.Buffer
	if n, err := source.WriteEmployeesCSV(ctx, &exported, nil); err != nil || n != 3 {
		t.Fatalf("export = %d, %v", n, err)
	}
	target := openStore(t)
	addSite(t, target, "SITE-02", "Tanger")
	if stats, err := target.ImportCSV(ctx, bytes.NewReader(exported.Bytes())); err != nil || stats.Imported != 3 || stats.Rejected != 0 {
		t.Fatalf("import = %+v, %v", stats, err)
	}
	before, _ := source.List(ctx, "", "", 50)
	for _, e := range before.Items {
		got, err := target.GetEmployee(ctx, e.ID)
		if err != nil || got.SiteID != e.SiteID || got.HireDate != e.HireDate || got.CIN != e.CIN || got.RIB != e.RIB ||
			got.LastName != e.LastName || got.GrossCentimes != e.GrossCentimes {
			t.Fatalf("%s: got %+v (%v), want %+v", e.ID, got, err, e)
		}
	}
}

// A row for a site this poste does not manage is refused, and an import
// never moves a registered employee (same CIN) to another site.
func TestImportCSVRefusesForeignSiteAndSiteMove(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	addSite(t, database, "SITE-02", "Tanger")
	stay := validEmployee("MV-1", "")
	stay.SiteID = "SITE-01"
	if err := database.Upsert(ctx, stay); err != nil {
		t.Fatal(err)
	}
	other := validEmployee("MV-2", "")
	text := "prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad;Site\n" +
		fmt.Sprintf("Ali;Moved;%s;;%s;26;0;5000;SITE-02\n", stay.CIN, stay.RIB) +
		fmt.Sprintf("Ali;Foreign;%s;;%s;26;0;5000;SITE-02\n", other.CIN, other.RIB)
	stats, err := database.ImportCSV(store.WithImportSites(ctx, []string{"SITE-01"}), strings.NewReader(text))
	if err != nil || stats.Imported != 0 || stats.Rejected != 2 {
		t.Fatalf("import = %+v, %v", stats, err)
	}
	joined := strings.Join(stats.Errors, " | ")
	if !strings.Contains(joined, "ligne 2") || !strings.Contains(joined, "« Changer de site »") ||
		!strings.Contains(joined, "ligne 3") || !strings.Contains(joined, "n'est pas géré par ce poste") {
		t.Fatalf("errors = %s", joined)
	}
	if got, _ := database.GetEmployee(ctx, "MV-1"); got.SiteID != "SITE-01" || got.LastName == "Moved" {
		t.Fatalf("registered employee moved: %+v", got.SiteID)
	}
	// Every site managed: the move is still refused, the new row imported.
	stats, _ = database.ImportCSV(ctx, strings.NewReader(text))
	if stats.Imported != 1 || stats.Rejected != 1 {
		t.Fatalf("import on a poste managing every site = %+v", stats)
	}
}
