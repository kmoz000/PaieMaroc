package store_test

import (
	"context"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestCompanySettingsRoundTrip(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	defaults, err := database.GetCompanySettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if defaults.Sage.Gross.Account != "61710000" || defaults.Sage.JournalCode != "OD" {
		t.Fatalf("defaults = %+v", defaults.Sage)
	}
	defaults.Name = "RSC_MAROC"
	defaults.ICE = "001234567000062"
	defaults.AffiliateCNSS = "6389401"
	defaults.Sage.AccountLength = 8
	if _, err := database.SaveCompanySettings(ctx, defaults); err != nil {
		t.Fatalf("SaveCompanySettings: %v", err)
	}
	got, err := database.GetCompanySettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "RSC_MAROC" || got.Sage.AccountLength != 8 || got.AffiliateCNSS != "6389401" {
		t.Fatalf("round trip = %+v", got)
	}
	bad := got
	bad.ICE = "12"
	if _, err := database.SaveCompanySettings(ctx, bad); err == nil {
		t.Fatal("expected ICE validation error")
	}
	_ = store.CompanySettings{}
}

// A Sage setting changed and then set back to its default value is saved
// like any other value (the user report: « the accounts do not save after
// being changed back to the default »), booleans included.
func TestCompanySettingsSaveBackToDefault(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	settings, err := database.GetCompanySettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defaults := settings.Sage
	settings.Sage.Gross.Account = "61719999"
	settings.Sage.JournalCode = "PAI"
	settings.Sage.DecimalComma = !defaults.DecimalComma
	settings.Sage.AccountLength = 10
	if _, err := database.SaveCompanySettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if got, _ := database.GetCompanySettings(ctx); got.Sage.Gross.Account != "61719999" || got.Sage.DecimalComma == defaults.DecimalComma {
		t.Fatalf("custom values not stored: %+v", got.Sage)
	}
	settings.Sage = defaults
	if _, err := database.SaveCompanySettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	got, err := database.GetCompanySettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Sage != defaults {
		t.Fatalf("back to default: stored %+v, want %+v", got.Sage, defaults)
	}
}

func TestDocumentTemplatesLifecycle(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	list, err := database.ListDocumentTemplates(ctx)
	if err != nil || len(list) != 6 {
		t.Fatalf("defaults = %d / %v", len(list), err)
	}
	override := list[0]
	override.Title = "Attestation de travail — modèle maison"
	if _, err := database.SaveDocumentTemplate(ctx, override); err != nil {
		t.Fatal(err)
	}
	custom := hrdocs.Template{ID: "avertissement", Title: "Avertissement", Body: "{{civilite}} {{salarie.nom}}, ..."}
	if _, err := database.SaveDocumentTemplate(ctx, custom); err != nil {
		t.Fatal(err)
	}
	bad := custom
	bad.Body = "{{inconnu}}"
	if _, err := database.SaveDocumentTemplate(ctx, bad); err == nil {
		t.Fatal("unknown placeholder accepted")
	}
	list, _ = database.ListDocumentTemplates(ctx)
	if len(list) != 7 || !list[0].Modified {
		t.Fatalf("after save = %+v", list)
	}
	if err := database.DeleteDocumentTemplate(ctx, list[0].ID); err != nil {
		t.Fatal(err)
	}
	reset, _ := database.DocumentTemplate(ctx, list[0].ID)
	if reset.Modified || reset.Title != "Attestation de travail" {
		t.Fatalf("reset = %+v", reset)
	}
}
