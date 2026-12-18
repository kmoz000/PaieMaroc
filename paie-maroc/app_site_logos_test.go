package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// The site picker logos are readable by any signed-in user (not only the
// company module), and only sites with their own letterhead logo are listed.
func TestSiteLetterheadLogosForAnySignedInUser(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	if _, err := app.GetSiteLetterheadLogos(); err == nil {
		t.Fatal("logos readable before sign-in")
	}
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.logo", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreateUser(auth.CreateInput{Username: "pointage.one", DisplayName: "Pointage", Password: "phrase secrète robuste", Role: auth.RoleManager, AllowedModules: []string{"attendance"}}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, id := range []string{"SITE-02", "SITE-03"} {
		if _, err := app.store.SaveSite(ctx, store.Site{ID: id, Name: id, Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 12, 12))); err != nil {
		t.Fatal(err)
	}
	normalized, err := hrdocs.NormalizeLogo(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	logo := base64.StdEncoding.EncodeToString(normalized)
	if _, err := app.store.SaveSiteIdentity(ctx, "SITE-02", store.SiteIdentity{LegalName: "Sté 7 WAVES", Letterhead: &hrdocs.Letterhead{LogoPNG: logo}}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.SaveSiteIdentity(ctx, "SITE-03", store.SiteIdentity{LegalName: "Deep Curl", Letterhead: &hrdocs.Letterhead{Tagline: "sans logo"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Login("pointage.one", "phrase secrète robuste"); err != nil {
		t.Fatal(err)
	}
	logos, err := app.GetSiteLetterheadLogos()
	if err != nil {
		t.Fatalf("manager without the company module: %v", err)
	}
	if len(logos) != 1 || logos["SITE-02"] != logo {
		t.Fatalf("logos = %d entries (SITE-02 set: %v), want only SITE-02", len(logos), logos["SITE-02"] != "")
	}
}
