package main

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestSiteSyncTokenGenerationFormatAndEntropy(t *testing.T) {
	t.Parallel()
	pattern := regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	seen := map[string]bool{}
	for i := 0; i < 2000; i++ {
		token, err := newSiteSyncToken()
		if err != nil {
			t.Fatal(err)
		}
		if !pattern.MatchString(token) {
			t.Fatalf("token %d not 43-char base64url: %q", i, token)
		}
		raw, err := base64.RawURLEncoding.DecodeString(token)
		if err != nil || len(raw) != 32 {
			t.Fatalf("token %d decodes to %d bytes, %v", i, len(raw), err)
		}
		if seen[token] {
			t.Fatalf("duplicate token after %d generations", i)
		}
		seen[token] = true
		if err := validSyncTokenFormat(token); err != nil {
			t.Fatalf("generated token rejected: %v", err)
		}
	}
}

func TestValidSyncTokenFormat(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"":                       "vide",
		"abcdefghij klmnop":      "espace",
		"abcdefghijklmnop\n":     "espace",
		"abcdéfghijklmnopq":      "non autorisés",
		"abc\x01defghijklmnop":   "non autorisés",
		"short-token":            "trop court",
		strings.Repeat("a", 513): "trop long",
		"legacy!Token#2024":      "",
		strings.Repeat("a", 16):  "",
		strings.Repeat("Z", 512): "",
		"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA_": "",
	}
	for token, want := range cases {
		err := validSyncTokenFormat(token)
		if want == "" {
			if err != nil {
				t.Errorf("%q rejected: %v", token, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), want) || !strings.HasPrefix(err.Error(), "format invalide") {
			t.Errorf("%q: error %v, want %q", token, err, want)
		}
	}
}

// newSiteTokenTestApp returns an app logged in as the initial admin, with a
// remote site CASA pointing at endpoint and a second site RABAT.
func newSiteTokenTestApp(t *testing.T, endpoint string) *App {
	t.Helper()
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: siteTokenTestPassword}); err != nil {
		t.Fatal(err)
	}
	for _, site := range []store.Site{
		{ID: "CASA", Name: "Casablanca", SyncEndpoint: endpoint, Enabled: true},
		{ID: "RABAT", Name: "Rabat", SyncEndpoint: endpoint, Enabled: true},
	} {
		if _, err := app.SaveSite(site); err != nil {
			t.Fatal(err)
		}
	}
	return app
}

const siteTokenTestPassword = "phrase secrète robuste"

func TestVerifySiteSyncTokenAgainstRemote(t *testing.T) {
	t.Parallel()
	var gotAuth, gotPath, gotMethod string
	var token string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath, gotMethod = r.Header.Get("Authorization"), r.URL.Path, r.Method
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)
	app := newSiteTokenTestApp(t, server.URL)

	// No stored token yet.
	check, err := app.VerifySiteSyncToken("CASA", "")
	if err != nil || check.Status != siteTokenMissing {
		t.Fatalf("no token check = %+v, %v", check, err)
	}

	token, err = app.GenerateSiteSyncToken("casa")
	if err != nil || len(token) != 43 {
		t.Fatalf("GenerateSiteSyncToken = %q, %v", token, err)
	}
	sites, err := app.ListSites()
	if err != nil {
		t.Fatal(err)
	}
	for _, site := range sites {
		if site.SyncToken != "" {
			t.Fatalf("ListSites leaks the token of %s", site.ID)
		}
		if site.ID == "CASA" && !site.HasSyncToken {
			t.Fatal("CASA should report a stored token")
		}
	}

	check, err = app.VerifySiteSyncToken("CASA", "")
	if err != nil || check.Status != siteTokenValid || check.CheckedAt == "" {
		t.Fatalf("stored token check = %+v, %v", check, err)
	}
	if gotAuth != "Bearer "+token || gotPath != "/api/sync/health" || gotMethod != http.MethodGet {
		t.Fatalf("request = %s %s auth-ok=%v", gotMethod, gotPath, gotAuth == "Bearer "+token)
	}
	site, err := app.store.SiteByID(app.ctx, "CASA")
	if err != nil || site.TokenCheckStatus != siteTokenValid || site.TokenCheckedAt == "" {
		t.Fatalf("recorded check = %q at %q, %v", site.TokenCheckStatus, site.TokenCheckedAt, err)
	}

	// A typed token is checked but neither saved nor recorded.
	typed := strings.Repeat("x", 43)
	check, err = app.VerifySiteSyncToken("CASA", typed)
	if err != nil || check.Status != siteTokenRefused || strings.Contains(check.Message, typed) {
		t.Fatalf("typed token check = %+v, %v", check, err)
	}
	site, _ = app.store.SiteByID(app.ctx, "CASA")
	if site.SyncToken != token || site.TokenCheckStatus != siteTokenValid {
		t.Fatalf("typed token changed the site: status %q, token kept %v", site.TokenCheckStatus, site.SyncToken == token)
	}

	// Bad format never reaches the network.
	gotPath = ""
	check, err = app.VerifySiteSyncToken("CASA", "trop court")
	if err != nil || check.Status != siteTokenBadFormat || gotPath != "" || !strings.HasPrefix(check.Message, "Format invalide") {
		t.Fatalf("bad format check = %+v, %v, path %q", check, err, gotPath)
	}

	// Regenerating replaces the token and clears the last check.
	second, err := app.GenerateSiteSyncToken("CASA")
	if err != nil || second == token {
		t.Fatalf("regenerate = %v, same=%v", err, second == token)
	}
	site, _ = app.store.SiteByID(app.ctx, "CASA")
	if site.SyncToken != second || site.TokenCheckStatus != "" {
		t.Fatalf("regenerate did not replace token / clear check: %q", site.TokenCheckStatus)
	}
	check, _ = app.VerifySiteSyncToken("CASA", "")
	if check.Status != siteTokenRefused {
		t.Fatalf("old remote token should refuse the new one, got %+v", check)
	}
}

func TestVerifySiteSyncTokenStatusMapping(t *testing.T) {
	t.Parallel()
	status := http.StatusTeapot
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
	}))
	t.Cleanup(server.Close)
	app := newSiteTokenTestApp(t, server.URL)
	if _, err := app.GenerateSiteSyncToken("CASA"); err != nil {
		t.Fatal(err)
	}
	for code, want := range map[int]string{
		http.StatusTeapot:    siteTokenUnexpected,
		http.StatusForbidden: siteTokenRefused,
		http.StatusNotFound:  siteTokenNotFound,
		http.StatusFound:     siteTokenUnexpected,
	} {
		status = code
		check, err := app.VerifySiteSyncToken("CASA", "")
		if err != nil || check.Status != want {
			t.Errorf("HTTP %d -> %+v, %v; want %s", code, check, err, want)
		}
	}
}

func TestVerifySiteSyncTokenTimeoutIsUnreachable(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(func() { close(release); server.Close() })
	app := newSiteTokenTestApp(t, server.URL)
	if _, err := app.GenerateSiteSyncToken("CASA"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	check, err := app.verifySiteSyncToken("CASA", "", 200*time.Millisecond)
	if err != nil || check.Status != siteTokenUnreachable {
		t.Fatalf("timeout check = %+v, %v", check, err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("timeout not honoured: %s", time.Since(start))
	}
	site, _ := app.store.SiteByID(app.ctx, "CASA")
	if site.TokenCheckStatus != siteTokenUnreachable {
		t.Fatalf("recorded status = %q", site.TokenCheckStatus)
	}

	// Closed port: unreachable as well.
	if _, err := app.SaveSite(store.Site{ID: "RABAT", Name: "Rabat", SyncEndpoint: "127.0.0.1:1", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	check, err = app.verifySiteSyncToken("RABAT", strings.Repeat("y", 43), time.Second)
	if err != nil || check.Status != siteTokenUnreachable {
		t.Fatalf("closed port check = %+v, %v", check, err)
	}
}

func TestSiteSyncTokenTransportAndEndpointChecks(t *testing.T) {
	t.Parallel()
	app := newSiteTokenTestApp(t, "http://93.184.216.34:8080")
	check, err := app.VerifySiteSyncToken("CASA", strings.Repeat("z", 43))
	if err != nil || check.Status != siteTokenTransport {
		t.Fatalf("public http check = %+v, %v", check, err)
	}
	if _, err := app.SaveSite(store.Site{ID: "RABAT", Name: "Rabat", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	check, err = app.VerifySiteSyncToken("RABAT", strings.Repeat("z", 43))
	if err != nil || check.Status != siteTokenNoEndpoint {
		t.Fatalf("no endpoint check = %+v, %v", check, err)
	}
}

func TestSiteSyncTokenPermissions(t *testing.T) {
	t.Parallel()
	app := newSiteTokenTestApp(t, "http://127.0.0.1:1")
	for _, input := range []auth.CreateInput{
		{Username: "gestion.paie", DisplayName: "Gestionnaire", Password: siteTokenTestPassword, Role: "manager"},
		{Username: "admin.casa", DisplayName: "Admin Casa", Password: siteTokenTestPassword, Role: "admin", SiteIDs: []string{"CASA"}},
	} {
		if _, err := app.CreateUser(input); err != nil {
			t.Fatal(err)
		}
	}

	app.Logout()
	if _, err := app.Login("gestion.paie", siteTokenTestPassword); err != nil {
		t.Fatal(err)
	}
	if _, err := app.GenerateSiteSyncToken("CASA"); !errors.Is(err, store.ErrAdminRequired) {
		t.Fatalf("manager generate err = %v", err)
	}
	if _, err := app.VerifySiteSyncToken("CASA", ""); !errors.Is(err, store.ErrAdminRequired) {
		t.Fatalf("manager verify err = %v", err)
	}

	app.Logout()
	user, err := app.Login("admin.casa", siteTokenTestPassword)
	if err != nil {
		t.Fatal(err)
	}
	if user.User == nil || len(user.User.SiteIDs) != 1 || user.User.SiteIDs[0] != "CASA" {
		t.Fatalf("store did not keep the admin's site scope: %v", user.User)
	}
	if _, err := app.GenerateSiteSyncToken("RABAT"); !errors.Is(err, errSiteRestricted) {
		t.Fatalf("site-limited admin generate on RABAT err = %v", err)
	}
	if _, err := app.VerifySiteSyncToken("rabat", ""); !errors.Is(err, errSiteRestricted) {
		t.Fatalf("site-limited admin verify on RABAT err = %v", err)
	}
	if _, err := app.GenerateSiteSyncToken("CASA"); err != nil {
		t.Fatalf("site-limited admin generate on CASA err = %v", err)
	}
}
