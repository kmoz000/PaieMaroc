package store_test

import (
	"context"
	"slices"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// « Préparer la paie » adds existing collaborateurs to a draft month: it never
// creates employees, keeps the values already typed for the month and refuses
// a closed month.
func TestAddEmployeesToPeriodPicksExistingCollaborateurs(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	first := validEmployee("EMP-001", "168764720")
	if err := database.Upsert(ctx, first); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-09"}); err != nil {
		t.Fatal(err)
	}
	// Typed for September: must survive a second add of the same collaborateur.
	first.DaysWorked, first.AdvanceCentimes = 20, 30_000
	if err := database.SavePeriodEmployee(ctx, "2026-09", first); err != nil {
		t.Fatal(err)
	}
	// Created after the month (e.g. synchronised from another site): not in it yet.
	late := validEmployee("EMP-002", "")
	late.SiteID, late.GrossCentimes = "SITE-02", 650_000
	if err := database.Upsert(ctx, late); err != nil {
		t.Fatal(err)
	}

	added, err := database.AddEmployeesToPeriod(ctx, "2026-09", []string{"EMP-001", " EMP-002 ", "EMP-002", "GHOST"})
	if err != nil {
		t.Fatalf("AddEmployeesToPeriod() error = %v", err)
	}
	if !slices.Equal(added, []string{"EMP-002"}) {
		t.Fatalf("added = %v, want only EMP-002", added)
	}
	page, err := database.ListPeriodEmployees(ctx, "2026-09", "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 {
		t.Fatalf("roster = %+v", page.Items)
	}
	for _, item := range page.Items {
		switch item.ID {
		case "EMP-001":
			if item.DaysWorked != 20 || item.AdvanceCentimes != 30_000 {
				t.Fatalf("existing month values overwritten: %+v", item)
			}
		case "EMP-002":
			if item.GrossCentimes != 650_000 || item.AdvanceCentimes != 0 || item.SiteID != "SITE-02" {
				t.Fatalf("added collaborateur = %+v", item)
			}
		}
	}
	// No employee was created for the unknown id.
	if _, err := database.GetEmployee(ctx, "GHOST"); err == nil {
		t.Fatal("an unknown id created an employee")
	}
	period, err := database.GetPeriod(ctx, "2026-09")
	if err != nil || period.EmployeeCount != 2 || period.GrossCentimes != first.GrossCentimes+650_000 {
		t.Fatalf("period totals = %+v, %v", period, err)
	}

	if _, err := database.AddEmployeesToPeriod(ctx, "2026-09", nil); err == nil {
		t.Fatal("an empty selection was accepted")
	}
	if _, err := database.AddEmployeesToPeriod(ctx, "2031-01", []string{"EMP-001"}); err == nil {
		t.Fatal("an unknown month was accepted")
	}
	if err := database.ClosePeriod(ctx, "2026-09"); err != nil {
		t.Fatal(err)
	}
	third := validEmployee("EMP-003", "")
	if err := database.Upsert(ctx, third); err != nil {
		t.Fatal(err)
	}
	if _, err := database.AddEmployeesToPeriod(ctx, "2026-09", []string{"EMP-003"}); err == nil {
		t.Fatal("a closed month accepted a new collaborateur")
	}
}
