package store

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
)

// The AMO default moved from 4445 to 4441 (CNSS). Fresh installs get 4441;
// settings saved by v0.5.29 keep what they exported: an explicit account is
// untouched, a blank or absent one keeps 4445; re-saving keeps it.
func TestSageAMODefaultKeepsSavedSettings(t *testing.T) {
	t.Parallel()
	db, err := Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	fresh, err := db.GetCompanySettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Sage.AMO.Account != "44410000" || fresh.SageDefaults != sageDefaultsVersion {
		t.Fatalf("fresh install AMO = %q (v%d), want 44410000", fresh.Sage.AMO.Account, fresh.SageDefaults)
	}

	for _, test := range []struct {
		name, amoJSON, want string
	}{
		{"explicit legacy default", `,"amo":{"account":"44450000","tiers":""}`, "44450000"},
		{"explicit custom", `,"amo":{"account":"44460000","tiers":""}`, "44460000"},
		{"blank", `,"amo":{"account":" ","tiers":""}`, exporter.LegacyAMOAccount},
		{"absent", ``, exporter.LegacyAMOAccount},
	} {
		raw := `{"name":"ATLAS","sage":{"journalCode":"OD","accountLength":8,"gross":{"account":"61710000","tiers":""}` + test.amoJSON + `}}`
		if err := db.setSetting(ctx, "company", json.RawMessage(raw)); err != nil {
			t.Fatal(err)
		}
		got, err := db.GetCompanySettings(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got.Sage.AMO.Account != test.want || got.SageDefaults != 0 {
			t.Fatalf("%s: AMO = %q (v%d), want %q", test.name, got.Sage.AMO.Account, got.SageDefaults, test.want)
		}
		// Re-saving (form, wizard or a synced peer) keeps it, and again.
		for range 2 {
			saved, err := db.SaveCompanySettings(ctx, got)
			if err != nil {
				t.Fatal(err)
			}
			got, err = db.GetCompanySettings(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if saved.Sage.AMO.Account != test.want || got.Sage.AMO.Account != test.want || got.SageDefaults != sageDefaultsVersion {
				t.Fatalf("%s after save: AMO = %q / %q (v%d)", test.name, saved.Sage.AMO.Account, got.Sage.AMO.Account, got.SageDefaults)
			}
		}
	}

	// Saved by this version with the AMO account blank: the new default.
	current, err := db.GetCompanySettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	current.Sage.AMO.Account = ""
	if _, err := db.SaveCompanySettings(ctx, current); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetCompanySettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Sage.AMO.Account != "" {
		t.Fatalf("blank AMO saved by this version = %q, want blank (exported as 4441)", got.Sage.AMO.Account)
	}
	// A v0.5.29 peer sends the same blank without the version: 4445.
	current.SageDefaults = 0
	if saved, err := db.SaveCompanySettings(ctx, current); err != nil || saved.Sage.AMO.Account != exporter.LegacyAMOAccount {
		t.Fatalf("legacy peer save = %q, %v", saved.Sage.AMO.Account, err)
	}
}
