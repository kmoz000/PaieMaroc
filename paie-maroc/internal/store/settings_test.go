package store_test

import (
	"context"
	"testing"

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
	if defaults.Sage.Gross.Account != "617100" || defaults.Sage.JournalCode != "OD" {
		t.Fatalf("defaults = %+v", defaults.Sage)
	}
	defaults.Name = "RSC_MAROC"
	defaults.ICE = "001234567000089"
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
