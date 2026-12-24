package relaysync

import (
	"context"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
)

func templateChange(t *testing.T, at int64, data DocTemplateData) Change {
	t.Helper()
	change, err := NewChange(KindDocTemplateSave, "*", data)
	if err != nil {
		t.Fatal(err)
	}
	change.At, change.SV = at, SchemaVersion
	return change
}

func templateSetChange(t *testing.T, at int64, templates []hrdocs.Template) Change {
	t.Helper()
	change, err := NewChange(KindDocTemplatesSave, "*", templates)
	if err != nil {
		t.Fatal(err)
	}
	change.At = at // a 0.5.x poste: no schema version
	return change
}

func custom(id, title string) *hrdocs.Template {
	return &hrdocs.Template{ID: id, Title: title, Body: "<p>" + title + "</p>", Format: "html"}
}

func storedTemplates(t *testing.T, db interface {
	SyncedDocumentTemplates(context.Context) ([]hrdocs.Template, error)
}) map[string]string {
	t.Helper()
	saved, err := db.SyncedDocumentTemplates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, template := range saved {
		out[template.ID] = template.Title
	}
	return out
}

// Two branches edit two different templates at the same moment: both stay,
// in either delivery order; the override of a built-in is its own record.
func TestTemplatesMergePerTemplate(t *testing.T) {
	ctx := context.Background()
	agadir := Member{Kid: "kid-agadir", Role: RoleAdmin, Sites: "SITE-02", Kind: InstallBranch}
	marrakech := Member{Kid: "kid-marrakech", Role: RoleAdmin, Sites: "SITE-03", Kind: InstallBranch}
	builtin := hrdocs.DefaultTemplates()[0]
	builtin.Title = "Attestation (Agadir)"
	for _, order := range [][2]int{{0, 1}, {1, 0}} {
		db := openStore(t)
		applier := StoreApplier{Target: db}
		changes := []struct {
			author Member
			change Change
		}{
			{agadir, templateChange(t, 1000, DocTemplateData{ID: builtin.ID, Template: &builtin})},
			{marrakech, templateChange(t, 1000, DocTemplateData{ID: "perso_contrat", Template: custom("perso_contrat", "Contrat Marrakech")})},
		}
		for _, i := range order {
			if err := applier.ApplyStrict(ctx, changes[i].author, changes[i].change); err != nil {
				t.Fatal(err)
			}
		}
		got := storedTemplates(t, db)
		if got[builtin.ID] != "Attestation (Agadir)" || got["perso_contrat"] != "Contrat Marrakech" {
			t.Fatalf("order %v: %v", order, got)
		}
	}
}

// The same template edited on two postes: the newest wins whatever the
// order; a removal is a tombstone an older save does not undo.
func TestTemplateSameRecordNewestWins(t *testing.T) {
	ctx := context.Background()
	author := Member{Kid: "kid-main", Role: RoleOwner, Sites: "*", Kind: InstallMain}
	older := templateChange(t, 1000, DocTemplateData{ID: "perso_x", Template: custom("perso_x", "Ancien")})
	newer := templateChange(t, 2000, DocTemplateData{ID: "perso_x", Template: custom("perso_x", "Nouveau")})
	for _, sequence := range [][]Change{{older, newer}, {newer, older}} {
		db := openStore(t)
		applier := StoreApplier{Target: db}
		for _, change := range sequence {
			if err := applier.ApplyStrict(ctx, author, change); err != nil {
				t.Fatal(err)
			}
		}
		if got := storedTemplates(t, db)["perso_x"]; got != "Nouveau" {
			t.Fatalf("kept %q", got)
		}
		removed := templateChange(t, 3000, DocTemplateData{ID: "perso_x", Deleted: true})
		if err := applier.ApplyStrict(ctx, author, removed); err != nil {
			t.Fatal(err)
		}
		if err := applier.ApplyStrict(ctx, author, newer); err != nil {
			t.Fatal(err)
		}
		if _, kept := storedTemplates(t, db)["perso_x"]; kept {
			t.Fatal("an older save undid the removal")
		}
	}
}

// A 0.5.x poste's whole set, older than a per-template edit made since:
// merged per template, it does not overwrite the newer template, adds the
// ones it brings, and removes none.
func TestOldWholeTemplateSetNeverWipesNewerEdits(t *testing.T) {
	ctx := context.Background()
	db := openStore(t)
	applier := StoreApplier{Target: db}
	owner := Member{Kid: "kid-main", Role: RoleOwner, Sites: "*", Kind: InstallMain}
	old := Member{Kid: "kid-old", Role: RoleAdmin, Sites: "*", Kind: InstallClone}
	for _, change := range []Change{
		templateChange(t, 2000, DocTemplateData{ID: "perso_a", Template: custom("perso_a", "A récent")}),
		templateChange(t, 2000, DocTemplateData{ID: "perso_z", Template: custom("perso_z", "Z récent")}),
	} {
		if err := applier.ApplyStrict(ctx, owner, change); err != nil {
			t.Fatal(err)
		}
	}
	set := templateSetChange(t, 1500, []hrdocs.Template{*custom("perso_a", "A ancien"), *custom("perso_b", "B ancien")})
	if err := applier.ApplyStrict(ctx, old, set); err != nil {
		t.Fatal(err)
	}
	got := storedTemplates(t, db)
	if got["perso_a"] != "A récent" || got["perso_b"] != "B ancien" || got["perso_z"] != "Z récent" {
		t.Fatalf("after an older whole set: %v", got)
	}
	// A newer whole set updates what it holds, still removes nothing.
	set = templateSetChange(t, 2500, []hrdocs.Template{*custom("perso_a", "A plus récent")})
	if err := applier.ApplyStrict(ctx, old, set); err != nil {
		t.Fatal(err)
	}
	got = storedTemplates(t, db)
	if got["perso_a"] != "A plus récent" || got["perso_b"] != "B ancien" || got["perso_z"] != "Z récent" {
		t.Fatalf("after a newer whole set: %v", got)
	}
}
