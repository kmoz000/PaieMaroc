package store

import (
	"context"
	"errors"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// CNSSExportSettingsKey: app_settings row of the e-BDS options (Déclaration CNSS page).
const CNSSExportSettingsKey = "cnss_export"

// LegalSMIGMonthlyCentimes is the legal monthly SMIG (hourly SMIG × 191 h).
const LegalSMIGMonthlyCentimes = payroll.SMIGHourlyCentimes * payroll.StandardMonthlyHours

// CNSSExportSettings are the options of the e-BDS generation.
type CNSSExportSettings struct {
	// ForceFullMonth (« Plafonner à 26 jours », stored name kept for sync
	// with older installs): days worked above 26 are declared as 26; days
	// at or under 26 are declared as worked. It never raises anyone to 26.
	ForceFullMonth bool `json:"forceFullMonth"`
	// SMIGFloor: the declared salary never goes under the SMIG (prorated to the days).
	SMIGFloor bool `json:"smigFloor"`
	// SMIGMonthlyCentimes: the monthly SMIG used; 0 = the legal value.
	SMIGMonthlyCentimes int64 `json:"smigMonthlyCentimes"`
	// LegalSMIGMonthlyCentimes is returned for display (not stored).
	LegalSMIGMonthlyCentimes int64 `json:"legalSmigMonthlyCentimes"`
}

// EffectiveSMIG is the SMIG applied (the legal one unless set).
func (settings CNSSExportSettings) EffectiveSMIG() int64 {
	if settings.SMIGMonthlyCentimes > 0 {
		return settings.SMIGMonthlyCentimes
	}
	return LegalSMIGMonthlyCentimes
}

func (store *Store) GetCNSSExportSettings(ctx context.Context) (CNSSExportSettings, error) {
	settings := CNSSExportSettings{}
	_, err := store.getSetting(ctx, CNSSExportSettingsKey, &settings)
	settings.LegalSMIGMonthlyCentimes = LegalSMIGMonthlyCentimes
	return settings, err
}

func (store *Store) SaveCNSSExportSettings(ctx context.Context, settings CNSSExportSettings) (CNSSExportSettings, error) {
	if settings.SMIGMonthlyCentimes < 0 || settings.SMIGMonthlyCentimes > 10_000_000 {
		return CNSSExportSettings{}, errors.New("smigMonthlyCentimes: montant invalide")
	}
	if settings.SMIGMonthlyCentimes > 0 && settings.SMIGMonthlyCentimes < LegalSMIGMonthlyCentimes/2 {
		return CNSSExportSettings{}, errors.New("smigMonthlyCentimes: montant anormalement bas par rapport au SMIG légal")
	}
	settings.LegalSMIGMonthlyCentimes = 0
	if err := store.setSetting(ctx, CNSSExportSettingsKey, settings); err != nil {
		return CNSSExportSettings{}, err
	}
	settings.LegalSMIGMonthlyCentimes = LegalSMIGMonthlyCentimes
	return settings, nil
}
