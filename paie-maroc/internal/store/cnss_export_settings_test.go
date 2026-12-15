package store

import (
	"context"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
)

func TestCNSSExportSettingsDefaultsAndValidation(t *testing.T) {
	ctx := context.Background()
	db, err := Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	settings, err := db.GetCNSSExportSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if settings.ForceFullMonth || settings.SMIGFloor || settings.SMIGMonthlyCentimes != 0 {
		t.Fatalf("defaults: %+v", settings)
	}
	if settings.LegalSMIGMonthlyCentimes != 342_272 || settings.EffectiveSMIG() != 342_272 {
		t.Fatalf("legal SMIG: %+v", settings)
	}
	for _, bad := range []int64{-1, 1000, 100_000_000} {
		if _, err := db.SaveCNSSExportSettings(ctx, CNSSExportSettings{SMIGMonthlyCentimes: bad}); err == nil {
			t.Errorf("SMIG %d accepted", bad)
		}
	}
	saved, err := db.SaveCNSSExportSettings(ctx, CNSSExportSettings{ForceFullMonth: true, SMIGFloor: true, SMIGMonthlyCentimes: 350_000})
	if err != nil || saved.EffectiveSMIG() != 350_000 {
		t.Fatalf("save: %+v %v", saved, err)
	}
	again, err := db.GetCNSSExportSettings(ctx)
	if err != nil || !again.ForceFullMonth || !again.SMIGFloor || again.SMIGMonthlyCentimes != 350_000 || again.LegalSMIGMonthlyCentimes != 342_272 {
		t.Fatalf("reload: %+v %v", again, err)
	}
}
