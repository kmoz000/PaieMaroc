package main

import (
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestSearchEmployeesIsSiteScopedAndRightsAware(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	const password = "phrase secrète robuste"
	if _, err := app.SearchEmployees("x", "", "", 10); err == nil {
		t.Fatal("search allowed without a session")
	}
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: password}); err != nil {
		t.Fatal(err)
	}
	for _, employee := range []payroll.Employee{
		{ID: "CASA-1", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456", CNSS: "123456784", RIB: "011780000012345678901296", SiteID: "CASA"},
		{ID: "RABAT-1", FirstName: "Nabil", LastName: "Idrissi", CIN: "BK652143", CNSS: "168764720", RIB: "011780000012345678901393", SiteID: "RABAT"},
	} {
		employee.DaysWorked, employee.GrossCentimes = 26, 800_000
		if _, err := app.SaveEmployee(employee); err != nil {
			t.Fatal(err)
		}
	}
	for _, input := range []auth.CreateInput{
		{Username: "casa.rh", DisplayName: "RH Casa", Password: password, Role: "manager", SiteIDs: []string{"CASA"}},
		{Username: "att.only", DisplayName: "Pointage", Password: password, Role: "manager", AllowedModules: []string{"attendance"}},
	} {
		if _, err := app.CreateUser(input); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(page store.SearchPage) (out []string) {
		for _, hit := range page.Items {
			out = append(out, hit.ID)
		}
		return out
	}
	search := func(query, site string) []string {
		t.Helper()
		page, err := app.SearchEmployees(query, site, "", 10)
		if err != nil {
			t.Fatal(err)
		}
		return ids(page)
	}
	if got := search("idrissi", "ALL"); len(got) != 2 {
		t.Fatalf("admin sees %v", got)
	}
	if got := search("idrissi", "RABAT"); len(got) != 1 || got[0] != "RABAT-1" {
		t.Fatalf("admin RABAT filter = %v", got)
	}
	if got := search("BK65", "ALL"); len(got) != 1 {
		t.Fatalf("admin CIN search = %v", got)
	}

	app.Logout()
	if _, err := app.Login("casa.rh", password); err != nil {
		t.Fatal(err)
	}
	if got := search("idrissi", "ALL"); len(got) != 1 || got[0] != "CASA-1" {
		t.Fatalf("CASA manager sees %v", got)
	}
	if got := search("idrissi", "RABAT"); len(got) != 0 {
		t.Fatalf("CASA manager widened to RABAT: %v", got)
	}

	app.Logout()
	if _, err := app.Login("att.only", password); err != nil {
		t.Fatal(err)
	}
	if got := search("idrissi", "ALL"); len(got) != 2 {
		t.Fatalf("attendance user names = %v", got)
	}
	// No identity data: CIN and CNSS are not searchable (no oracle).
	if got := search("AB1234", "ALL"); len(got) != 0 {
		t.Fatalf("attendance user matched a CIN: %v", got)
	}
	if got := search("1234567", "ALL"); len(got) != 0 {
		t.Fatalf("attendance user matched a CNSS: %v", got)
	}
}
