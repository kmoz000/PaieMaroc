package main

import "github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"

// GetSiteIdentities returns the legal identity (and letterhead) of every site
// that is a separate company; sites without one use the company settings.
func (app *App) GetSiteIdentities() (map[string]store.SiteIdentity, error) {
	if _, err := app.requireAnyModule(modulesCompany...); err != nil {
		return nil, err
	}
	return app.store.GetSiteIdentities(app.ctx)
}

// SaveSiteIdentity sets a site's own legal name, ICE, IF, RC, patente, CNSS
// affiliation, address and letterhead (administrators only). Empty fields
// fall back to the company settings; an empty identity removes the override.
func (app *App) SaveSiteIdentity(siteID string, identity store.SiteIdentity) (store.SiteIdentity, error) {
	if _, err := app.requireAdmin(); err != nil {
		return store.SiteIdentity{}, err
	}
	if err := app.snapshotBefore("site-identity", "Identité légale du site "+siteID); err != nil {
		return store.SiteIdentity{}, err
	}
	return app.store.SaveSiteIdentity(app.ctx, siteID, identity)
}
