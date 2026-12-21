package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"math/rand"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// noisyLogo is a normalised letterhead logo far above one relay event (noise
// does not compress).
func noisyLogo(t *testing.T) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 560, 280))
	random := rand.New(rand.NewSource(7))
	for i := range img.Pix {
		img.Pix[i] = byte(random.Intn(256))
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, img); err != nil {
		t.Fatal(err)
	}
	logo, err := hrdocs.NormalizeLogo(raw.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(logo)
}

// ownerTestApp is an all-sites owner instance with a configured (offline) group.
func ownerTestApp(t *testing.T) (*App, string) {
	t.Helper()
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	room := "0123456789abcdef0123456789abcdef"
	cfg := &relaysync.Config{
		Version: 1, RelayURL: "http://127.0.0.1:9", Room: room, Seeds: relaysync.NewIdentity().Seeds(),
		Enabled: true, Status: relaysync.StatusActive, Role: relaysync.RoleOwner, Sites: "*",
	}
	if err := relaysync.SaveConfig(relaysync.ConfigPath(dir), cfg); err != nil {
		t.Fatal(err)
	}
	app.relay = &relayRuntime{dataDir: dir, ctx: context.Background()}
	engine, err := relaysync.NewEngine(app.relayOptions())
	if err != nil {
		t.Fatal(err)
	}
	app.relay.engine = engine
	return app, room
}

func outboxChanges(t *testing.T, app *App, room string) []relaysync.Change {
	t.Helper()
	items, err := app.store.RelayOutbox(context.Background(), room, 10000)
	if err != nil {
		t.Fatal(err)
	}
	changes := make([]relaysync.Change, 0, len(items))
	for _, item := range items {
		var change relaysync.Change
		if err := json.Unmarshal(item.Change, &change); err != nil {
			t.Fatal(err)
		}
		changes = append(changes, change)
	}
	return changes
}

// applyAll applies changes on another database as the owner would be seen there.
func applyAll(t *testing.T, target *store.Store, changes []relaysync.Change, remote func(relaysync.Change)) {
	t.Helper()
	applier := relaysync.StoreApplier{
		Target: target, Blobs: relaysync.NewBlobReassembler(), Self: func() string { return "self-kid" }, RemoteApplied: remote,
	}
	author := relaysync.Member{Kid: "owner-kid", Label: "Siège", Role: relaysync.RoleOwner, Sites: "*"}
	for _, change := range changes {
		if err := applier.Apply(context.Background(), author, change); err != nil {
			t.Fatalf("%s: %v", change.Kind, err)
		}
	}
}

// A poste joining a group must receive the letterhead (with its logo), the
// templates and the sites' own identities set before the group existed, and a
// later « Sites › identité » save must reach the other postes.
func TestRelaySeedAndSiteIdentityCarryDocumentModels(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	app, room := ownerTestApp(t)
	logo := noisyLogo(t)
	if len(logo) < 200_000 {
		t.Fatalf("logo %d bytes: too small to need chunks", len(logo))
	}
	if _, err := app.store.SaveLetterhead(ctx, hrdocs.Letterhead{Tagline: "Avant le groupe", LogoPNG: logo}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.SaveDocumentTemplate(ctx, hrdocs.Template{ID: "perso_avant", Title: "Modèle d'avant", Body: "<p>Attestation</p>", Format: hrdocs.FormatHTML}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.SaveSiteIdentity(ctx, "SITE-01", store.SiteIdentity{LegalName: "Siège Avant SARL", City: "Rabat"}); err != nil {
		t.Fatal(err)
	}

	if err := app.relaySeed(ctx, app.relayEngine()); err != nil {
		t.Fatal(err)
	}
	seed := outboxChanges(t, app, room)
	other := newTestApp(t).store
	var remote atomic.Int64
	applyAll(t, other, seed, func(relaysync.Change) { remote.Add(1) })
	letterhead, err := other.GetLetterhead(ctx)
	if err != nil || letterhead.Tagline != "Avant le groupe" || letterhead.LogoPNG != logo {
		t.Fatalf("letterhead not seeded: tagline %q, logo %d bytes, %v", letterhead.Tagline, len(letterhead.LogoPNG), err)
	}
	if template, err := other.DocumentTemplate(ctx, "perso_avant"); err != nil || template.Title != "Modèle d'avant" {
		t.Fatalf("template not seeded: %+v %v", template, err)
	}
	if identity, err := other.GetSiteIdentity(ctx, "SITE-01"); err != nil || identity.LegalName != "Siège Avant SARL" {
		t.Fatalf("site identity not seeded: %+v %v", identity, err)
	}
	if remote.Load() == 0 {
		t.Fatal("remote changes applied without notifying the open screens")
	}

	// A later identity save with the large logo travels (chunked) and applies.
	if _, err := app.SaveSiteIdentity("SITE-01", store.SiteIdentity{
		LegalName: "Filiale SARL", City: "Agadir", Letterhead: &hrdocs.Letterhead{Tagline: "Filiale", LogoPNG: logo},
	}); err != nil {
		t.Fatal(err)
	}
	var later []relaysync.Change
	for _, change := range outboxChanges(t, app, room)[len(seed):] {
		if change.Kind == relaysync.KindSiteIdentitySave || change.Kind == relaysync.KindBlobChunk {
			later = append(later, change)
		}
	}
	if len(later) < 2 {
		t.Fatalf("identity with a large logo queued as %d change(s), want chunks", len(later))
	}
	applyAll(t, other, later, nil)
	identity, err := other.GetSiteIdentity(ctx, "SITE-01")
	if err != nil || identity.LegalName != "Filiale SARL" || identity.Letterhead == nil || identity.Letterhead.LogoPNG != logo {
		t.Fatalf("site identity not applied: %q %v", identity.LegalName, err)
	}
}

// A site-scoped author may not rewrite another site's identity.
func TestRemoteSiteIdentityOutsideAuthorSitesIsRefused(t *testing.T) {
	t.Parallel()
	target := newTestApp(t).store
	change, err := relaysync.NewChange(relaysync.KindSiteIdentitySave, "SITE-01", relaysync.SiteIdentityData{SiteID: "SITE-01", Identity: store.SiteIdentity{LegalName: "Intrus"}})
	if err != nil {
		t.Fatal(err)
	}
	applier := relaysync.StoreApplier{Target: target}
	branch := relaysync.Member{Kid: "branch", Role: relaysync.RoleAdmin, Sites: "SITE-02"}
	if err := applier.Apply(context.Background(), branch, change); err == nil {
		t.Fatal("branch admin rewrote SITE-01's identity")
	}
	if identity, _ := target.GetSiteIdentity(context.Background(), "SITE-01"); identity.LegalName == "Intrus" {
		t.Fatal("refused identity stored")
	}
}

// A burst of remote changes refreshes the open screens once at once and once
// at the end, never once per change.
func TestRelayLiveNotifierThrottlesBursts(t *testing.T) {
	t.Parallel()
	var emitted atomic.Int64
	notifier := newRelayLiveNotifier(80*time.Millisecond, func() { emitted.Add(1) })
	for i := 0; i < 500; i++ {
		notifier.changed()
	}
	time.Sleep(20 * time.Millisecond)
	if got := emitted.Load(); got != 1 {
		t.Fatalf("leading emission: %d, want 1", got)
	}
	notifier.changed()
	time.Sleep(200 * time.Millisecond)
	if got := emitted.Load(); got != 2 {
		t.Fatalf("after the burst: %d emissions, want 2", got)
	}
}
