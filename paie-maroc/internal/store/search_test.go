package store

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
)

func searchStore(t *testing.T) *Store {
	t.Helper()
	database, err := Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	ctx := context.Background()
	people := []payroll.Employee{
		{ID: "AT-0018", FirstName: "Lina", LastName: "Benjelloun", CIN: "BE152487", CNSS: "168764720", SiteID: "SITE-01", JobTitle: "Comptable"},
		{ID: "AT-0024", FirstName: "Yassine", LastName: "El Mansouri", CIN: "BK652143", CNSS: "123456784", SiteID: "SITE-02", JobTitle: "Développeur"},
		{ID: "AT-0031", FirstName: "Salma", LastName: "Alaoui", CIN: "AB782145", CNSS: "987654326", SiteID: "SITE-01", JobTitle: "Chargée RH"},
		{ID: "AT-0040", FirstName: "Hélène", LastName: "Éloïse-Aït", CIN: "CD100200", CNSS: "", SiteID: "SITE-02", JobTitle: "Assistante"},
		{ID: "X_1", FirstName: "Under", LastName: "Score", CIN: "EF100200", SiteID: "SITE-01"},
		{ID: "X91", FirstName: "Other", LastName: "Score", CIN: "EF100201", SiteID: "SITE-01"},
	}
	for i, employee := range people {
		first := fmt.Sprintf("011780%016d", i+1)
		key, _ := exporter.RIBKey(first)
		employee.RIB, employee.DaysWorked, employee.GrossCentimes = first+key, 26, 500_000
		if err := database.Upsert(ctx, employee); err != nil {
			t.Fatal(err)
		}
	}
	return database
}

func hitIDs(page SearchPage) string {
	ids := make([]string, len(page.Items))
	for i, hit := range page.Items {
		ids[i] = hit.ID
	}
	return strings.Join(ids, ",")
}

func TestSearchEmployeesMatchesNamesIdentifiersAndAccents(t *testing.T) {
	database := searchStore(t)
	ctx := context.Background()
	check := func(query string, options SearchOptions, want string) {
		t.Helper()
		page, err := database.SearchEmployees(ctx, query, options)
		if err != nil {
			t.Fatalf("%q: %v", query, err)
		}
		if got := hitIDs(page); got != want {
			t.Fatalf("%q %+v = %s, want %s", query, options, got, want)
		}
	}
	all := SearchOptions{MatchIdentifiers: true}
	check("benj", all, "AT-0018")
	check("LINA BENJ", all, "AT-0018")
	check("mansouri", all, "AT-0024") // second word of a compound name
	check("helene", all, "AT-0040")   // accents ignored both ways
	check("Éloïse", all, "AT-0040")
	check("ait", all, "AT-0040")
	check("dévelop", all, "AT-0024") // job title
	check("at-003", all, "AT-0031")  // matricule prefix
	check("BK65", all, "AT-0024")    // CIN
	check("1687 64", all, "AT-0018") // CNSS with a space
	check("x_", all, "X_1")          // LIKE wildcards are literal
	check("   ", all, "")
	check("zzz", all, "")
	// Rights: no CIN / CNSS matching for users who cannot read them.
	check("BK65", SearchOptions{}, "")
	check("16876", SearchOptions{}, "")
	check("mansouri", SearchOptions{}, "AT-0024")
	// Sites: the allowed sites bound the search; the header filter only narrows.
	check("score", SearchOptions{Sites: []string{"SITE-02"}}, "")
	check("benj", SearchOptions{Sites: []string{"SITE-02"}, SiteFilter: "SITE-01"}, "")
	check("at", SearchOptions{Sites: []string{"SITE-01"}, SiteFilter: "ALL"}, "AT-0031,AT-0018")
	check("at", SearchOptions{SiteFilter: "SITE-02"}, "AT-0024,AT-0040")
	check("at", SearchOptions{Sites: []string{}}, "")
}

func TestSearchEmployeesPaginatesInNameOrder(t *testing.T) {
	database := searchStore(t)
	ctx := context.Background()
	var got []string
	cursor := ""
	for pages := 0; pages < 10; pages++ {
		page, err := database.SearchEmployees(ctx, "a", SearchOptions{Cursor: cursor, Limit: 1})
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, hitIDs(page))
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	// "a" matches words starting with a: Alaoui, Aït, Assistante, and matricules AT-*.
	if want := "AT-0031,AT-0018,AT-0024,AT-0040"; strings.Join(got, ",") != want {
		t.Fatalf("pages = %v, want %s", got, want)
	}
}

// The predicates are served by the search indexes (a tiny table seq-scans
// by cost, so sequential scans are disabled to prove the indexes apply).
func TestSearchEmployeesUsesIndexes(t *testing.T) {
	database := searchStore(t)
	ctx := context.Background()
	sql, args, ok := searchSQL("benj 1687", SearchOptions{MatchIdentifiers: true, Limit: 20})
	if !ok {
		t.Fatal("no query")
	}
	tx, err := database.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SET LOCAL enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.QueryContext(ctx, "EXPLAIN "+sql, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintln(&plan, line)
	}
	for _, index := range []string{"employees_search_words_idx", "employees_search_id_idx", "employees_search_cin_idx", "employees_search_cnss_idx",
		"employees_search_doc_idx", "employees_search_profile_idx"} {
		if !strings.Contains(plan.String(), index) {
			t.Fatalf("plan does not use %s:\n%s", index, plan.String())
		}
	}
	if strings.Contains(plan.String(), "Seq Scan") {
		t.Fatalf("sequential scan:\n%s", plan.String())
	}
}
