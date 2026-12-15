package store

import (
	"context"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
)

func TestSiteIdentityOverridesCompany(t *testing.T) {
	ctx := context.Background()
	db, err := Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.SaveCompanySettings(ctx, CompanySettings{Name: "RSC MAROC", ICE: "003234926000066", IF: "53706088", City: "Agadir"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SaveSite(ctx, Site{ID: "SITE-02", Name: "Seven Waves", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SaveSiteIdentity(ctx, "SITE-02", SiteIdentity{ICE: "123"}); err == nil {
		t.Fatal("ICE invalide accepté")
	}
	if _, err := db.SaveSiteIdentity(ctx, "SITE-09", SiteIdentity{LegalName: "x"}); err == nil {
		t.Fatal("site inconnu accepté")
	}
	letterhead := hrdocs.Letterhead{Tagline: "Transport touristique"}
	saved, err := db.SaveSiteIdentity(ctx, "site-02", SiteIdentity{LegalName: "Sté 7 WAVES", ICE: "003359195000033", IF: "54029226", RC: "56937", Letterhead: &letterhead})
	if err != nil {
		t.Fatal(err)
	}
	if saved.ICE != "003359195000033" {
		t.Fatalf("saved %+v", saved)
	}
	company, head, err := db.DocumentIdentity(ctx, "SITE-02")
	if err != nil {
		t.Fatal(err)
	}
	if company.Name != "Sté 7 WAVES" || company.ICE != "003359195000033" || company.City != "Agadir" || head.Tagline != "Transport touristique" {
		t.Fatalf("site identity: %+v %+v", company, head)
	}
	main, _, err := db.DocumentIdentity(ctx, "SITE-01")
	if err != nil || main.Name != "RSC MAROC" || main.ICE != "003234926000066" {
		t.Fatalf("company identity: %+v %v", main, err)
	}
	if _, err := db.SaveSiteIdentity(ctx, "SITE-02", SiteIdentity{}); err != nil {
		t.Fatal(err)
	}
	if company, _, _ := db.DocumentIdentity(ctx, "SITE-02"); company.Name != "RSC MAROC" {
		t.Fatalf("override not removed: %+v", company)
	}
}
