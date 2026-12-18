package main

import (
	"errors"
	"reflect"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

const setupTestPassword = "phrase secrète robuste"

func TestSetupChecklistRoundTripAndFacts(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: setupTestPassword}); err != nil {
		t.Fatal(err)
	}

	fresh, err := app.GetSetupChecklist()
	if err != nil {
		t.Fatal(err)
	}
	if len(fresh.Confirmed) != 0 || fresh.Dismissed {
		t.Fatalf("fresh checklist = %+v", fresh)
	}
	facts := fresh.Facts
	if facts.Employees != 0 || facts.Periods != 0 || facts.NonAdminUsers != 0 || facts.HasLogo || facts.SageMapped {
		t.Fatalf("fresh facts = %+v", facts)
	}
	if len(facts.CompanyMissing) != 6 || len(facts.Sites) != 1 || facts.Sites[0].ID != "SITE-01" {
		t.Fatalf("fresh company/sites facts = %+v", facts)
	}

	// Unknown ids and duplicates are dropped; facts sent by the client are ignored.
	saved, err := app.SaveSetupChecklist(store.SetupChecklist{
		Confirmed: []string{"payroll", "bogus", "users", "payroll"},
		Dismissed: true,
		Facts:     store.SetupFacts{Employees: 999},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(saved.Confirmed, []string{"payroll", "users"}) || !saved.Dismissed || saved.Facts.Employees != 0 {
		t.Fatalf("saved = %+v", saved)
	}

	// Real data ticks the steps.
	company, err := app.GetCompanySettings()
	if err != nil {
		t.Fatal(err)
	}
	company.Name, company.ICE, company.IF, company.RC = "Atlas SARL", "001234567000062", "12345678", "RC 4521"
	company.AffiliateCNSS, company.RIB = "1773341", "011780000012345678901296"
	if _, err := app.SaveCompanySettings(company); err != nil {
		t.Fatal(err)
	}
	defaults, err := app.GetSetupChecklist()
	if err != nil {
		t.Fatal(err)
	}
	if defaults.Facts.SageMapped {
		t.Fatal("default Sage accounts must not tick the step by themselves")
	}
	company.Sage.NetPay.Account = "44321000" // differs from the CGNC default 44320000
	if _, err := app.SaveCompanySettings(company); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreatePeriod(store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	employee := payroll.Employee{
		ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456",
		CNSS: "123456784", RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000,
	}
	if _, err := app.SavePeriodEmployee("2026-10", employee); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreateUser(auth.CreateInput{Username: "gestion.paie", DisplayName: "Gestion", Password: setupTestPassword, Role: "manager"}); err != nil {
		t.Fatal(err)
	}
	after, err := app.GetSetupChecklist()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(after.Confirmed, []string{"payroll", "users"}) || !after.Dismissed {
		t.Fatalf("stored decisions lost: %+v", after)
	}
	facts = after.Facts
	if len(facts.CompanyMissing) != 0 || !facts.SageMapped {
		t.Fatalf("company facts after save = %+v", facts)
	}
	if facts.Employees != 1 || facts.Periods != 1 || facts.NonAdminUsers != 1 || facts.Sites[0].Employees != 1 {
		t.Fatalf("count facts = %+v", facts)
	}
}

func TestSetupChecklistIsAdminOnly(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	if _, err := app.GetSetupChecklist(); err == nil {
		t.Fatal("anonymous read accepted")
	}
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: setupTestPassword}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreateUser(auth.CreateInput{Username: "gestion.paie", DisplayName: "Gestion", Password: setupTestPassword, Role: "manager"}); err != nil {
		t.Fatal(err)
	}
	app.Logout()
	if _, err := app.Login("gestion.paie", setupTestPassword); err != nil {
		t.Fatal(err)
	}
	if _, err := app.GetSetupChecklist(); !errors.Is(err, store.ErrAdminRequired) {
		t.Fatalf("manager read err = %v", err)
	}
	if _, err := app.SaveSetupChecklist(store.SetupChecklist{Dismissed: true}); !errors.Is(err, store.ErrAdminRequired) {
		t.Fatalf("manager save err = %v", err)
	}
}
