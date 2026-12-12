package hrdocs

import (
	"strings"
	"testing"
)

func TestSanitizeHTMLBlocksXSSVectors(t *testing.T) {
	t.Parallel()
	vectors := []string{
		`<script>alert(1)</script><p>ok</p>`,
		`<img src=x onerror=alert(1)>`,
		`<img src="javascript:alert(1)">`,
		`<p onclick="alert(1)" style="background:url(javascript:alert(1))">ok</p>`,
		`<a href="javascript:alert(1)">lien</a>`,
		`<iframe src="https://evil"></iframe><svg onload=alert(1)><circle/></svg>`,
		`<p style="color:expression(alert(1));width:100px">x</p>`,
		`<style>p{color:red}</style><p>ok</p>`,
		`<span data-placeholder="x&quot; onmouseover=&quot;alert(1)">y</span>`,
		`<p style="font-family:'Arial';color:#f00&quot;><script>">z</p>`,
		`<math><mi xlink:href="javascript:alert(1)">x</mi></math>`,
		`<img src="data:image/svg+xml;base64,PHN2Zz48L3N2Zz4=">`,
		`<div data-page-break="true" onclick="x()"></div>`,
		`<table><tr><td onmouseover="x()" colspan="999">c</td></tr></table>`,
	}
	for _, vector := range vectors {
		out := strings.ToLower(SanitizeHTML(vector))
		for _, bad := range []string{"<script", "onerror", "onclick", "onload", "onmouseover", "javascript:", "<iframe", "<svg", "<style", "expression", "url(", "<a ", "<math", "image/svg", `colspan="999"`} {
			if strings.Contains(out, bad) {
				t.Errorf("SanitizeHTML(%q) = %q contains %q", vector, out, bad)
			}
		}
	}
}

func TestSanitizeHTMLKeepsAllowedFormatting(t *testing.T) {
	t.Parallel()
	in := `<h1 style="text-align: center">Titre</h1><p style="text-align:justify; line-height: 1.5; margin-left: 48px"><b>gras</b> <i>it</i> <u>s</u> <del>b</del>` +
		`<span style="font-family: &quot;Times New Roman&quot;, serif; font-size: 16px; color: rgb(255, 0, 0)">r</span><mark data-color="#fff176">h</mark>` +
		`<span data-placeholder="salarie.nom">ignored</span></p><ul><li><p>a</p></li></ul><table><thead><tr><th colspan="2">h</th></tr></thead></table>` +
		`<hr><div data-page-break="true"></div><img data-logo="company" style="width: 120px">`
	out := SanitizeHTML(in)
	for _, want := range []string{`<h1 style="text-align:center">`, `line-height:1.5`, `margin-left:48px`, `<strong>gras</strong>`, `<em>it</em>`, `<u>s</u>`, `<s>b</s>`,
		`font-family:&#39;Times New Roman&#39;`, `font-size:12pt`, `color:#ff0000`, `background-color:#fff176`,
		`<span data-placeholder="salarie.nom">{{salarie.nom}}</span>`, `<ul><li><p>a</p></li></ul>`, `<th colspan="2">h</th>`,
		`<hr/>`, `<div data-page-break="true"></div>`, `<img data-logo="company" style="width:120px"/>`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	if SanitizeHTML(out) != out {
		t.Error("sanitizing must be idempotent")
	}
}

func TestLegacyTemplatesConvertAndRenderLikeBefore(t *testing.T) {
	t.Parallel()
	legacy := Template{ID: "ancien", Title: "Ancien modèle", Body: "Bonjour **{{salarie.nom}}**,\nligne 2\n\n<b>pas du HTML</b> {{tableau_stc}}"}
	html := LegacyToHTML(legacy.Body)
	for _, want := range []string{`<strong><span data-placeholder="salarie.nom">{{salarie.nom}}</span></strong>`, "<br>", "&lt;b&gt;pas du HTML&lt;/b&gt;"} {
		if !strings.Contains(html, want) {
			t.Errorf("legacy html misses %q: %s", want, html)
		}
	}
	upgraded := UpgradeTemplate(legacy)
	if upgraded.Format != FormatHTML || !strings.Contains(upgraded.Body, "ANCIEN MODÈLE</h1>") ||
		!strings.Contains(upgraded.Body, "lieu_date") || !strings.Contains(upgraded.Body, "bloc_signature_salarie") {
		t.Errorf("upgrade = %s", upgraded.Body)
	}
	if err := ValidateTemplate(upgraded); err != nil {
		t.Fatal(err)
	}
	if UpgradeTemplate(upgraded).Body != upgraded.Body {
		t.Error("upgrading twice must not change the body")
	}
}

func TestCheckTemplateReportsEveryUnknownPlaceholder(t *testing.T) {
	t.Parallel()
	issues := CheckTemplate(Template{ID: "x_doc", Title: "X", Format: FormatHTML,
		Body: `<p><span data-placeholder="foo.bar">x</span> {{baz}} {{salarie.nom}}</p>`, Page: PageSetup{FontSize: 30}})
	keys := []string{}
	for _, issue := range issues {
		keys = append(keys, issue.Placeholder+"|"+issue.Message)
	}
	joined := strings.Join(keys, ";")
	for _, want := range []string{"foo.bar|", "baz|", "taille du texte"} {
		if !strings.Contains(joined, want) {
			t.Errorf("issues %q miss %q", joined, want)
		}
	}
}

func TestBuiltinTemplatesUseKnownPlaceholdersAndLegalWording(t *testing.T) {
	t.Parallel()
	for _, tmpl := range DefaultTemplates() {
		if issues := CheckTemplate(tmpl); len(issues) > 0 {
			t.Errorf("%s: %+v", tmpl.ID, issues)
		}
		if SanitizeHTML(tmpl.Body) == "" {
			t.Errorf("%s: empty after sanitizing", tmpl.ID)
		}
	}
	stc := DefaultTemplates()[3].Body
	for _, want := range []string{"soixante (60) jours", "deux exemplaires", "articles 74 et 75", "bloc_signature_salarie"} {
		if !strings.Contains(stc, want) {
			t.Errorf("STC template misses %q", want)
		}
	}
}

func TestFooterLineAndLogo(t *testing.T) {
	t.Parallel()
	line := FooterLine(testCompany(), Letterhead{LegalForm: "SARL", Capital: "1000000"})
	want := "ATLAS HOSPITALITY SARL · SARL · au capital de 1\u00a0000\u00a0000 MAD · RC 123456 · IF 45678912 · ICE 002345678000091 · CNSS 6389408 · Patente 34567890 · 45, bd Mohammed V, Casablanca"
	if line != want {
		t.Errorf("footer = %q", line)
	}
	if got := FooterLine(testCompany(), Letterhead{FooterLine: " Ligne libre "}); got != "Ligne libre" {
		t.Errorf("custom footer = %q", got)
	}
	if _, err := NormalizeLogo([]byte("pas une image")); err == nil {
		t.Error("garbage logo accepted")
	}
	if err := (Letterhead{LogoPosition: "top"}).Validate(); err == nil {
		t.Error("invalid position accepted")
	}
	if err := (Letterhead{LogoPNG: testLogo(t)}).Validate(); err != nil {
		t.Error(err)
	}
	doc, err := Render(Request{Kind: KindAttestationTravail, Company: testCompany(), Employee: testEmployee(), Letterhead: Letterhead{Tagline: "Slogan", LogoPNG: testLogo(t)}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc.HTML, `class="letterhead"`) || !strings.Contains(doc.HTML, "Slogan") || !strings.Contains(doc.HTML, "data:image/png;base64,") {
		t.Error("HTML preview misses the letterhead")
	}
}

func TestCheckTemplateFlagsBlockPlaceholdersInsideText(t *testing.T) {
	t.Parallel()
	issues := CheckTemplate(Template{ID: "x_doc", Title: "X", Format: FormatHTML, Body: `<p>Voir <span data-placeholder="tableau_salaire">x</span></p><p><span data-placeholder="bloc_signature">x</span></p>`})
	if len(issues) != 1 || issues[0].Placeholder != "tableau_salaire" || !issues[0].Warning {
		t.Fatalf("issues = %+v", issues)
	}
}
