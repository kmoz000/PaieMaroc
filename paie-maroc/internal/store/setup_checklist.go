package store

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
)

// SetupChecklistKey is the app_settings key of the « Configuration de
// l'entreprise » checklist (manual confirmations and the dismissed flag).
const SetupChecklistKey = "setup_checklist"

// SetupStepIDs are the steps of the checklist; any other id sent by a client
// is dropped on save.
var SetupStepIDs = []string{
	"company", "letterhead", "sites", "users", "employees", "payroll",
	"devices", "period", "sage", "backup", "sync", "updates",
}

// SetupChecklist is what the user decided: steps marked « fait » by hand and
// whether the panel is hidden. Facts are recomputed on every read and never
// stored.
type SetupChecklist struct {
	Confirmed []string   `json:"confirmed"`
	Dismissed bool       `json:"dismissed"`
	Facts     SetupFacts `json:"facts"`
}

// SetupSiteFacts is the state of one site for « Terminer la configuration du site ».
type SetupSiteFacts struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Color            string `json:"color"`
	IsLocal          bool   `json:"isLocal"`
	HasCNSSAffiliate bool   `json:"hasCnssAffiliate"`
	HasRIB           bool   `json:"hasRib"`
	HasSyncEndpoint  bool   `json:"hasSyncEndpoint"`
	HasSyncToken     bool   `json:"hasSyncToken"`
	Employees        int    `json:"employees"`
}

// SetupFacts are counts and flags read from real data so the checklist ticks
// itself. Only counts: no employee row is loaded.
type SetupFacts struct {
	CompanyMissing []string         `json:"companyMissing"`
	HasLogo        bool             `json:"hasLogo"`
	SageMapped     bool             `json:"sageMapped"`
	Sites          []SetupSiteFacts `json:"sites"`
	NonAdminUsers  int              `json:"nonAdminUsers"`
	Employees      int              `json:"employees"`
	Periods        int              `json:"periods"`
	Devices        int              `json:"devices"`
	// Filled by the App from the relay engine (not stored here).
	RelayConfigured   bool   `json:"relayConfigured"`
	RelayDailyBackup  bool   `json:"relayDailyBackup"`
	RelayLastBackupAt string `json:"relayLastBackupAt"`
}

// NormalizeSetupChecklist keeps known, unique step ids in a stable order.
func NormalizeSetupChecklist(checklist SetupChecklist) SetupChecklist {
	known := map[string]bool{}
	for _, id := range SetupStepIDs {
		known[id] = true
	}
	seen := map[string]bool{}
	confirmed := []string{}
	for _, id := range checklist.Confirmed {
		id = strings.TrimSpace(id)
		if known[id] && !seen[id] {
			seen[id] = true
			confirmed = append(confirmed, id)
		}
	}
	sort.Strings(confirmed)
	return SetupChecklist{Confirmed: confirmed, Dismissed: checklist.Dismissed}
}

// GetSetupChecklist returns the stored decisions (facts left empty).
func (store *Store) GetSetupChecklist(ctx context.Context) (SetupChecklist, error) {
	checklist := SetupChecklist{}
	if _, err := store.getSetting(ctx, SetupChecklistKey, &checklist); err != nil {
		return SetupChecklist{}, err
	}
	return NormalizeSetupChecklist(checklist), nil
}

// SaveSetupChecklist stores the decisions; facts sent by the client are ignored.
func (store *Store) SaveSetupChecklist(ctx context.Context, checklist SetupChecklist) (SetupChecklist, error) {
	checklist = NormalizeSetupChecklist(checklist)
	stored := struct {
		Confirmed []string `json:"confirmed"`
		Dismissed bool     `json:"dismissed"`
	}{checklist.Confirmed, checklist.Dismissed}
	if err := store.setSetting(ctx, SetupChecklistKey, stored); err != nil {
		return SetupChecklist{}, err
	}
	return checklist, nil
}

// SetupFacts computes the auto-ticks from counts (relay fields excepted).
func (store *Store) SetupFacts(ctx context.Context) (SetupFacts, error) {
	facts := SetupFacts{CompanyMissing: []string{}, Sites: []SetupSiteFacts{}}

	company := CompanySettings{}
	companySaved, err := store.getSetting(ctx, "company", &company)
	if err != nil {
		return facts, err
	}
	for _, field := range []struct{ value, label string }{
		{company.Name, "Raison sociale"}, {company.ICE, "ICE"}, {company.IF, "IF"},
		{company.RC, "RC"}, {company.AffiliateCNSS, "N° CNSS"}, {company.RIB, "RIB"},
	} {
		if strings.TrimSpace(field.value) == "" {
			facts.CompanyMissing = append(facts.CompanyMissing, field.label)
		}
	}
	// The first-run wizard saves the default CGNC accounts: only a mapping the
	// user changed ticks the step (keeping the defaults is a manual confirm).
	sage := company.Sage
	defaults := exporter.DefaultSageConfig()
	// The AMO default up to v0.5.29 (4445) is still a default, not a mapping.
	legacyDefaults := defaults
	legacyDefaults.AMO.Account = exporter.LegacyAMOAccount
	facts.SageMapped = companySaved && strings.TrimSpace(sage.JournalCode) != "" &&
		!reflect.DeepEqual(sageMapping(sage), sageMapping(defaults)) &&
		!reflect.DeepEqual(sageMapping(sage), sageMapping(legacyDefaults))
	for _, account := range []string{sage.Gross.Account, sage.EmployerSocial.Account, sage.NetPay.Account,
		sage.CNSS.Account, sage.AMO.Account, sage.IncomeTax.Account} {
		if strings.TrimSpace(account) == "" {
			facts.SageMapped = false
		}
	}

	letterhead, err := store.GetLetterhead(ctx)
	if err != nil {
		return facts, err
	}
	facts.HasLogo = strings.TrimSpace(letterhead.LogoPNG) != ""

	perSite := map[string]int{}
	rows, err := store.q().QueryContext(ctx, `SELECT site_id, COUNT(*) FROM employees GROUP BY site_id`)
	if err != nil {
		return facts, fmt.Errorf("comptage des salariés: %w", err)
	}
	for rows.Next() {
		var site string
		var count int
		if err := rows.Scan(&site, &count); err != nil {
			rows.Close()
			return facts, err
		}
		perSite[strings.ToUpper(site)] += count
		facts.Employees += count
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return facts, err
	}

	sites, err := store.ListSites(ctx)
	if err != nil {
		return facts, err
	}
	for _, site := range sites {
		facts.Sites = append(facts.Sites, SetupSiteFacts{
			ID: site.ID, Name: site.Name, Color: site.Color, IsLocal: site.IsLocal,
			HasCNSSAffiliate: strings.TrimSpace(site.CNSSAffiliate) != "",
			HasRIB:           strings.TrimSpace(site.RIB) != "",
			HasSyncEndpoint:  strings.TrimSpace(site.SyncEndpoint) != "",
			HasSyncToken:     strings.TrimSpace(site.SyncToken) != "",
			Employees:        perSite[strings.ToUpper(site.ID)],
		})
	}

	for _, count := range []struct {
		query  string
		target *int
	}{
		{`SELECT COUNT(*) FROM users WHERE role <> 'admin' AND enabled = 1`, &facts.NonAdminUsers},
		{`SELECT COUNT(*) FROM payroll_periods`, &facts.Periods},
		{`SELECT COUNT(*) FROM attendance_devices`, &facts.Devices},
	} {
		if err := store.q().QueryRowContext(ctx, count.query).Scan(count.target); err != nil {
			return facts, fmt.Errorf("comptage configuration: %w", err)
		}
	}
	return facts, nil
}

// sageMapping is the part of the Sage settings a user maps (journal and
// accounts); formatting flags are left out.
func sageMapping(sage exporter.SageConfig) []any {
	return []any{strings.TrimSpace(sage.JournalCode), sage.Gross, sage.EmployerSocial, sage.NetPay, sage.Advances,
		sage.CNSS, sage.AMO, sage.CIMR, sage.Mutuelle, sage.IncomeTax, sage.OtherDeductions}
}
