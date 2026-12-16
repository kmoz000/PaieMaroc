package main

import (
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// The notifications centre follows the user's rights and site scope.
func TestDataNoticesRespectRightsAndSites(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	const password = "phrase secrète robuste"
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: password}); err != nil {
		t.Fatal(err)
	}
	casa := payroll.Employee{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456",
		CNSS: "", RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000, SiteID: "CASA"}
	rabat := casa
	rabat.ID, rabat.SiteID, rabat.CIN, rabat.RIB = "EMP-0002", "RABAT", "BK654321", "011780000099998888777797"
	for _, employee := range []payroll.Employee{casa, rabat} {
		if _, err := app.SaveEmployee(employee); err != nil {
			t.Fatal(err)
		}
	}
	admin, err := app.GetDataNotices("", "", 50, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(admin.General) == 0 || len(admin.Employees) != 2 {
		t.Fatalf("administrateur: %d généraux, %d salariés", len(admin.General), len(admin.Employees))
	}
	if _, err := app.CreateUser(auth.CreateInput{Username: "casa.rh", DisplayName: "RH Casa", Password: password,
		Role: "manager", SiteIDs: []string{"CASA"}}); err != nil {
		t.Fatal(err)
	}
	app.Logout()
	if _, err := app.Login("casa.rh", password); err != nil {
		t.Fatal(err)
	}
	limited, err := app.GetDataNotices("", "", 50, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(limited.General) != 0 || len(limited.Employees) != 1 || limited.Employees[0].EntityID != "EMP-0001" {
		t.Fatalf("utilisateur limité à CASA: %+v", limited)
	}
	if _, err := app.GetDataNotices("RABAT", "", 50, false); err == nil {
		t.Fatal("filtre sur un site non autorisé accepté")
	}
	app.Logout()
	if _, err := app.GetDataNotices("", "", 50, false); err == nil {
		t.Fatal("notifications sans session")
	}
}
