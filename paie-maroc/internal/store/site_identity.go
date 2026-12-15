package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/mavalid"
)

// Site legal identity: when the sites of one installation are separate
// companies (own ICE, IF, RC, CNSS affiliation, letterhead), the payslips and
// HR documents of a site's employees carry that site's identity instead of
// the company settings. Every field is optional: an empty field falls back
// to the company settings, and a site without a letterhead uses the
// company letterhead. Stored in app_settings (part of every backup).

const siteIdentitiesKey = "site_identities"

// SiteIdentity overrides the company identity for one site.
type SiteIdentity struct {
	LegalName     string `json:"legalName"`
	Address       string `json:"address"`
	City          string `json:"city"`
	ICE           string `json:"ice"`
	IF            string `json:"if"`
	RC            string `json:"rc"`
	Patente       string `json:"patente"`
	AffiliateCNSS string `json:"affiliateCnss"`
	// Letterhead: nil = the company letterhead.
	Letterhead *hrdocs.Letterhead `json:"letterhead,omitempty"`
}

// Empty reports whether nothing overrides the company identity.
func (identity SiteIdentity) Empty() bool {
	return identity == (SiteIdentity{})
}

func (identity SiteIdentity) normalized() (SiteIdentity, error) {
	trim := strings.TrimSpace
	out := SiteIdentity{LegalName: trim(identity.LegalName), Address: trim(identity.Address), City: trim(identity.City)}
	for _, field := range []struct {
		name  string
		in    string
		check func(string) (string, error)
		out   *string
	}{
		{"ice", identity.ICE, mavalid.ICE, &out.ICE},
		{"if", identity.IF, mavalid.IF, &out.IF},
		{"rc", identity.RC, mavalid.RC, &out.RC},
		{"patente", identity.Patente, mavalid.TaxePro, &out.Patente},
		{"affiliateCnss", identity.AffiliateCNSS, mavalid.CNSSAffiliate, &out.AffiliateCNSS},
	} {
		if trim(field.in) == "" {
			continue
		}
		value, err := field.check(field.in)
		if err != nil {
			return SiteIdentity{}, fmt.Errorf("%s: %w", field.name, err)
		}
		*field.out = value
	}
	for name, value := range map[string]string{"legalName": out.LegalName, "address": out.Address, "city": out.City} {
		if len([]rune(value)) > 200 {
			return SiteIdentity{}, fmt.Errorf("%s: 200 caractères maximum", name)
		}
	}
	if identity.Letterhead != nil {
		letterhead := identity.Letterhead.Sanitized()
		if err := letterhead.Validate(); err != nil {
			return SiteIdentity{}, fmt.Errorf("letterhead: %w", err)
		}
		out.Letterhead = &letterhead
	}
	return out, nil
}

// GetSiteIdentities returns every site identity (by site id).
func (store *Store) GetSiteIdentities(ctx context.Context) (map[string]SiteIdentity, error) {
	identities := map[string]SiteIdentity{}
	if _, err := store.getSetting(ctx, siteIdentitiesKey, &identities); err != nil {
		return nil, err
	}
	if identities == nil {
		identities = map[string]SiteIdentity{}
	}
	return identities, nil
}

// GetSiteIdentity returns one site's identity (zero value: none).
func (store *Store) GetSiteIdentity(ctx context.Context, siteID string) (SiteIdentity, error) {
	identities, err := store.GetSiteIdentities(ctx)
	if err != nil {
		return SiteIdentity{}, err
	}
	return identities[normalizeSiteKey(siteID)], nil
}

// SaveSiteIdentity validates and stores a site's identity; an empty identity removes it.
func (store *Store) SaveSiteIdentity(ctx context.Context, siteID string, identity SiteIdentity) (SiteIdentity, error) {
	key := normalizeSiteKey(siteID)
	if key == "" {
		return SiteIdentity{}, fmt.Errorf("siteId: site requis")
	}
	exists, err := store.siteExists(ctx, key)
	if err != nil {
		return SiteIdentity{}, err
	}
	if !exists {
		return SiteIdentity{}, fmt.Errorf("siteId: site inconnu (%s)", key)
	}
	clean, err := identity.normalized()
	if err != nil {
		return SiteIdentity{}, err
	}
	identities, err := store.GetSiteIdentities(ctx)
	if err != nil {
		return SiteIdentity{}, err
	}
	if clean.Empty() {
		delete(identities, key)
	} else {
		identities[key] = clean
	}
	if err := store.setSetting(ctx, siteIdentitiesKey, identities); err != nil {
		return SiteIdentity{}, err
	}
	return clean, nil
}

func normalizeSiteKey(siteID string) string {
	siteID = strings.ToUpper(strings.TrimSpace(siteID))
	if siteID == "" {
		return "SITE-01"
	}
	return siteID
}

func (store *Store) siteExists(ctx context.Context, siteID string) (bool, error) {
	var exists bool
	err := store.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sites WHERE upper(id) = $1)`, siteID).Scan(&exists)
	return exists, err
}

// DocumentIdentity is the company and letterhead printed for a site's employee.
func (store *Store) DocumentIdentity(ctx context.Context, siteID string) (hrdocs.Company, hrdocs.Letterhead, error) {
	settings, err := store.GetCompanySettings(ctx)
	if err != nil {
		return hrdocs.Company{}, hrdocs.Letterhead{}, err
	}
	letterhead, err := store.GetLetterhead(ctx)
	if err != nil {
		return hrdocs.Company{}, hrdocs.Letterhead{}, err
	}
	company := hrdocs.Company{Name: settings.Name, Address: settings.Address, City: settings.City, ICE: settings.ICE, IF: settings.IF,
		RC: settings.RC, Patente: settings.Patente, AffiliateCNSS: settings.AffiliateCNSS}
	if siteID == "" {
		return company, letterhead, nil
	}
	identity, err := store.GetSiteIdentity(ctx, siteID)
	if err != nil {
		return hrdocs.Company{}, hrdocs.Letterhead{}, err
	}
	pick := func(override, base string) string {
		if override != "" {
			return override
		}
		return base
	}
	company = hrdocs.Company{
		Name: pick(identity.LegalName, company.Name), Address: pick(identity.Address, company.Address), City: pick(identity.City, company.City),
		ICE: pick(identity.ICE, company.ICE), IF: pick(identity.IF, company.IF), RC: pick(identity.RC, company.RC),
		Patente: pick(identity.Patente, company.Patente), AffiliateCNSS: pick(identity.AffiliateCNSS, company.AffiliateCNSS),
	}
	if identity.AffiliateCNSS == "" {
		// The site's own CNSS affiliation (Sites page) when it has one.
		var affiliate string
		err := store.db.QueryRowContext(ctx, `SELECT cnss_affiliate FROM sites WHERE upper(id) = $1`, normalizeSiteKey(siteID)).Scan(&affiliate)
		if err == nil && strings.TrimSpace(affiliate) != "" {
			company.AffiliateCNSS = strings.TrimSpace(affiliate)
		}
	}
	if identity.Letterhead != nil {
		letterhead = *identity.Letterhead
	}
	return company, letterhead, nil
}
