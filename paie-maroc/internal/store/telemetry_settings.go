package store

import (
	"context"
	"fmt"
)

// TelemetrySettingsKey is the app_settings key of the opt-in choice for crash
// reports and anonymous usage statistics. It is a machine/company decision
// taken by an administrator and applies to every user of the installation.
// Like every app_settings row it is part of the .paiebak backup; it is not
// sent through the relay.
const TelemetrySettingsKey = "telemetry"

// TelemetryConsent is the stored choice; both switches are off until an
// administrator accepts. Decided records that the question was asked.
type TelemetryConsent struct {
	CrashReports bool   `json:"crashReports"`
	UsageStats   bool   `json:"usageStats"`
	Decided      bool   `json:"decided"`
	DecidedAt    string `json:"decidedAt,omitempty"`
}

// GetTelemetryConsent returns the stored choice (zero value: never asked).
func (store *Store) GetTelemetryConsent(ctx context.Context) (TelemetryConsent, error) {
	var consent TelemetryConsent
	_, err := store.getSetting(ctx, TelemetrySettingsKey, &consent)
	return consent, err
}

// SaveTelemetryConsent stores the choice.
func (store *Store) SaveTelemetryConsent(ctx context.Context, consent TelemetryConsent) error {
	return store.setSetting(ctx, TelemetrySettingsKey, consent)
}

// TelemetryCounts are the sizes behind the anonymous ranges (never sent as is).
func (store *Store) TelemetryCounts(ctx context.Context) (employees, sites, users int, err error) {
	for _, count := range []struct {
		query  string
		target *int
	}{
		{`SELECT COUNT(*) FROM employees`, &employees},
		{`SELECT COUNT(*) FROM sites`, &sites},
		{`SELECT COUNT(*) FROM users WHERE enabled = 1`, &users},
	} {
		if err = store.q().QueryRowContext(ctx, count.query).Scan(count.target); err != nil {
			return 0, 0, 0, fmt.Errorf("comptage télémétrie: %w", err)
		}
	}
	return employees, sites, users, nil
}
