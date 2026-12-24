package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/imgasset"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Optional pictures: a site's logo (top-bar site picker) and an employee's
// photo (fiche salarié, Collaborateurs list). Uploads are PNG or JPEG of at
// most 2 MB (base64 or data: URL), decoded and re-encoded server-side
// (internal/imgasset); stored with their record, backed up with it and
// synchronised with site.save / employee.save.

// refusedPicture prefixes an upload refusal with what was refused (« Logo
// refusé : format HEIC non pris en charge… »); the stored picture is untouched.
func refusedPicture(what string, err error) error {
	return fmt.Errorf("%s : %w", what, err)
}

// SetSiteLogo sets a site's logo from an upload, or removes it when content
// is empty (administrators only). Returns the saved site.
func (app *App) SetSiteLogo(siteID string, contentBase64 string) (store.Site, error) {
	if _, err := app.requireAdmin(); err != nil {
		return store.Site{}, err
	}
	siteID = strings.ToUpper(strings.TrimSpace(siteID))
	logo := ""
	if strings.TrimSpace(contentBase64) != "" {
		data, err := imgasset.DecodeUpload(contentBase64)
		if err != nil {
			return store.Site{}, refusedPicture("Logo refusé", err)
		}
		normalized, err := imgasset.SiteLogo(data)
		if err != nil {
			return store.Site{}, refusedPicture("Logo refusé", err)
		}
		logo = base64.StdEncoding.EncodeToString(normalized)
	}
	release, err := app.relayEdit(relaysync.KindSiteSave, siteID)
	defer release()
	if err != nil {
		return store.Site{}, err
	}
	saved, err := app.store.SetSiteLogo(app.ctx, siteID, logo)
	if err != nil {
		return store.Site{}, err
	}
	data := siteData(saved)
	data.Logo = &logo // "" tells the peers to remove theirs
	app.relayEmit(relaysync.KindSiteSave, saved.ID, data)
	return saved, nil
}

// SetEmployeePhoto sets an employee's photo from an upload, or removes it
// when content is empty. Returns the stored photo (base64 JPEG, "" = none).
func (app *App) SetEmployeePhoto(employeeID string, contentBase64 string) (string, error) {
	user, err := app.requireAnyModule(modulesEmployeeEdit...)
	if err != nil {
		return "", err
	}
	employee, err := app.store.GetEmployee(app.ctx, strings.TrimSpace(employeeID))
	if err != nil {
		return "", errors.New("salarié introuvable : enregistrez d'abord la fiche")
	}
	if !siteAllowed(user, employee.SiteID) {
		return "", errSiteRestricted
	}
	photo := ""
	if strings.TrimSpace(contentBase64) != "" {
		data, err := imgasset.DecodeUpload(contentBase64)
		if err != nil {
			return "", refusedPicture("Photo refusée", err)
		}
		normalized, err := imgasset.EmployeePhoto(data)
		if err != nil {
			return "", refusedPicture("Photo refusée", err)
		}
		photo = base64.StdEncoding.EncodeToString(normalized)
	}
	release, err := app.relayEdit(relaysync.KindEmployeeSave, employee.SiteID)
	defer release()
	if err != nil {
		return "", err
	}
	if err := app.store.SetEmployeePhoto(app.actorContext(user), employee.ID, photo); err != nil {
		return "", err
	}
	app.relayEmit(relaysync.KindEmployeeSave, employee.SiteID, relaysync.EmployeeSaveData{Employee: employee, Photo: &photo})
	return photo, nil
}

// GetEmployeePhoto returns an employee's photo (base64 JPEG, "" = none).
func (app *App) GetEmployeePhoto(employeeID string) (string, error) {
	user, err := app.requireAnyModule(modulesEmployeeData...)
	if err != nil {
		return "", err
	}
	if err := app.requireEmployeeSite(user, employeeID); err != nil {
		return "", err
	}
	return app.store.GetEmployeePhoto(app.ctx, employeeID)
}

// GetEmployeePhotoThumbs returns the 64 px thumbnails of the given employees
// that have a photo (id → base64 JPEG), for the lists. At most 1000 ids.
func (app *App) GetEmployeePhotoThumbs(employeeIDs []string) (map[string]string, error) {
	user, err := app.requireAnyModule(modulesEmployeeData...)
	if err != nil {
		return nil, err
	}
	if len(employeeIDs) > 1000 {
		employeeIDs = employeeIDs[:1000]
	}
	var allowed func(string) bool
	if allowedSites(user) != nil {
		allowed = func(site string) bool { return siteAllowed(user, site) }
	}
	return app.store.EmployeePhotoThumbs(app.ctx, employeeIDs, allowed)
}
