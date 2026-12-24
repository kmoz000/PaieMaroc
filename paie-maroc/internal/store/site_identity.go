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

// ApplyRemoteSiteIdentity stores a site identity received from the group:
// same rules as SaveSiteIdentity, except the site record need not exist
// here (a branch holds only its own sites; the identity is printed for
// documents of any site and is kept until the site arrives, if ever).
func (store *Store) ApplyRemoteSiteIdentity(ctx context.Context, siteID string, identity SiteIdentity) error {
	key := normalizeSiteKey(siteID)
	clean, err := identity.normalized()
	if err != nil {
		return err
	}
	identities, err := store.GetSiteIdentities(ctx)
	if err != nil {
		return err
	}
	if clean.Empty() {
		delete(identities, key)
	} else {
		identities[key] = clean
	}
	return store.setSetting(ctx, siteIdentitiesKey, identities)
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
	err := store.q().QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sites WHERE upper(id) = $1)`, siteID).Scan(&exists)
	return exists, err
}

// DocumentIdentity is the company and letterhead printed for a site's employee.
func (store *Store) DocumentIdentity(ctx context.Context, siteID string) (hrdocs.Company, hrdocs.Letterhead, error) {
	identities, err := store.DocumentIdentities(ctx)
	if err != nil {
		return hrdocs.Company{}, hrdocs.Letterhead{}, err
	}
	if siteID == "" {
		return identities.Default()
	}
	company, letterhead := identities.For(siteID)
	return *company, *letterhead, nil
}

// SiteDocumentIdentities resolves the printed identity of any site from one
// read of the settings (company, letterhead, site identities, site CNSS
// affiliations): a batch of payslips reads them once, not once per slip, and
// every slip of a site shares the same Company / Letterhead values.
type SiteDocumentIdentities struct {
	company    hrdocs.Company
	letterhead hrdocs.Letterhead
	identities map[string]SiteIdentity
	affiliates map[string]string
	resolved   map[string]resolvedIdentity
}

type resolvedIdentity struct {
	company    *hrdocs.Company
	letterhead *hrdocs.Letterhead
}

// Default is the company identity (no site).
func (all *SiteDocumentIdentities) Default() (hrdocs.Company, hrdocs.Letterhead, error) {
	return all.company, all.letterhead, nil
}

// For returns the identity of a site's employees (shared pointers per site).
func (all *SiteDocumentIdentities) For(siteID string) (*hrdocs.Company, *hrdocs.Letterhead) {
	key := normalizeSiteKey(siteID)
	if hit, ok := all.resolved[key]; ok {
		return hit.company, hit.letterhead
	}
	identity := all.identities[key]
	pick := func(override, base string) string {
		if override != "" {
			return override
		}
		return base
	}
	base := all.company
	company := hrdocs.Company{
		Name: pick(identity.LegalName, base.Name), Address: pick(identity.Address, base.Address), City: pick(identity.City, base.City),
		ICE: pick(identity.ICE, base.ICE), IF: pick(identity.IF, base.IF), RC: pick(identity.RC, base.RC),
		Patente: pick(identity.Patente, base.Patente), AffiliateCNSS: pick(identity.AffiliateCNSS, base.AffiliateCNSS),
	}
	if identity.AffiliateCNSS == "" && all.affiliates[key] != "" {
		// The site's own CNSS affiliation (Sites page) when it has one.
		company.AffiliateCNSS = all.affiliates[key]
	}
	letterhead := &all.letterhead
	if identity.Letterhead != nil {
		letterhead = identity.Letterhead
	}
	all.resolved[key] = resolvedIdentity{company: &company, letterhead: letterhead}
	return &company, letterhead
}

// DocumentIdentities reads everything needed to print any site's identity.
func (store *Store) DocumentIdentities(ctx context.Context) (*SiteDocumentIdentities, error) {
	settings, err := store.GetCompanySettings(ctx)
	if err != nil {
		return nil, err
	}
	letterhead, err := store.GetLetterhead(ctx)
	if err != nil {
		return nil, err
	}
	identities, err := store.GetSiteIdentities(ctx)
	if err != nil {
		return nil, err
	}
	affiliates := map[string]string{}
	rows, err := store.q().QueryContext(ctx, `SELECT upper(id), cnss_affiliate FROM sites`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, affiliate string
		if err := rows.Scan(&id, &affiliate); err != nil {
			return nil, err
		}
		affiliates[id] = strings.TrimSpace(affiliate)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return &SiteDocumentIdentities{
		company: hrdocs.Company{Name: settings.Name, Address: settings.Address, City: settings.City, ICE: settings.ICE, IF: settings.IF,
			RC: settings.RC, Patente: settings.Patente, AffiliateCNSS: settings.AffiliateCNSS},
		letterhead: letterhead, identities: identities, affiliates: affiliates, resolved: map[string]resolvedIdentity{},
	}, nil
}

// ValidateSiteIdentity applies SaveSiteIdentity's checks of the values
// without writing anything (sync strict apply).
func ValidateSiteIdentity(identity SiteIdentity) error {
	_, err := identity.normalized()
	return err
}
