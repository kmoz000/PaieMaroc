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
	return app.saveSiteIdentity(siteID, identity, nil)
}

// SaveSiteIdentityEdit saves a site identity edited in a form: only the
// fields changed in the form (versus base, as loaded) go over the current one.
func (app *App) SaveSiteIdentityEdit(siteID string, base, identity store.SiteIdentity) (store.SiteIdentity, error) {
	current, err := app.store.GetSiteIdentity(app.ctx, siteID)
	if err != nil {
		return store.SiteIdentity{}, err
	}
	var merged store.SiteIdentity
	edited, err := formEdit(base, identity, current, &merged)
	if err != nil {
		return store.SiteIdentity{}, err
	}
	return app.saveSiteIdentity(siteID, merged, edited)
}

func (app *App) saveSiteIdentity(siteID string, identity store.SiteIdentity, edited []string) (store.SiteIdentity, error) {
	if _, err := app.requireAdmin(); err != nil {
		return store.SiteIdentity{}, err
	}
	release, err := app.relayEdit(relaysync.KindSiteIdentitySave, siteID)
	defer release()
	if err != nil {
		return store.SiteIdentity{}, err
	}
	if err := app.snapshotBefore("site-identity", "Identité légale du site "+siteID); err != nil {
		return store.SiteIdentity{}, err
	}
	saved, err := app.store.SaveSiteIdentity(app.ctx, siteID, identity)
	if err == nil {
		// The whole identity (letterhead logo included, chunked when large).
		app.relayEmitChunkedEdited(relaysync.KindSiteIdentitySave, siteID, relaysync.SiteIdentityData{SiteID: relaySite(siteID), Identity: saved}, edited)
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
