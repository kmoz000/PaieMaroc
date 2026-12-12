package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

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
	rows, err := store.db.QueryContext(ctx, `SELECT id, name, address, cnss_affiliate, rib,
		is_local, sync_endpoint, sync_token, use_wireguard, enabled, last_sync_at, last_sync_status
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
			&s.LastSyncAt, &s.LastSyncStatus,
		); err != nil {
			return nil, fmt.Errorf("décodage site: %w", err)
		}
		s.IsLocal = isLocal == 1
		s.UseWireGuard = useWG == 1
		s.Enabled = enabled == 1
		s.SyncToken = "" // redact secret from UI list
		sites = append(sites, s)
	}
	return sites, rows.Err()
}

func (store *Store) SiteByID(ctx context.Context, id string) (Site, error) {
	var s Site
	var isLocal, useWG, enabled int
	err := store.db.QueryRowContext(ctx, `SELECT id, name, address, cnss_affiliate, rib,
		is_local, sync_endpoint, sync_token, use_wireguard, enabled, last_sync_at, last_sync_status
		FROM sites WHERE id = ?`, strings.TrimSpace(id)).Scan(
		&s.ID, &s.Name, &s.Address, &s.CNSSAffiliate, &s.RIB,
		&isLocal, &s.SyncEndpoint, &s.SyncToken, &useWG, &enabled,
		&s.LastSyncAt, &s.LastSyncStatus,
	)
	if err != nil {
		return Site{}, fmt.Errorf("site introuvable: %w", err)
	}
	s.IsLocal = isLocal == 1
	s.UseWireGuard = useWG == 1
	s.Enabled = enabled == 1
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
	// Preserve existing token if omitted on update.
	if strings.TrimSpace(site.SyncToken) == "" {
		if existing, err := store.SiteByID(ctx, site.ID); err == nil {
			site.SyncToken = existing.SyncToken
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

	_, err := store.db.ExecContext(ctx, `INSERT INTO sites (
		id, name, address, cnss_affiliate, rib, is_local, sync_endpoint, sync_token, use_wireguard, enabled
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET
		name=excluded.name, address=excluded.address, cnss_affiliate=excluded.cnss_affiliate,
		rib=excluded.rib, is_local=excluded.is_local, sync_endpoint=excluded.sync_endpoint,
		sync_token=CASE WHEN excluded.sync_token <> '' THEN excluded.sync_token ELSE sites.sync_token END,
		use_wireguard=excluded.use_wireguard, enabled=excluded.enabled, updated_at=paie_now()`,
		site.ID, site.Name, strings.TrimSpace(site.Address), strings.TrimSpace(site.CNSSAffiliate),
		digits(site.RIB), isLocal, strings.TrimSpace(site.SyncEndpoint), strings.TrimSpace(site.SyncToken),
		useWG, enabled,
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
	// The employee check is part of the DELETE itself (no separate count
	// first). There is no foreign key, so an employee inserted concurrently
	// in another transaction can still slip in; this is not a hard guarantee.
	result, err := store.db.ExecContext(ctx, `DELETE FROM sites WHERE id = ?
		AND NOT EXISTS (SELECT 1 FROM employees WHERE upper(trim(site_id)) = ?)`, id, id)
	if err != nil {
		return fmt.Errorf("suppression site: %w", err)
	}
	if deleted, err := result.RowsAffected(); err == nil && deleted > 0 {
		return nil
	}
	var remaining int
	if err := store.db.QueryRowContext(ctx,
		`SELECT count(*) FROM employees WHERE upper(trim(site_id)) = ?`, id).Scan(&remaining); err != nil {
		return fmt.Errorf("suppression site: %w", err)
	}
	if remaining > 0 {
		return &SiteHasEmployeesError{SiteID: id, Count: remaining}
	}
	return nil
}

// SiteHasEmployeesError refuses deleting a site that employees still belong to.
type SiteHasEmployeesError struct {
	SiteID string
	Count  int
}

func (err *SiteHasEmployeesError) Error() string {
	return fmt.Sprintf("Ce site a encore %d salarié(s) : déplacez-les ou supprimez-les d'abord.", err.Count)
}

func (store *Store) RecordSiteSyncStatus(ctx context.Context, id, status string) {
	_, _ = store.db.ExecContext(ctx, `UPDATE sites SET last_sync_at=paie_now(), last_sync_status=? WHERE id=?`, status, id)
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
	rows, err := store.db.QueryContext(ctx, `SELECT site_id, month, employee_id, day, code FROM navette_entries`)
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
	tx, err := store.db.BeginTx(ctx, nil)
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
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return applied, nil
}
