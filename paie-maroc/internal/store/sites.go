package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/mavalid"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

type Site struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Address        string `json:"address"`
	CNSSAffiliate  string `json:"cnssAffiliate"`
	RIB            string `json:"rib"`
	IsLocal        bool   `json:"isLocal"`
	SyncEndpoint   string `json:"syncEndpoint"`
	SyncToken      string `json:"syncToken,omitempty"`
	UseWireGuard   bool   `json:"useWireGuard"`
	Enabled        bool   `json:"enabled"`
	LastSyncAt     string `json:"lastSyncAt"`
	LastSyncStatus string `json:"lastSyncStatus"`
	// Color is the site's frame colour (one of SiteColorPalette, "#RRGGBB").
	// Empty on save means "assign automatically".
	Color string `json:"color"`
	// TokenCheckedAt / TokenCheckStatus record the last « Vérifier le jeton ».
	TokenCheckedAt   string `json:"tokenCheckedAt"`
	TokenCheckStatus string `json:"tokenCheckStatus"`
	// HasSyncToken tells the UI a token is stored without revealing it.
	HasSyncToken bool `json:"hasSyncToken"`
	// Logo is the optional picker logo (base64 PNG, 128 px square; "" =
	// initials). SaveSite never changes it: see SetSiteLogo.
	Logo string `json:"logo"`
}

type SyncSnapshot struct {
	OriginSiteID string             `json:"originSiteId"`
	GeneratedAt  string             `json:"generatedAt"`
	Sites        []Site             `json:"sites"`
	Employees    []payroll.Employee `json:"employees"`
	Navette      []NavetteEntry     `json:"navette"`
}

func decodeJSONString(raw string, target any) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	return json.Unmarshal([]byte(raw), target)
}

func (store *Store) ListSites(ctx context.Context) ([]Site, error) {
	rows, err := store.q().QueryContext(ctx, `SELECT id, name, address, cnss_affiliate, rib,
		is_local, sync_endpoint, sync_token, use_wireguard, enabled, last_sync_at, last_sync_status,
		color, token_checked_at, token_check_status, logo
		FROM sites ORDER BY is_local DESC, id`)
	if err != nil {
		return nil, fmt.Errorf("lecture des sites: %w", err)
	}
	defer rows.Close()

	sites := []Site{}
	for rows.Next() {
		var s Site
		var isLocal, useWG, enabled int
		if err := rows.Scan(
			&s.ID, &s.Name, &s.Address, &s.CNSSAffiliate, &s.RIB,
			&isLocal, &s.SyncEndpoint, &s.SyncToken, &useWG, &enabled,
			&s.LastSyncAt, &s.LastSyncStatus, &s.Color, &s.TokenCheckedAt, &s.TokenCheckStatus, &s.Logo,
		); err != nil {
			return nil, fmt.Errorf("décodage site: %w", err)
		}
		s.IsLocal = isLocal == 1
		s.UseWireGuard = useWG == 1
		s.Enabled = enabled == 1
		s.HasSyncToken = s.SyncToken != ""
		s.SyncToken = "" // redact secret from UI list
		sites = append(sites, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	// Sites from older versions or old backups have no colour yet: assign
	// them deterministically (id order) and persist, so every instance agrees.
	if assignMissingSiteColors(sites) {
		for _, s := range sites {
			if _, err := store.q().ExecContext(ctx, `UPDATE sites SET color = ? WHERE id = ? AND color <> ?`, s.Color, s.ID, s.Color); err != nil {
				return nil, fmt.Errorf("couleur du site: %w", err)
			}
		}
	}
	return sites, nil
}

func (store *Store) SiteByID(ctx context.Context, id string) (Site, error) {
	var s Site
	var isLocal, useWG, enabled int
	err := store.q().QueryRowContext(ctx, `SELECT id, name, address, cnss_affiliate, rib,
		is_local, sync_endpoint, sync_token, use_wireguard, enabled, last_sync_at, last_sync_status,
		color, token_checked_at, token_check_status, logo
		FROM sites WHERE id = ?`, strings.TrimSpace(id)).Scan(
		&s.ID, &s.Name, &s.Address, &s.CNSSAffiliate, &s.RIB,
		&isLocal, &s.SyncEndpoint, &s.SyncToken, &useWG, &enabled,
		&s.LastSyncAt, &s.LastSyncStatus, &s.Color, &s.TokenCheckedAt, &s.TokenCheckStatus, &s.Logo,
	)
	if err != nil {
		return Site{}, fmt.Errorf("site introuvable: %w", err)
	}
	s.IsLocal = isLocal == 1
	s.UseWireGuard = useWG == 1
	s.Enabled = enabled == 1
	s.HasSyncToken = s.SyncToken != ""
	return s, nil
}

func (store *Store) SaveSite(ctx context.Context, site Site) (Site, error) {
	site.ID = strings.ToUpper(strings.TrimSpace(site.ID))
	site.Name = strings.TrimSpace(site.Name)
	if site.ID == "" {
		return Site{}, errors.New("id: identifiant du site requis (ex. SITE-01)")
	}
	if site.Name == "" {
		return Site{}, errors.New("name: nom du site requis")
	}
	if err := validateSiteIdentity(&site); err != nil {
		return Site{}, err
	}
	color, err := NormalizeSiteColor(site.Color)
	if err != nil {
		return Site{}, err
	}
	site.Color = color
	existing, existingErr := store.SiteByID(ctx, site.ID)
	// Preserve existing token if omitted on update.
	if strings.TrimSpace(site.SyncToken) == "" && existingErr == nil {
		site.SyncToken = existing.SyncToken
	}
	if site.Color == "" {
		if existingErr == nil && existing.Color != "" {
			site.Color = existing.Color
		} else {
			others, err := store.siteColors(ctx, site.ID)
			if err != nil {
				return Site{}, err
			}
			site.Color = DefaultSiteColor(others)
		}
	}
	isLocal, useWG, enabled := 0, 0, 0
	if site.IsLocal {
		isLocal = 1
	}
	if site.UseWireGuard {
		useWG = 1
	}
	if site.Enabled {
		enabled = 1
	}

	_, err = store.q().ExecContext(ctx, `INSERT INTO sites (
		id, name, address, cnss_affiliate, rib, is_local, sync_endpoint, sync_token, use_wireguard, enabled, color
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET
		name=excluded.name, address=excluded.address, cnss_affiliate=excluded.cnss_affiliate,
		rib=excluded.rib, is_local=excluded.is_local, sync_endpoint=excluded.sync_endpoint,
		sync_token=CASE WHEN excluded.sync_token <> '' THEN excluded.sync_token ELSE sites.sync_token END,
		use_wireguard=excluded.use_wireguard, enabled=excluded.enabled, color=excluded.color, updated_at=paie_now()`,
		site.ID, site.Name, strings.TrimSpace(site.Address), strings.TrimSpace(site.CNSSAffiliate),
		digits(site.RIB), isLocal, strings.TrimSpace(site.SyncEndpoint), strings.TrimSpace(site.SyncToken),
		useWG, enabled, site.Color,
	)
	if err != nil {
		return Site{}, fmt.Errorf("enregistrement site: %w", err)
	}
	saved, err := store.SiteByID(ctx, site.ID)
	if err == nil {
		saved.SyncToken = ""
	}
	return saved, err
}

func (store *Store) DeleteSite(ctx context.Context, id string) error {
	id = strings.ToUpper(strings.TrimSpace(id))
	if id == "" || id == "SITE-01" {
		return errors.New("le site principal ne peut pas être supprimé")
	}
	// There is no foreign key from employees to sites: the employee table is
	// locked against writes (SHARE) for this short transaction, so no
	// employee can be added to the site between the check and the delete.
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("suppression site: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `LOCK TABLE employees IN SHARE MODE`); err != nil {
		return fmt.Errorf("suppression site: %w", err)
	}
	var remaining int
	if err := tx.QueryRowContext(ctx,
		`SELECT count(*) FROM employees WHERE upper(trim(site_id)) = ?`, id).Scan(&remaining); err != nil {
		return fmt.Errorf("suppression site: %w", err)
	}
	if remaining > 0 {
		return &SiteHasEmployeesError{SiteID: id, Count: remaining}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sites WHERE id = ?`, id); err != nil {
		return fmt.Errorf("suppression site: %w", err)
	}
	return tx.Commit()
}

// SiteHasEmployeesError refuses deleting a site that employees still belong to.
type SiteHasEmployeesError struct {
	SiteID string
	Count  int
}

func (err *SiteHasEmployeesError) Error() string {
	return fmt.Sprintf("Ce site a encore %d salarié(s) : déplacez-les ou supprimez-les d'abord.", err.Count)
}

// siteColors returns the colours of every site except exceptID.
func (store *Store) siteColors(ctx context.Context, exceptID string) ([]string, error) {
	rows, err := store.q().QueryContext(ctx, `SELECT color FROM sites WHERE id <> ? ORDER BY id`, exceptID)
	if err != nil {
		return nil, fmt.Errorf("couleur du site: %w", err)
	}
	defer rows.Close()
	var colors []string
	for rows.Next() {
		var color string
		if err := rows.Scan(&color); err != nil {
			return nil, err
		}
		colors = append(colors, color)
	}
	return colors, rows.Err()
}

// RecordSiteTokenCheck stores the result of the last sync-token verification.
func (store *Store) RecordSiteTokenCheck(ctx context.Context, id, status string) error {
	_, err := store.q().ExecContext(ctx, `UPDATE sites SET token_checked_at=paie_now(), token_check_status=? WHERE id=?`, status, id)
	return err
}

// SetSiteSyncToken replaces a site's sync token (the token is never read back by the UI).
func (store *Store) SetSiteSyncToken(ctx context.Context, id, token string) error {
	result, err := store.q().ExecContext(ctx, `UPDATE sites SET sync_token=?, token_checked_at='', token_check_status='', updated_at=paie_now() WHERE id=?`,
		token, strings.ToUpper(strings.TrimSpace(id)))
	if err != nil {
		return fmt.Errorf("jeton du site: %w", err)
	}
	if n, err := result.RowsAffected(); err == nil && n == 0 {
		return errors.New("site introuvable")
	}
	return nil
}

func (store *Store) RecordSiteSyncStatus(ctx context.Context, id, status string) {
	_, _ = store.q().ExecContext(ctx, `UPDATE sites SET last_sync_at=paie_now(), last_sync_status=? WHERE id=?`, status, id)
}

func (store *Store) ExportSyncSnapshot(ctx context.Context, originSiteID string) (SyncSnapshot, error) {
	sites, err := store.ListSites(ctx)
	if err != nil {
		return SyncSnapshot{}, err
	}
	var employees []payroll.Employee
	if err := store.WalkPayroll(ctx, func(res payroll.Result) error {
		employees = append(employees, res.Employee)
		return nil
	}); err != nil {
		return SyncSnapshot{}, err
	}
	rows, err := store.q().QueryContext(ctx, `SELECT site_id, month, employee_id, day, code FROM navette_entries`)
	if err != nil {
		return SyncSnapshot{}, err
	}
	defer rows.Close()
	var nav []NavetteEntry
	for rows.Next() {
		var e NavetteEntry
		if err := rows.Scan(&e.SiteID, &e.Month, &e.EmployeeID, &e.Day, &e.Code); err != nil {
			return SyncSnapshot{}, err
		}
		nav = append(nav, e)
	}
	return SyncSnapshot{
		OriginSiteID: originSiteID,
		Sites:        sites,
		Employees:    employees,
		Navette:      nav,
	}, rows.Err()
}

func (store *Store) ApplySyncSnapshot(ctx context.Context, snap SyncSnapshot) (int, error) {
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	// A remote site is only trusted for its own employees: an employee that
	// already belongs locally to another site (identity, RIB, salary) is never
	// overwritten, and new employees are attached to the origin site.
	origin := strings.TrimSpace(snap.OriginSiteID)
	if origin == "" {
		return 0, errors.New("instantané de synchronisation sans site d'origine")
	}
	siteOf := func(employeeID string) (string, bool, error) {
		var site string
		err := tx.QueryRowContext(ctx, `SELECT site_id FROM employees WHERE id = ?`, strings.TrimSpace(employeeID)).Scan(&site)
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}
		return site, err == nil, err
	}
	applied := 0
	for _, emp := range snap.Employees {
		if issues := payroll.Validate(emp); len(issues) > 0 {
			continue
		}
		local, exists, err := siteOf(emp.ID)
		if err != nil {
			return applied, err
		}
		if exists && local != origin {
			continue
		}
		emp.SiteID = origin
		if _, err := tx.ExecContext(ctx, upsertSQL, employeeArgs(emp)...); err != nil {
			return applied, err
		}
		applied++
	}
	for _, n := range snap.Navette {
		if n.Month == "" || n.EmployeeID == "" || n.Day < 1 || n.Day > 31 || !validNavetteCodes[n.Code] {
			continue
		}
		if n.Code == "" {
			continue
		}
		if local, exists, err := siteOf(n.EmployeeID); err != nil {
			return applied, err
		} else if !exists || local != origin {
			continue
		}
		n.SiteID = origin
		if _, err := tx.ExecContext(ctx, `INSERT INTO navette_entries (site_id, month, employee_id, day, code)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(month, employee_id, day) DO UPDATE SET
				site_id=excluded.site_id, code=excluded.code, updated_at=paie_now()`,
			n.SiteID, n.Month, n.EmployeeID, n.Day, n.Code); err != nil {
			return applied, err
		}
		applied++
	}
	changed, err := reconcileSeniorityAll(ctx, tx)
	if err != nil {
		return 0, err
	}
	// The draft months use the profiles and navette received: recomputed
	// after the commit (marked first: a recompute lost to a quit runs at the
	// next start).
	stale := applied > 0 || changed > 0
	if stale {
		if err := markDraftsStale(ctx, tx); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if stale {
		afterCommit(ctx, store.refreshStaleDrafts)
	}
	return applied, nil
}

// validateSiteIdentity normalises and checks the site's name, address, CNSS
// affiliate number and RIB (internal/mavalid; empty identifiers are allowed).
// Errors carry the "field: " prefix the site form maps to its inputs.
func validateSiteIdentity(site *Site) error {
	var err error
	if site.Name, err = mavalid.Text(site.Name, mavalid.NameMaxLength); err != nil {
		return fmt.Errorf("name: %s", err.Error())
	}
	if site.Address, err = mavalid.Text(site.Address, mavalid.AddressMaxLength); err != nil {
		return fmt.Errorf("address: %s", err.Error())
	}
	if site.CNSSAffiliate, err = mavalid.CNSSAffiliate(site.CNSSAffiliate); err != nil {
		return fmt.Errorf("cnssAffiliate: %s", err.Error())
	}
	if site.RIB, err = mavalid.RIB(site.RIB); err != nil {
		return fmt.Errorf("rib: %s", err.Error())
	}
	return nil
}

// ValidateSite applies SaveSite's checks of a site's values (id, name,
// identity fields, colour) without writing anything (sync strict apply).
func ValidateSite(site Site) error {
	if strings.TrimSpace(site.ID) == "" {
		return errors.New("id: identifiant du site requis (ex. SITE-01)")
	}
	if strings.TrimSpace(site.Name) == "" {
		return errors.New("name: nom du site requis")
	}
	if err := validateSiteIdentity(&site); err != nil {
		return err
	}
	_, err := NormalizeSiteColor(site.Color)
	return err
}
