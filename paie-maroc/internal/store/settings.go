package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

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
	// SeniorityBonusOff: the prime d'ancienneté (Code du travail art. 350)
	// is not applied by default (fiches may still choose). false = applied,
	// the behaviour before the setting existed (sync model v4).
	SeniorityBonusOff bool `json:"seniorityBonusOff,omitempty"`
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
	// One transaction (a savepoint of ctx's, on a sync apply): the settings
	// and the fiches following them are saved together or not at all. The
	// open months are recomputed after the commit (applySeniorityDefault).
	err = store.InTx(ctx, func(ctx context.Context) error {
		if _, err := store.q().ExecContext(ctx, `INSERT INTO app_settings (key, value_json) VALUES ('company', ?)
			ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = paie_now()`, string(raw)); err != nil {
			return fmt.Errorf("enregistrement paramètres société: %w", err)
		}
		if err := store.applySeniorityDefault(ctx); err != nil {
			return fmt.Errorf("prime d'ancienneté: %w", err)
		}
		return nil
	})
	if err != nil {
		return CompanySettings{}, err
	}
	return settings, nil
}

// Draft months recomputed after a profile-wide change (the company's prime
// d'ancienneté default, a sync snapshot): the change marks them stale in its
// own transaction (draftsStaleKey) and they are recomputed once it has
// committed, one month per transaction, so the change itself stays short
// (one connection: a long transaction stalls the app). The mark is cleared
// only by a complete recompute: one interrupted (the app quits) runs again
// at the next start (Open). Closed months are never touched.
const draftsStaleKey = "drafts_stale"

// markDraftsStale marks the draft months for a recompute, on query (the
// caller's transaction). Each mark is new, so a recompute that started
// before it does not clear it.
func markDraftsStale(ctx context.Context, query seniorityQuerier) error {
	token, _ := json.Marshal(strconv.FormatInt(time.Now().UnixNano(), 10))
	if _, err := query.ExecContext(ctx, `INSERT INTO app_settings (key, value_json) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = paie_now()`, draftsStaleKey, string(token)); err != nil {
		return fmt.Errorf("mois en préparation à recalculer: %w", err)
	}
	return nil
}

// RefreshStaleDrafts recomputes the draft months marked stale (nothing when
// none is), then clears the mark it read.
func (store *Store) RefreshStaleDrafts(ctx context.Context) error {
	var token string
	err := store.q().QueryRowContext(ctx, `SELECT value_json FROM app_settings WHERE key = ?`, draftsStaleKey).Scan(&token)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("mois en préparation à recalculer: %w", err)
	}
	rows, err := store.q().QueryContext(ctx, `SELECT period FROM payroll_periods WHERE status = ? ORDER BY period`, PeriodDraft)
	if err != nil {
		return fmt.Errorf("mois en préparation: %w", err)
	}
	var drafts []string
	for rows.Next() {
		var period string
		if err := rows.Scan(&period); err != nil {
			rows.Close()
			return err
		}
		drafts = append(drafts, period)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, period := range drafts {
		if err := store.refreshDraft(ctx, period); err != nil {
			return fmt.Errorf("recalcul du mois %s: %w", period, err)
		}
	}
	_, err = store.q().ExecContext(ctx, `DELETE FROM app_settings WHERE key = ? AND value_json = ?`, draftsStaleKey, token)
	return err
}

// refreshDraft recomputes one month if it is still in preparation.
func (store *Store) refreshDraft(ctx context.Context, period string) error {
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status string
	err = tx.QueryRowContext(ctx, `SELECT status FROM payroll_periods WHERE period = ? FOR UPDATE`, period).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && status != PeriodDraft) {
		return nil // deleted or closed meanwhile: left as it is
	}
	if err != nil {
		return err
	}
	if err := refreshPeriodEntries(ctx, tx, period, false, false); err != nil {
		return err
	}
	return tx.Commit()
}

// draftRefresh is the recompute in flight of one store (single flight).
type draftRefresh struct {
	mu      sync.Mutex
	running bool
	again   bool
}

var draftRefreshes sync.Map // *Store → *draftRefresh

// refreshStaleDrafts runs RefreshStaleDrafts once at a time: called while
// one runs, it makes that one run again and returns. A failure is logged;
// the mark stays for the next run.
func (store *Store) refreshStaleDrafts() {
	value, _ := draftRefreshes.LoadOrStore(store, &draftRefresh{})
	flight := value.(*draftRefresh)
	flight.mu.Lock()
	if flight.running {
		flight.again = true
		flight.mu.Unlock()
		return
	}
	flight.running = true
	flight.mu.Unlock()
	for {
		if err := store.RefreshStaleDrafts(context.Background()); err != nil {
			log.Printf("store: recalcul des mois en préparation reporté: %v", err)
		}
		flight.mu.Lock()
		if !flight.again {
			flight.running = false
			flight.mu.Unlock()
			return
		}
		flight.again = false
		flight.mu.Unlock()
	}
}

// resumeStaleDrafts starts, in the background, a recompute left marked by
// an earlier run (called by Open).
func (store *Store) resumeStaleDrafts() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var marked bool
	if err := store.q().QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM app_settings WHERE key = ?)`, draftsStaleKey).Scan(&marked); err != nil || !marked {
		return
	}
	go store.refreshStaleDrafts()
}

// reconcileSeniorityAll is reconcileSeniority for every employee, set-based:
// one read of the fiches following the company setting whose resolved value
// differs (read from the parsed profile, whatever its formatting), one
// UPDATE. A damaged profile is left as it is. Runs on query (the caller's
// transaction).
func reconcileSeniorityAll(ctx context.Context, query seniorityQuerier) (int, error) {
	off, err := companySeniorityOff(ctx, query)
	if err != nil {
		return 0, err
	}
	rows, err := query.QueryContext(ctx, `SELECT id, COALESCE(profile_json, '') FROM employees
		WHERE lower(btrim(COALESCE(paie_profile(profile_json)->>'seniorityMode', ''))) NOT IN (?, ?)
		AND (COALESCE(paie_profile(profile_json)->>'seniorityOff', '') = 'true') IS DISTINCT FROM ?`,
		payroll.SeniorityOn, payroll.SeniorityOff, off)
	if err != nil {
		return 0, fmt.Errorf("prime d'ancienneté: %w", err)
	}
	type update struct {
		ID      string `json:"id"`
		Profile string `json:"profile"`
	}
	var updates []update
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			rows.Close()
			return 0, err
		}
		fields := map[string]json.RawMessage{}
		if strings.TrimSpace(raw) != "" && json.Unmarshal([]byte(raw), &fields) != nil {
			continue // a damaged profile is left as it is
		}
		if off {
			fields["seniorityOff"] = json.RawMessage("true")
		} else {
			delete(fields, "seniorityOff")
		}
		encoded, err := json.Marshal(fields)
		if err != nil {
			continue
		}
		updates = append(updates, update{id, string(encoded)})
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(updates) == 0 {
		return 0, nil
	}
	list, err := json.Marshal(updates)
	if err != nil {
		return 0, err
	}
	if _, err := query.ExecContext(ctx, `UPDATE employees AS e SET profile_json = v.profile
		FROM jsonb_to_recordset(?::jsonb) AS v(id text, profile text) WHERE e.id = v.id`, string(list)); err != nil {
		return 0, fmt.Errorf("prime d'ancienneté: %w", err)
	}
	return len(updates), nil
}
