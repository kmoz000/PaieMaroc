package relaysync

import (
	"context"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/talents"
)

// A talent and its onboarding checklist saved on one poste are found by the
// same id on another (e2e m9: « talent introuvable » on a clone).
func TestTalentAndOnboardingTravelStrict(t *testing.T) {
	ctx := context.Background()
	a, b := openStore(t), openStore(t)
	saved, err := a.SaveTalent(ctx, talents.Talent{Kind: talents.KindTalent, Status: talents.StatusActive, FirstName: "Nadia", LastName: "Matrice", SiteID: "SIEGE"})
	if err != nil {
		t.Fatal(err)
	}
	author := Member{Kid: "kid-a", Label: "Siège", Role: RoleOwner, Sites: "*", Kind: InstallMain}
	applier := StoreApplier{Target: b, Self: func() string { return "kid-c" }}
	change := strictChange(t, KindTalentSave, saved)
	change.Site = "SIEGE"
	if err := applier.ApplyStrict(ctx, author, change); err != nil {
		t.Fatalf("talent: %v", err)
	}
	if _, err := b.GetTalent(ctx, saved.ID); err != nil {
		t.Fatalf("talent not found by its id on the other poste: %v", err)
	}
	onboarding := talents.NewOnboarding(saved)
	stored, err := a.SaveTalentOnboarding(ctx, onboarding)
	if err != nil {
		t.Fatal(err)
	}
	ob := strictChange(t, KindTalentOnboardingSave, stored)
	ob.Site = "SIEGE"
	if err := applier.ApplyStrict(ctx, author, ob); err != nil {
		t.Fatalf("onboarding: %v", err)
	}
	if _, err := b.GetTalentOnboarding(ctx, saved.ID); err != nil {
		t.Fatalf("onboarding: %v", err)
	}
}
