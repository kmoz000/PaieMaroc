package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/imgasset"
)

// Optional pictures stored with their record (columns sites.logo and
// employees.photo / photo_thumb): part of every backup with their table,
// synchronised with site.save / employee.save. Values are normalised by
// imgasset before they get here and re-validated on every write, including
// writes coming from another instance.

// SetSiteLogo stores (or with "" removes) a site's picker logo.
func (store *Store) SetSiteLogo(ctx context.Context, siteID, logo string) (Site, error) {
	siteID = strings.ToUpper(strings.TrimSpace(siteID))
	logo = strings.TrimSpace(logo)
	if err := imgasset.ValidateLogo(logo); err != nil {
		return Site{}, err
	}
	result, err := store.q().ExecContext(ctx, `UPDATE sites SET logo = ?, updated_at = paie_now() WHERE id = ?`, logo, siteID)
	if err != nil {
		return Site{}, fmt.Errorf("logo du site: %w", err)
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return Site{}, errors.New("site introuvable")
	}
	saved, err := store.SiteByID(ctx, siteID)
	saved.SyncToken = ""
	return saved, err
}

// SetEmployeePhoto stores (or with "" removes) an employee's photo and its
// list thumbnail.
func (store *Store) SetEmployeePhoto(ctx context.Context, employeeID, photo string) error {
	employeeID = strings.TrimSpace(employeeID)
	photo = strings.TrimSpace(photo)
	if err := imgasset.ValidatePhoto(photo); err != nil {
		return err
	}
	thumb := ""
	if photo != "" {
		raw, _ := base64.StdEncoding.DecodeString(photo)
		small, err := imgasset.Thumb(raw)
		if err != nil {
			return err
		}
		thumb = base64.StdEncoding.EncodeToString(small)
	}
	result, err := store.q().ExecContext(ctx, `UPDATE employees SET photo = ?, photo_thumb = ? WHERE id = ?`, photo, thumb, employeeID)
	if err != nil {
		return fmt.Errorf("photo du salarié: %w", err)
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return errors.New("salarié introuvable")
	}
	return nil
}

// GetEmployeePhoto returns the stored photo ("" when none).
func (store *Store) GetEmployeePhoto(ctx context.Context, employeeID string) (string, error) {
	var photo string
	err := store.q().QueryRowContext(ctx, `SELECT photo FROM employees WHERE id = ?`, strings.TrimSpace(employeeID)).Scan(&photo)
	if err != nil {
		return "", errors.New("salarié introuvable")
	}
	return photo, nil
}

// EmployeePhotoThumbs returns the list thumbnails of the given employees that
// have a photo (id → base64 JPEG); siteAllowed, when set, filters by the
// employee's site.
func (store *Store) EmployeePhotoThumbs(ctx context.Context, ids []string, siteAllowed func(site string) bool) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := store.q().QueryContext(ctx, `SELECT id, site_id, photo_thumb FROM employees
		WHERE photo_thumb <> '' AND id IN (SELECT jsonb_array_elements_text(?::jsonb))`, string(list))
	if err != nil {
		return nil, fmt.Errorf("photos des salariés: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, site, thumb string
		if err := rows.Scan(&id, &site, &thumb); err != nil {
			return nil, err
		}
		if siteAllowed == nil || siteAllowed(site) {
			out[id] = thumb
		}
	}
	return out, rows.Err()
}

// EmployeePhotos returns every stored photo (id → base64 JPEG), for the
// group seed.
func (store *Store) EmployeePhotos(ctx context.Context) (map[string]string, error) {
	rows, err := store.q().QueryContext(ctx, `SELECT id, photo FROM employees WHERE photo <> ''`)
	if err != nil {
		return nil, fmt.Errorf("photos des salariés: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, photo string
		if err := rows.Scan(&id, &photo); err != nil {
			return nil, err
		}
		out[id] = photo
	}
	return out, rows.Err()
}
