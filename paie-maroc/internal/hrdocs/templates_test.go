package hrdocs_test

import (
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

func TestCustomTemplateRendersSafely(t *testing.T) {
	t.Parallel()
	custom := hrdocs.Template{ID: "ordre_mission", Title: "Ordre de mission",
		Body: "**{{societe.nom}}** mandate {{civilite}} {{salarie.nom}} ({{salarie.poste}}).\n\n<script>alert(1)</script> {{salaire_brut}}"}
	doc, err := hrdocs.Render(hrdocs.Request{
		Template: &custom, Company: hrdocs.Company{Name: "ATLAS & CO"},
		Employee:     payroll.Employee{LastName: "<b>Haddad</b>", FirstName: "Omar", Gender: "M", JobTitle: "Commercial"},
		MonthlyGross: 650_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<strong>ATLAS &amp; CO</strong>", "Monsieur", "&lt;B&gt;HADDAD&lt;/B&gt;", "&lt;script&gt;", "6 500,00 MAD", ">ORDRE DE MISSION</h1>"} {
		if !strings.Contains(doc.HTML, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(doc.HTML, "<script>alert") {
		t.Error("template body must be escaped")
	}
}

func TestValidateTemplateRejectsUnknownFields(t *testing.T) {
	t.Parallel()
	bad := hrdocs.Template{ID: "x_doc", Title: "X", Body: "Bonjour {{salarie.salaire_secret}}"}
	if err := hrdocs.ValidateTemplate(bad); err == nil || !strings.Contains(err.Error(), "salarie.salaire_secret") {
		t.Fatalf("err = %v", err)
	}
	if err := hrdocs.ValidateTemplate(hrdocs.Template{ID: "A B", Title: "X", Body: "ok"}); err == nil {
		t.Fatal("invalid id accepted")
	}
	for _, builtin := range hrdocs.DefaultTemplates() {
		if err := hrdocs.ValidateTemplate(builtin); err != nil {
			t.Errorf("builtin %s invalid: %v", builtin.ID, err)
		}
	}
}

func TestMergeTemplatesOverridesBuiltinsAndAppendsCustom(t *testing.T) {
	t.Parallel()
	merged := hrdocs.MergeTemplates([]hrdocs.Template{
		{ID: hrdocs.KindAttestationTravail, Title: "Attestation de travail (modèle maison)", Body: "Texte {{salarie.nom}}"},
		{ID: "avertissement", Title: "Avertissement", Body: "Avertissement à {{salarie.nom}}"},
	})
	if len(merged) != 5 {
		t.Fatalf("merged = %d", len(merged))
	}
	if !merged[0].Modified || merged[0].Title != "Attestation de travail (modèle maison)" || !merged[0].Builtin {
		t.Fatalf("override = %+v", merged[0])
	}
	if merged[4].ID != "avertissement" || merged[4].Builtin {
		t.Fatalf("custom = %+v", merged[4])
	}
}

func TestSTCTemplateNeedsSTCInput(t *testing.T) {
	t.Parallel()
	_, err := hrdocs.Render(hrdocs.Request{Kind: hrdocs.KindSoldeToutCompte, Company: hrdocs.Company{Name: "A"},
		Employee: payroll.Employee{LastName: "B", HireDate: "2020-01-01"}, ExitDate: "2026-01-01"})
	if err == nil {
		t.Fatal("STC without inputs must fail")
	}
}

func TestLegacyBoldPlaceholdersRenderAsOneStrong(t *testing.T) {
	t.Parallel()
	custom := hrdocs.Template{ID: "attestation_e2e", Title: "Attestation E2E", Body: "Nous certifions que **{{salarie.nom}} {{salarie.prenom}}** travaille."}
	doc, err := hrdocs.Render(hrdocs.Request{Template: &custom, Company: hrdocs.Company{Name: "A"}, Employee: payroll.Employee{LastName: "Tazi", FirstName: "Yasmine"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc.HTML, "<strong>TAZI Yasmine</strong>") {
		t.Errorf("html = %s", doc.HTML)
	}
}
