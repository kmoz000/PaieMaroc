package main

import (
	"errors"
	"sync"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/talents"
)

func newTalentTestApp(t *testing.T) *App {
	t.Helper()
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SaveCompanySettings(store.CompanySettings{Name: "ATLAS SARL", City: "Rabat"}); err != nil {
		t.Fatal(err)
	}
	return app
}

func saveTestTalent(t *testing.T, app *App) talents.Talent {
	t.Helper()
	saved, err := app.SaveTalent(talents.Talent{Kind: talents.KindTalent, Status: talents.StatusActive,
		FirstName: "Salma", LastName: "Bennani", CIN: "AB123456", JobTitle: "Assistante RH"})
	if err != nil {
		t.Fatal(err)
	}
	return saved.Talent
}

var testUpgrade = talents.UpgradeInput{Matricule: "EMP-0100", HireDate: "2026-11-01", ContractType: "CDI", GrossCentimes: 600_000}

func TestUpgradeTalentCreatesEmployeeAndRefusesSecondConversion(t *testing.T) {
	t.Parallel()
	app := newTalentTestApp(t)
	talent := saveTestTalent(t, app)

	result, err := app.UpgradeTalentToEmployee(talent.ID, testUpgrade)
	if err != nil {
		t.Fatal(err)
	}
	if result.Talent.Status != talents.StatusConverted || result.Talent.ConvertedEmployeeID != result.Employee.ID {
		t.Fatalf("talent not marked converted: %+v", result.Talent)
	}
	employee, err := app.store.GetEmployee(app.ctx, result.Employee.ID)
	if err != nil || employee.LastName == "" {
		t.Fatalf("employee not created: %+v / %v", employee, err)
	}

	// A second conversion is refused before anything is written.
	second := testUpgrade
	second.Matricule = "EMP-0101"
	if _, err := app.UpgradeTalentToEmployee(talent.ID, second); !errors.Is(err, talents.ErrAlreadyConverted) {
		t.Fatalf("second upgrade err = %v, want ErrAlreadyConverted", err)
	}
	if _, err := app.store.GetEmployee(app.ctx, "EMP-0101"); err == nil {
		t.Fatal("refused conversion still created an employee")
	}
}

func TestUpgradeTalentConcurrentCallsCreateExactlyOneEmployee(t *testing.T) {
	t.Parallel()
	app := newTalentTestApp(t)
	talent := saveTestTalent(t, app)

	const callers = 8
	var wg sync.WaitGroup
	results := make(chan error, callers)
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := app.UpgradeTalentToEmployee(talent.ID, testUpgrade)
			results <- err
		}()
	}
	wg.Wait()
	close(results)

	ok := 0
	for err := range results {
		if err == nil {
			ok++
		} else if !errors.Is(err, talents.ErrAlreadyConverted) {
			t.Errorf("unexpected error: %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("successful upgrades = %d, want exactly 1", ok)
	}
	got, err := app.store.GetTalent(app.ctx, talent.ID)
	if err != nil || got.ConvertedEmployeeID != testUpgrade.Matricule {
		t.Fatalf("talent = %+v / %v", got, err)
	}
}

func TestUpgradeTalentUnknownIDCreatesNothing(t *testing.T) {
	t.Parallel()
	app := newTalentTestApp(t)
	if _, err := app.UpgradeTalentToEmployee("00000000-0000-0000-0000-000000000000", testUpgrade); err == nil {
		t.Fatal("upgrade of an unknown talent succeeded")
	}
	if _, err := app.store.GetEmployee(app.ctx, testUpgrade.Matricule); err == nil {
		t.Fatal("unknown talent still created an employee")
	}
}
