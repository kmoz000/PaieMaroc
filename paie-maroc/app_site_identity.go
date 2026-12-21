package main

import (
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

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
	if err := app.relayAllow(relaysync.KindSiteIdentitySave, siteID); err != nil {
		return store.SiteIdentity{}, err
	}
	if err := app.snapshotBefore("site-identity", "Identité légale du site "+siteID); err != nil {
		return store.SiteIdentity{}, err
	}
	saved, err := app.store.SaveSiteIdentity(app.ctx, siteID, identity)
	if err == nil {
		// The whole identity (letterhead logo included, chunked when large).
		app.relayEmitChunked(relaysync.KindSiteIdentitySave, siteID, relaysync.SiteIdentityData{SiteID: relaySite(siteID), Identity: saved})
	}
	return saved, err
}

// GetSiteLetterheadLogos returns each site's letterhead logo (base64 PNG) for
// the site picker: only the logos, for any signed-in user, so every role sees
// the same picker. Sites without their own letterhead logo are left out.
func (app *App) GetSiteLetterheadLogos() (map[string]string, error) {
	if _, err := app.requireAuthenticated(); err != nil {
		return nil, err
	}
	identities, err := app.store.GetSiteIdentities(app.ctx)
	if err != nil {
		return nil, err
	}
	logos := map[string]string{}
	for siteID, identity := range identities {
		if identity.Letterhead != nil && identity.Letterhead.LogoPNG != "" {
			logos[siteID] = identity.Letterhead.LogoPNG
		}
	}
	return logos, nil
}
