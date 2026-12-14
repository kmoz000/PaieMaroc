package store_test

import (
	"context"
	"fmt"
	"reflect"
	"testing"
)

func TestSuggestValuesFrequencyPrefixAndSites(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	rows := []struct{ job, department, bank, site string }{
		{"Comptable", "Finance", "CIH", "SITE-01"},
		{"comptable", "Finance", "CIH", "SITE-01"},
		{"Comptable", "Finance", "Attijariwafa", "SITE-01"},
		{"Chef comptable", "Finance", "", "SITE-01"},
		{"Chauffeur", "Logistique", "", "SITE-02"},
		{"Magasinier", "Logistique", "", "SITE-02"},
		{"", "", "", "SITE-01"},
	}
	for i, row := range rows {
		employee := validEmployee(fmt.Sprintf("SG-%d", i), "")
		employee.JobTitle, employee.Department, employee.BankName, employee.SiteID = row.job, row.department, row.bank, row.site
		if err := database.Upsert(ctx, employee); err != nil {
			t.Fatal(err)
		}
	}
	check := func(kind, query string, sites []string, want []string) {
		t.Helper()
		got, err := database.SuggestValues(ctx, kind, query, 10, sites)
		if err != nil {
			t.Fatalf("%s %q: %v", kind, query, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s %q %v = %q, want %q", kind, query, sites, got, want)
		}
	}
	// Case variants grouped under the most used spelling; most frequent first.
	check("jobTitle", "", nil, []string{"Comptable", "Chauffeur", "Chef comptable", "Magasinier"})
	// Values starting with the query before those containing it.
	check("jobTitle", "COMP", nil, []string{"Comptable", "Chef comptable"})
	check("jobTitle", "c", []string{"SITE-02"}, []string{"Chauffeur"})
	check("jobTitle", "x", []string{}, []string{})
	check("department", "", nil, []string{"Finance", "Logistique"})
	check("bankName", "", nil, []string{"CIH", "Attijariwafa"})
	// LIKE wildcards in the query are literal.
	check("jobTitle", "%", nil, []string{})
	if _, err := database.SuggestValues(ctx, "cin", "", 5, nil); err == nil {
		t.Fatal("unknown kind (identifier) must be refused")
	}
	for _, kind := range []string{"payItemLabel", "leaveNote", "signatoryName", "signatoryTitle"} {
		if _, err := database.SuggestValues(ctx, kind, "a", 5, []string{"SITE-01"}); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
	}
}
