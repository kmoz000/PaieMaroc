package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/mavalid"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// CompanySettings is the employer identity printed on payslips and declarations,
// plus the accounting mapping used by the Sage 100 i7 export.
type CompanySettings struct {
	Name          string              `json:"name"`
	Address       string              `json:"address"`
	City          string              `json:"city"`
	ICE           string              `json:"ice"`
	IF            string              `json:"if"`
	RC            string              `json:"rc"`
	Patente       string              `json:"patente"`
	AffiliateCNSS string              `json:"affiliateCnss"`
	RIB           string              `json:"rib"`
	BankName      string              `json:"bankName"`
	Participant   string              `json:"participant"`
	Sage          exporter.SageConfig `json:"sage"`
	// PayFrequency is the opt-in payroll scheme: "" / "monthly" (default, one
	// bulletin per calendar month) or "quinzaine" (two 15-day periods, each with
	// its own bulletin — see payroll.CalculateQuinzaine). Employer-level only.
	PayFrequency string `json:"payFrequency,omitempty"`
}

// companyField ties a CompanySettings identifier to its mavalid rule.
type companyField struct {
	value    *string
	validate func(string) (string, error)
}

func (settings *CompanySettings) identifierFields() []companyField {
	return []companyField{
		{&settings.ICE, mavalid.ICE},
		{&settings.IF, mavalid.IF},
		{&settings.RC, mavalid.RC},
		{&settings.Patente, mavalid.TaxePro},
		{&settings.AffiliateCNSS, mavalid.CNSSAffiliate},
		{&settings.RIB, mavalid.RIB},
	}
}

// Normalize trims the text fields and compacts the identifiers (spaces,
// dashes and dots removed) as the moroccan-data-formats skill prescribes.
// Invalid identifiers are left for Validate to report.
func (settings CompanySettings) Normalize() CompanySettings {
	settings.Name = strings.TrimSpace(settings.Name)
	settings.Address = strings.TrimSpace(settings.Address)
	settings.City = strings.TrimSpace(settings.City)
	settings.BankName = strings.TrimSpace(settings.BankName)
	settings.Participant = strings.TrimSpace(settings.Participant)
	settings.PayFrequency = payroll.NormalizeScheme(settings.PayFrequency)
	for _, field := range settings.identifierFields() {
		if normalized, err := field.validate(*field.value); err == nil {
			*field.value = normalized
		} else {
			*field.value = strings.TrimSpace(*field.value)
		}
	}
	return settings
}

// Validate checks identifiers that are printed on legal documents (formats,
// lengths and keys from internal/mavalid; empty fields are allowed).
func (settings CompanySettings) Validate() error {
	for _, field := range settings.identifierFields() {
		if _, err := field.validate(*field.value); err != nil {
			return err
		}
	}
	for _, text := range []struct {
		value, label string
		max          int
	}{
		{settings.Name, "La raison sociale", 120},
		{settings.Address, "L'adresse", mavalid.AddressMaxLength},
		{settings.City, "La ville", mavalid.NameMaxLength},
		{settings.BankName, "Le nom de la banque", mavalid.NameMaxLength},
	} {
		if _, err := mavalid.Text(text.value, text.max); err != nil {
			return fmt.Errorf("%s : %s", text.label, err.Error())
		}
	}
	if settings.Sage.AccountLength < 0 || settings.Sage.AccountLength > 13 {
		return errors.New("la longueur des comptes Sage doit être comprise entre 0 et 13")
	}
	if freq := strings.TrimSpace(settings.PayFrequency); freq != "" &&
		freq != payroll.SchemeMonthly && freq != payroll.SchemeQuinzaine {
		return errors.New("la périodicité de paie doit être « monthly » ou « quinzaine »")
	}
	return nil
}

// ensureSettingsTable is kept for callers; app_settings is created by prepare.
func (store *Store) ensureSettingsTable(context.Context) error { return nil }

// GetCompanySettings returns the saved settings, or defaults on first run.
func (store *Store) GetCompanySettings(ctx context.Context) (CompanySettings, error) {
	settings := CompanySettings{Sage: exporter.DefaultSageConfig()}
	if err := store.ensureSettingsTable(ctx); err != nil {
		return settings, fmt.Errorf("paramètres société: %w", err)
	}
	var raw string
	err := store.db.QueryRowContext(ctx, `SELECT value_json FROM app_settings WHERE key = 'company'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return settings, nil
	}
	if err != nil {
		return settings, fmt.Errorf("lecture paramètres société: %w", err)
	}
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return settings, fmt.Errorf("décodage paramètres société: %w", err)
	}
	return settings, nil
}

// SaveCompanySettings validates and persists the settings.
func (store *Store) SaveCompanySettings(ctx context.Context, settings CompanySettings) (CompanySettings, error) {
	settings = settings.Normalize()
	if err := settings.Validate(); err != nil {
		return CompanySettings{}, err
	}
	if err := store.ensureSettingsTable(ctx); err != nil {
		return CompanySettings{}, err
	}
	raw, err := json.Marshal(settings)
	if err != nil {
		return CompanySettings{}, err
	}
	if _, err := store.db.ExecContext(ctx, `INSERT INTO app_settings (key, value_json) VALUES ('company', ?)
		ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = paie_now()`, string(raw)); err != nil {
		return CompanySettings{}, fmt.Errorf("enregistrement paramètres société: %w", err)
	}
	return settings, nil
}
