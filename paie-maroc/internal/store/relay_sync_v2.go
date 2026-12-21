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

// SiteCloseDigest is one site's entry of a v2 period.close manifest: the
// number of staged snapshots of that site and their SnapshotDigest.
type SiteCloseDigest struct {
	Count  int    `json:"count"`
	Digest string `json:"digest"`
}

// SnapshotSite returns the site of a month snapshot (an employee JSON).
func SnapshotSite(snapshot string) string {
	var employee payroll.Employee
	if json.Unmarshal([]byte(snapshot), &employee) != nil {
		return ""
	}
	return employee.SiteID
}

func normalizedSite(site string) string {
	site = strings.ToUpper(strings.TrimSpace(site))
	if site == "" {
		return "SITE-01"
	}
	return site
}

// ApplyPeriodCloseSites closes a month from a v2 manifest for the sites this
// instance covers: for every covered site of the manifest, the staged
// snapshots of closeID for that site must match its count and digest; the
// month then holds exactly those frozen pays for the covered sites (entries
// of covered sites absent from the snapshots are removed, other sites'
// entries are left alone) and is closed.
func (store *Store) ApplyPeriodCloseSites(ctx context.Context, closeID, period, closedAt string, sites map[string]SiteCloseDigest, covers func(site string) bool) error {
	_, err := store.applyCloseSites(ctx, closeID, period, closedAt, sites, covers, false)
	return err
}

// ApplyPeriodArchive closes a month received for a poste that joined later
// (period.archive_close): like ApplyPeriodCloseSites, except that a month
// already closed here is left exactly as it is (its staged snapshots are
// dropped) and that a frozen pay whose employee is unknown here (moved to a
// site this poste does not hold) is skipped. It reports whether the month was
// written.
func (store *Store) ApplyPeriodArchive(ctx context.Context, closeID, period, closedAt string, sites map[string]SiteCloseDigest, covers func(site string) bool) (bool, error) {
	return store.applyCloseSites(ctx, closeID, period, closedAt, sites, covers, true)
}

func (store *Store) applyCloseSites(ctx context.Context, closeID, period, closedAt string, sites map[string]SiteCloseDigest, covers func(site string) bool, archive bool) (bool, error) {
	if !periodPattern.MatchString(period) {
		return false, errors.New("la période doit respecter AAAA-MM")
	}
	if covers == nil {
		covers = func(string) bool { return true }
	}
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if archive {
		var status string
		err := tx.QueryRowContext(ctx, `SELECT status FROM payroll_periods WHERE period = ? FOR UPDATE`, period).Scan(&status)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}
		if status == PeriodClosed {
			// A closed month stays as it is: drop the staged copy.
			if _, err := tx.ExecContext(ctx, `DELETE FROM relay_close_staging WHERE close_id = ?`, closeID); err != nil {
				return false, err
			}
			return false, tx.Commit()
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT employee_id, snapshot_json FROM relay_close_staging WHERE close_id = ? AND period = ?`, closeID, period)
	if err != nil {
		return false, err
	}
	bySite := map[string]map[string]string{}
	for rows.Next() {
		var id, snapshot string
		if err := rows.Scan(&id, &snapshot); err != nil {
			rows.Close()
			return false, err
		}
		site := normalizedSite(SnapshotSite(snapshot))
		if bySite[site] == nil {
			bySite[site] = map[string]string{}
		}
		bySite[site][id] = snapshot
	}
	if err := rows.Close(); err != nil {
		return false, err
	}
	selected := map[string]string{}
	for site, want := range sites {
		site = normalizedSite(site)
		if !covers(site) {
			continue
		}
		got := bySite[site]
		if len(got) != want.Count || (want.Count > 0 && SnapshotDigest(got) != want.Digest) {
			return false, fmt.Errorf("clôture %s : instantanés du site %s incomplets (%d reçus sur %d)", period, site, len(got), want.Count)
		}
		for id, snapshot := range got {
			selected[id] = snapshot
		}
	}
	// Remove the entries of covered sites that the closed month does not hold.
	entries, err := tx.QueryContext(ctx, `SELECT pe.employee_id, COALESCE(e.site_id, '') FROM payroll_entries pe
		LEFT JOIN employees e ON e.id = pe.employee_id WHERE pe.period = ?`, period)
	if err != nil {
		return false, err
	}
	var drop []string
	for entries.Next() {
		var id, site string
		if err := entries.Scan(&id, &site); err != nil {
			entries.Close()
			return false, err
		}
		if _, kept := selected[id]; !kept && covers(normalizedSite(site)) {
			drop = append(drop, id)
		}
	}
	if err := entries.Close(); err != nil {
		return false, err
	}
	for _, id := range drop {
		if _, err := tx.ExecContext(ctx, `DELETE FROM payroll_entries WHERE period = ? AND employee_id = ?`, period, id); err != nil {
			return false, fmt.Errorf("clôture %s: %w", period, err)
		}
	}
	if archive {
		for id := range selected {
			var known bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM employees WHERE id = ?)`, id).Scan(&known); err != nil {
				return false, err
			}
			if !known {
				delete(selected, id) // moved to a site this poste does not hold
			}
		}
	}
	if err := writeClosedMonth(ctx, tx, closeID, period, closedAt, selected); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
