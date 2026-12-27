package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// A poste of model v4 would refuse employee.renumber: the button stays
// locked until every poste announced v5.
func TestRenumberGateLockedByOlderPoste(t *testing.T) {
	t.Parallel()
	if renumberSchemaVersion != 5 || relaysync.SchemaVersion < renumberSchemaVersion {
		t.Fatalf("renumber model v%d, build v%d", renumberSchemaVersion, relaysync.SchemaVersion)
	}
	self := store.RelayPoste{Kid: "k-self", Label: "Siège", Status: relaysync.StatusActive}
	other := store.RelayPoste{Kid: "k-other", Label: "Agadir", Status: relaysync.StatusActive}
	if got := renumberGate("room-1", "k-self", groupPostes(map[string]int{"k-other": 4}, self, other)); strings.Join(got, ",") != "Agadir" {
		t.Fatalf("v4 poste in the group: %v", got)
	}
	if got := renumberGate("room-1", "k-self", groupPostes(map[string]int{"k-other": 5}, self, other)); len(got) != 0 {
		t.Fatalf("every poste on v5, still locked: %v", got)
	}
}

// The app methods: admin only, exactly the preview, nothing left the second time.
func TestRenumberMatriculesApp(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	if _, err := app.PreviewMatriculeRenumber(); err == nil {
		t.Fatal("preview without a session accepted")
	}
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []payroll.Employee{
		{ID: "EMP-0001", FirstName: "Sara", LastName: "Amrani", DaysWorked: 20, GrossCentimes: 400_000, SiteID: "SITE-01", HireDate: "2022-01-01"},
		{ID: "EMP-0002", FirstName: "Omar", LastName: "Tazi", DaysWorked: 20, GrossCentimes: 400_000, SiteID: "SITE-01", HireDate: "2012-01-01"},
	} {
		if _, err := app.SaveEmployee(e); err != nil {
			t.Fatal(err)
		}
	}
	preview, err := app.PreviewMatriculeRenumber()
	if err != nil || preview.Changes != 2 || len(preview.Blocked) != 0 {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
	if _, err := app.RenumberMatricules("autre"); !errors.Is(err, store.ErrRenumberStale) {
		t.Fatalf("wrong fingerprint = %v", err)
	}
	result, err := app.RenumberMatricules(preview.Fingerprint)
	if err != nil || result.Changes != 2 {
		t.Fatalf("renumber = %+v, %v", result, err)
	}
	if got, _ := app.store.GetEmployee(app.ctx, "EMP-0001"); got.LastName != "Tazi" {
		t.Fatalf("EMP-0001 = %s", got.LastName)
	}
	again, _ := app.PreviewMatriculeRenumber()
	if _, err := app.RenumberMatricules(again.Fingerprint); !errors.Is(err, store.ErrRenumberNothing) {
		t.Fatalf("second run = %v", err)
	}
}
