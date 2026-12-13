package store_test

import (
	"context"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Company identifiers follow the moroccan-data-formats skill (internal/mavalid).
func TestCompanySettingsValidateMoroccanIdentifiers(t *testing.T) {
	t.Parallel()
	valid := store.CompanySettings{Name: "Atlas", ICE: "001561191000066", IF: "40123456", RC: "512347 Casablanca",
		Patente: "35712345", AffiliateCNSS: "6389408", RIB: "007780000012345678901209"}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid settings refused: %v", err)
	}
	if err := (store.CompanySettings{}).Validate(); err != nil {
		t.Fatalf("empty settings refused: %v", err)
	}
	for name, tc := range map[string]struct {
		mutate func(*store.CompanySettings)
		want   string
	}{
		"ice key":       {func(s *store.CompanySettings) { s.ICE = "001561191000065" }, "clé de l'ICE"},
		"ice length":    {func(s *store.CompanySettings) { s.ICE = "12" }, "15 chiffres"},
		"if letters":    {func(s *store.CompanySettings) { s.IF = "IF123" }, "identifiant fiscal"},
		"rc no digits":  {func(s *store.CompanySettings) { s.RC = "Casablanca" }, "RC"},
		"patente":       {func(s *store.CompanySettings) { s.Patente = "TP-12" }, "taxe professionnelle"},
		"affiliate":     {func(s *store.CompanySettings) { s.AffiliateCNSS = "638940" }, "7 chiffres"},
		"rib key":       {func(s *store.CompanySettings) { s.RIB = "007780000012345678901208" }, "clé du RIB"},
		"name too long": {func(s *store.CompanySettings) { s.Name = strings.Repeat("A", 121) }, "raison sociale"},
	} {
		settings := valid
		tc.mutate(&settings)
		if err := settings.Validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error = %v, want %q", name, err, tc.want)
		}
	}
	spaced := valid
	spaced.ICE, spaced.RIB, spaced.AffiliateCNSS = "00 15 61 19 10 00 066", "007 780 0000123456789012 09", "638-94-08"
	normalized := spaced.Normalize()
	if normalized.ICE != valid.ICE || normalized.RIB != valid.RIB || normalized.AffiliateCNSS != valid.AffiliateCNSS {
		t.Fatalf("Normalize = %+v", normalized)
	}
}

func TestSaveSiteRefusesBadIdentifiers(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	saved, err := database.SaveSite(ctx, store.Site{ID: "rabat", Name: " Rabat ", CNSSAffiliate: "638 94 08",
		RIB: "007 780 0000123456789012 09", Enabled: true})
	if err != nil {
		t.Fatalf("SaveSite: %v", err)
	}
	if saved.CNSSAffiliate != "6389408" || saved.RIB != "007780000012345678901209" || saved.Name != "Rabat" {
		t.Fatalf("saved = %+v", saved)
	}
	for _, tc := range []struct {
		site   store.Site
		prefix string
	}{
		{store.Site{ID: "RABAT", Name: "Rabat", CNSSAffiliate: "12345"}, "cnssAffiliate:"},
		{store.Site{ID: "RABAT", Name: "Rabat", RIB: "007780000012345678901208"}, "rib:"},
		{store.Site{ID: "RABAT", Name: "Rabat", RIB: "123"}, "rib:"},
		{store.Site{ID: "RABAT", Name: strings.Repeat("R", 81)}, "name:"},
	} {
		if _, err := database.SaveSite(ctx, tc.site); err == nil || !strings.HasPrefix(err.Error(), tc.prefix) {
			t.Errorf("SaveSite(%+v) error = %v, want prefix %q", tc.site, err, tc.prefix)
		}
	}
}
