package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Site sync tokens authenticate this app (the client) to a remote site's
// /api/sync endpoint with "Authorization: Bearer <token>". The token has to be
// sent in plaintext, so it is stored in plaintext (a hash could not be sent);
// it is never returned by ListSites/SaveSite and only revealed once, when
// GenerateSiteSyncToken creates it.

// Status codes stored by RecordSiteTokenCheck and returned in SiteTokenCheck.
// They are stable ASCII codes; the UI maps them to French labels.
const (
	siteTokenValid       = "valide"
	siteTokenRefused     = "refuse"
	siteTokenUnreachable = "injoignable"
	siteTokenBadFormat   = "format_invalide"
	siteTokenMissing     = "aucun_jeton"
	siteTokenTransport   = "transport_refuse"
	siteTokenNoEndpoint  = "adresse_manquante"
	siteTokenNotFound    = "verification_absente"
	siteTokenUnexpected  = "reponse_inattendue"
)

const siteTokenCheckTimeout = 8 * time.Second

// SiteTokenCheck is the result of « Vérifier le jeton ».
type SiteTokenCheck struct {
	Status    string `json:"status"`
	Message   string `json:"message"`
	CheckedAt string `json:"checkedAt"`
}

// validSyncTokenFormat accepts generated tokens (43-char base64url) and, for
// tokens entered by hand before the generator existed, any printable non-space
// ASCII string of 16 to 512 characters. Spaces, control or non-ASCII
// characters and too short/long values are refused with a precise message.
// Mirrored by validateSiteTokenFormat in frontend/src/sync-tokens.ts.
func validSyncTokenFormat(token string) error {
	if token == "" {
		return errors.New("format invalide : le jeton est vide")
	}
	for _, r := range token {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			return errors.New("format invalide : le jeton ne doit contenir ni espace ni saut de ligne")
		}
		if r < 0x21 || r > 0x7e {
			return errors.New("format invalide : le jeton contient des caractères non autorisés (lettres accentuées ou caractères de contrôle)")
		}
	}
	if len(token) < 16 {
		return fmt.Errorf("format invalide : le jeton est trop court (%d caractères, 16 au minimum)", len(token))
	}
	if len(token) > 512 {
		return fmt.Errorf("format invalide : le jeton est trop long (%d caractères, 512 au maximum)", len(token))
	}
	return nil
}

func newSiteSyncToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, raw); err != nil {
		return "", fmt.Errorf("génération du jeton impossible : %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// requireSiteTokenAdmin allows admins only, and only on their sites.
// allowedSites ignores SiteIDs for admins, so the scope is checked here
// directly: an admin limited to some sites cannot manage another site's token.
func (app *App) requireSiteTokenAdmin(siteID string) (auth.User, error) {
	user, err := app.requireAdmin()
	if err != nil {
		return auth.User{}, err
	}
	if len(user.SiteIDs) == 0 {
		return user, nil
	}
	wanted := strings.ToUpper(strings.TrimSpace(siteID))
	for _, site := range user.SiteIDs {
		site = strings.ToUpper(strings.TrimSpace(site))
		if site == "*" || site == wanted {
			return user, nil
		}
	}
	return auth.User{}, errSiteRestricted
}

// GenerateSiteSyncToken replaces the site's sync token with 32 random bytes
// (base64url, 43 characters) and returns it: the only time it is revealed.
func (app *App) GenerateSiteSyncToken(siteID string) (string, error) {
	siteID = strings.ToUpper(strings.TrimSpace(siteID))
	if _, err := app.requireSiteTokenAdmin(siteID); err != nil {
		return "", err
	}
	site, err := app.store.SiteByID(app.ctx, siteID)
	if err != nil {
		return "", err
	}
	token, err := newSiteSyncToken()
	if err != nil {
		return "", err
	}
	if err := app.store.SetSiteSyncToken(app.ctx, site.ID, token); err != nil {
		return "", errors.New("enregistrement du jeton impossible")
	}
	return token, nil
}

// VerifySiteSyncToken checks a token against the site's /api/sync/health. An
// empty token means the stored one; a typed token is checked but never saved,
// and only a check of the stored token updates the site's last-check record.
func (app *App) VerifySiteSyncToken(siteID string, token string) (SiteTokenCheck, error) {
	return app.verifySiteSyncToken(siteID, token, siteTokenCheckTimeout)
}

func (app *App) verifySiteSyncToken(siteID, token string, timeout time.Duration) (SiteTokenCheck, error) {
	siteID = strings.ToUpper(strings.TrimSpace(siteID))
	if _, err := app.requireSiteTokenAdmin(siteID); err != nil {
		return SiteTokenCheck{}, err
	}
	site, err := app.store.SiteByID(app.ctx, siteID)
	if err != nil {
		return SiteTokenCheck{}, err
	}
	stored := token == ""
	if stored {
		token = site.SyncToken
	}
	status, message := app.probeSiteToken(site, token, timeout)
	result := SiteTokenCheck{Status: status, Message: message, CheckedAt: time.Now().UTC().Format(time.RFC3339)}
	if stored {
		if err := app.store.RecordSiteTokenCheck(app.ctx, site.ID, status); err != nil {
			return result, errors.New("enregistrement du résultat de la vérification impossible")
		}
		if fresh, err := app.store.SiteByID(app.ctx, site.ID); err == nil && fresh.TokenCheckedAt != "" {
			result.CheckedAt = fresh.TokenCheckedAt
		}
	}
	return result, nil
}

func (app *App) probeSiteToken(site store.Site, token string, timeout time.Duration) (string, string) {
	if token == "" {
		return siteTokenMissing, "Aucun jeton n'est enregistré pour ce site : générez-en un."
	}
	if err := validSyncTokenFormat(token); err != nil {
		return siteTokenBadFormat, upperFirst(err.Error()) + "."
	}
	endpoint := strings.TrimSpace(site.SyncEndpoint)
	if endpoint == "" {
		return siteTokenNoEndpoint, "Adresse de synchronisation (WireGuard/LAN) manquante : renseignez-la avant de vérifier le jeton."
	}
	if !strings.HasPrefix(endpoint, "http://") && !strings.HasPrefix(endpoint, "https://") {
		endpoint = "http://" + endpoint
	}
	if err := checkSyncTransport(endpoint, site.UseWireGuard); err != nil {
		return siteTokenTransport, "Vérification non envoyée : " + err.Error() + "."
	}
	transport := &http.Transport{DialContext: (&net.Dialer{Timeout: timeout}).DialContext}
	if site.UseWireGuard && app.pointerManager != nil {
		transport.DialContext = app.pointerManager.DialContext
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Timeout:   timeout,
		Transport: transport,
		// A redirect could leave the transport vetted above.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	ctx, cancel := context.WithTimeout(app.ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(endpoint, "/")+"/api/sync/health", nil)
	if err != nil {
		return siteTokenTransport, "Adresse de synchronisation invalide."
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		// The error text may contain the URL but never the header/token.
		return siteTokenUnreachable, fmt.Sprintf("Site %s injoignable (réseau, DNS ou délai de %d s dépassé).", site.Name, int(timeout.Seconds()+0.5))
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return siteTokenValid, fmt.Sprintf("Jeton valide : le site %s l'a accepté.", site.Name)
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return siteTokenRefused, fmt.Sprintf("Jeton refusé par le site %s (HTTP %d) : il ne correspond pas à celui configuré sur le site distant.", site.Name, resp.StatusCode)
	case resp.StatusCode == http.StatusNotFound:
		return siteTokenNotFound, fmt.Sprintf("Le site %s répond mais ne propose pas la vérification de jeton (HTTP 404) : sa version est peut-être trop ancienne.", site.Name)
	default:
		return siteTokenUnexpected, fmt.Sprintf("Réponse inattendue du site %s (HTTP %d).", site.Name, resp.StatusCode)
	}
}

func upperFirst(text string) string {
	if text == "" {
		return text
	}
	return strings.ToUpper(text[:1]) + text[1:]
}
