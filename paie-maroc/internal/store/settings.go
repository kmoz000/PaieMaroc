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
	// SageDefaults is the version of the Sage default accounts the settings
	// were saved under (sageDefaultsVersion). 0 = saved up to v0.5.29, when
	// a blank AMO account meant 4445: those keep 4445 (legacyAMO).
	SageDefaults int `json:"sageDefaults,omitempty"`
}

// sageDefaultsVersion 2: AMO defaults to 4441 (CNSS) instead of 4445.
const sageDefaultsVersion = 2

// sageDefaultsSchemaStatements record, the first time this version opens the
// database, whether it already held payroll data (local table, outside
// backups and restores like paie_schema). An install that never saved its
// company settings keeps the v0.5.29 AMO default (4445) when it was upgraded
// with data, or when a month older than that first start is restored or
// imported later; a new install gets 4441, data or not.
var sageDefaultsSchemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS paie_sage_defaults (id BIGINT PRIMARY KEY CHECK (id = 1), since TEXT NOT NULL, legacy BOOLEAN NOT NULL)`,
	`INSERT INTO paie_sage_defaults (id, since, legacy)
		SELECT 1, paie_now(), EXISTS (SELECT 1 FROM employees) OR EXISTS (SELECT 1 FROM payroll_periods)
		ON CONFLICT (id) DO NOTHING`,
}

// reseedSageDefaults makes an emptied database count as a fresh install
// (AMO 4441): hidden reset to zero, and the group join that empties the
// synchronised tables.
const reseedSageDefaults = `UPDATE paie_sage_defaults SET since = paie_now(), legacy = false`

// legacyDataQuery: upgraded with data, or holding a month created before.
const legacyDataQuery = `SELECT EXISTS (SELECT 1 FROM paie_sage_defaults WHERE legacy)
	OR EXISTS (SELECT 1 FROM payroll_periods p, paie_sage_defaults s WHERE p.created_at < s.since)`

// legacyAMO keeps the AMO account of settings saved before
// sageDefaultsVersion 2 with the AMO account blank or absent (it meant the
// default 4445 then): the export keeps posting where it always did. An AMO
// account typed in the settings is never touched.
func legacyAMO(settings *CompanySettings, amoBlank bool) {
	if settings.SageDefaults < sageDefaultsVersion && amoBlank {
		settings.Sage.AMO.Account = exporter.LegacyAMOAccount
	}
}

// storedAMOBlank reports whether the saved JSON has no AMO account (key
// absent or blank): the decoded struct cannot tell, absent keys keep the
// current default.
func storedAMOBlank(raw string) bool {
	var stored struct {
		Sage struct {
			AMO *struct {
				Account string `json:"account"`
			} `json:"amo"`
		} `json:"sage"`
	}
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return false
	}
	return stored.Sage.AMO == nil || strings.TrimSpace(stored.Sage.AMO.Account) == ""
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
	settings := CompanySettings{Sage: exporter.DefaultSageConfig(), SageDefaults: sageDefaultsVersion}
	if err := store.ensureSettingsTable(ctx); err != nil {
		return settings, fmt.Errorf("paramètres société: %w", err)
	}
	var raw string
	err := store.q().QueryRowContext(ctx, `SELECT value_json FROM app_settings WHERE key = 'company'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		// Never saved: an install upgraded with payroll data keeps the
		// v0.5.29 AMO default (4445) it has been exporting with.
		var legacy bool
		if err := store.q().QueryRowContext(ctx, legacyDataQuery).Scan(&legacy); err != nil {
			return settings, fmt.Errorf("lecture paramètres société: %w", err)
		}
		if legacy {
			settings.SageDefaults = 0
			legacyAMO(&settings, true)
		}
		return settings, nil
	}
	if err != nil {
		return settings, fmt.Errorf("lecture paramètres société: %w", err)
	}
	settings.SageDefaults = 0 // a saved row tells its own version
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return settings, fmt.Errorf("décodage paramètres société: %w", err)
	}
	legacyAMO(&settings, storedAMOBlank(raw))
	return settings, nil
}

// SaveCompanySettings validates and persists the settings.
func (store *Store) SaveCompanySettings(ctx context.Context, settings CompanySettings) (CompanySettings, error) {
	settings = settings.Normalize()
	if err := settings.Validate(); err != nil {
		return CompanySettings{}, err
	}
	// Settings sent by a v0.5.29 peer (sync group) or client keep their
	// meaning: a blank AMO account there is 4445.
	legacyAMO(&settings, strings.TrimSpace(settings.Sage.AMO.Account) == "")
	settings.SageDefaults = sageDefaultsVersion
	if err := store.ensureSettingsTable(ctx); err != nil {
		return CompanySettings{}, err
	}
	raw, err := json.Marshal(settings)
	if err != nil {
		return CompanySettings{}, err
	}
	if _, err := store.q().ExecContext(ctx, `INSERT INTO app_settings (key, value_json) VALUES ('company', ?)
		ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = paie_now()`, string(raw)); err != nil {
		return CompanySettings{}, fmt.Errorf("enregistrement paramètres société: %w", err)
	}
	return settings, nil
}
