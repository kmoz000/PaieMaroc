package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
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
}

var digitsPattern = regexp.MustCompile(`^[0-9]*$`)

// Validate checks identifiers that are printed on legal documents.
func (settings CompanySettings) Validate() error {
	check := func(value, label string, lengths ...int) error {
		value = strings.TrimSpace(value)
		if value == "" {
			return nil
		}
		if !digitsPattern.MatchString(value) {
			return fmt.Errorf("%s ne doit contenir que des chiffres", label)
		}
		for _, length := range lengths {
			if len(value) == length {
				return nil
			}
		}
		if len(lengths) > 0 {
			return fmt.Errorf("%s doit contenir %v chiffres", label, lengths)
		}
		return nil
	}
	if err := check(settings.ICE, "L'ICE", 15); err != nil {
		return err
	}
	if err := check(settings.RIB, "Le RIB", 24); err != nil {
		return err
	}
	if err := check(settings.AffiliateCNSS, "Le n° d'affiliation CNSS"); err != nil {
		return err
	}
	if err := check(settings.IF, "L'identifiant fiscal"); err != nil {
		return err
	}
	if settings.Sage.AccountLength < 0 || settings.Sage.AccountLength > 13 {
		return errors.New("la longueur des comptes Sage doit être comprise entre 0 et 13")
	}
	return nil
}

func (store *Store) ensureSettingsTable(ctx context.Context) error {
	_, err := store.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS app_settings (
		key TEXT PRIMARY KEY,
		value_json TEXT NOT NULL,
		updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	) STRICT`)
	return err
}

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
	settings.Name = strings.TrimSpace(settings.Name)
	settings.ICE = strings.TrimSpace(settings.ICE)
	settings.RIB = strings.ReplaceAll(strings.TrimSpace(settings.RIB), " ", "")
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
		ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = CURRENT_TIMESTAMP`, string(raw)); err != nil {
		return CompanySettings{}, fmt.Errorf("enregistrement paramètres société: %w", err)
	}
	return settings, nil
}
