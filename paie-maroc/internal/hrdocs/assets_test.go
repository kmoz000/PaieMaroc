package hrdocs

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"regexp"
	"strings"
	"testing"
)

// inkOnPaper is an opaque scan: white paper with a dark disc in the middle.
func inkOnPaper(t *testing.T, asJPEG bool) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 200, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 200; x++ {
			c := color.RGBA{255, 255, 255, 255}
			if dx, dy := x-100, y-60; dx*dx+dy*dy < 40*40 {
				c = color.RGBA{20, 40, 160, 255}
			}
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	var err error
	if asJPEG {
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95})
	} else {
		err = png.Encode(&buf, img)
	}
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func assetB64(t *testing.T) string {
	t.Helper()
	out, err := NormalizeStamp(inkOnPaper(t, false))
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(out)
}

func signedLetterhead(t *testing.T) Letterhead {
	stamp := assetB64(t)
	sig, err := NormalizeSignature(inkOnPaper(t, true))
	if err != nil {
		t.Fatal(err)
	}
	return Letterhead{StampPNG: stamp, Signatories: []Signatory{
		{ID: "drh", Name: "Karim Alaoui", Title: "Le Directeur des RH", ImagePNG: base64.StdEncoding.EncodeToString(sig)},
		{ID: "dg", Name: "Salma Idrissi", Title: "La Directrice générale"},
	}}
}

// imageCount counts the embedded images, not their transparency masks.
func imageCount(pdf string) int {
	return strings.Count(pdf, "/Subtype /Image") - len(regexp.MustCompile(`/SMask \d+ 0 R`).FindAllStringIndex(pdf, -1))
}

func TestSanitizeDocAssetAllowsExactlyItsAttributes(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`<div data-doc-asset="signature" data-signatory="drh" data-width-mm="500" data-align="right" data-with-cachet="true" data-caption="true" onclick="x()" style="color:red" data-foo="1" class="a"></div>`,
			`<div data-doc-asset="signature" data-width-mm="90" data-align="right" data-signatory="drh" data-with-cachet="true" data-caption="true"></div>`},
		{`<div data-doc-asset="cachet" data-signatory="drh" data-with-cachet="true" data-caption="true" data-width-mm="3" data-align="middle"></div>`,
			`<div data-doc-asset="cachet" data-width-mm="15" data-align="left"></div>`},
		{`<div data-doc-asset="signature" data-signatory="../../x" data-width-mm="abc" data-with-cachet="yes"></div>`,
			`<div data-doc-asset="signature" data-width-mm="50" data-align="left"></div>`},
		{`<div data-doc-asset="script"><p>texte</p></div>`, ``},
		{`<div data-doc-asset="cachet"><script>alert(1)</script><p>dedans</p></div>`, `<div data-doc-asset="cachet" data-width-mm="40" data-align="left"></div>`},
		{`<table data-borders="none" data-x="1"><tr><td>a</td></tr></table>`, `<table data-borders="none"><tbody><tr><td>a</td></tr></tbody></table>`},
		{`<table data-borders="dotted"><tr><td>a</td></tr></table>`, `<table><tbody><tr><td>a</td></tr></tbody></table>`},
	} {
		if got := SanitizeHTML(tc.in); got != tc.want {
			t.Errorf("SanitizeHTML(%s)\n got %s\nwant %s", tc.in, got, tc.want)
		}
	}
	// Sanitizing twice is stable (stored bodies are re-sanitized on load).
	once := SanitizeHTML(`<div data-doc-asset="signature" data-signatory="dg" data-width-mm="62.4" data-align="center" data-caption="true"></div>`)
	if SanitizeHTML(once) != once || !strings.Contains(once, `data-width-mm="62"`) {
		t.Fatalf("unstable: %s", once)
	}
}

func TestImageFollowsParagraphAlignment(t *testing.T) {
	blocks := parseBlocks(SanitizeHTML(`<p style="text-align:center"><img data-logo="company"></p><p style="text-align:right"><img data-logo="company"></p>`))
	aligns := []string{}
	for _, b := range blocks {
		if b.Kind == blockImage {
			aligns = append(aligns, b.Align)
		}
	}
	if strings.Join(aligns, ",") != "center,right" {
		t.Fatalf("image alignments = %v", aligns)
	}
}

func TestNormalizeStampMakesPaperTransparent(t *testing.T) {
	for _, asJPEG := range []bool{false, true} {
		out, err := NormalizeStamp(inkOnPaper(t, asJPEG))
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatalf("not a PNG: %v", err)
		}
		_, _, _, corner := img.At(2, 2).RGBA()
		_, _, _, centre := img.At(100, 60).RGBA()
		if corner != 0 || centre < 0xf000 {
			t.Fatalf("jpeg=%v: corner alpha %d (want 0), centre alpha %d (want opaque)", asJPEG, corner, centre)
		}
	}
	// An image that already has transparency is kept as is.
	transparent, _ := base64.StdEncoding.DecodeString(testLogo(t))
	out, err := NormalizeSignature(transparent)
	if err != nil || !bytes.Equal(out, transparent) {
		t.Fatalf("transparent PNG changed (%v)", err)
	}
}

func TestNormalizeAssetRejectsInvalidAndOversized(t *testing.T) {
	if _, err := NormalizeStamp([]byte("pas une image")); err == nil {
		t.Error("garbage accepted")
	}
	if _, err := NormalizeSignature(nil); err == nil {
		t.Error("empty file accepted")
	}
	if _, err := NormalizeStamp(make([]byte, maxLogoUploadBytes+1)); err == nil || !strings.Contains(err.Error(), "volumineuse") {
		t.Errorf("oversized upload: %v", err)
	}
}

func TestLetterheadValidatesAssets(t *testing.T) {
	good := signedLetterhead(t)
	if err := good.Validate(); err != nil {
		t.Fatalf("valid letterhead rejected: %v", err)
	}
	notPNG := base64.StdEncoding.EncodeToString([]byte("GIF89a"))
	tooBig := base64.StdEncoding.EncodeToString(make([]byte, maxImageBytes+1))
	many := make([]Signatory, MaxSignatories+1)
	for i := range many {
		many[i] = Signatory{ID: string(rune('a' + i)), Name: "X"}
	}
	for name, mutate := range map[string]func(*Letterhead){
		"stamp not png":    func(l *Letterhead) { l.StampPNG = notPNG },
		"stamp too big":    func(l *Letterhead) { l.StampPNG = tooBig },
		"stamp not base64": func(l *Letterhead) { l.StampPNG = "%%%" },
		"signature bad":    func(l *Letterhead) { l.Signatories[0].ImagePNG = notPNG },
		"duplicate id":     func(l *Letterhead) { l.Signatories[1].ID = "drh" },
		"bad id":           func(l *Letterhead) { l.Signatories[1].ID = "Bad ID" },
		"no name":          func(l *Letterhead) { l.Signatories[1].Name = "  " },
		"long title":       func(l *Letterhead) { l.Signatories[1].Title = strings.Repeat("x", 121) },
		"too many":         func(l *Letterhead) { l.Signatories = many },
	} {
		l := signedLetterhead(t)
		mutate(&l)
		if err := l.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func assetRequest(t *testing.T, body string, letterhead Letterhead) Request {
	tmpl := Template{ID: "attestation_cachet", Title: "Attestation", Body: body, Format: FormatHTML, Page: PageSetup{HideFooter: true, HideHeader: true}}
	return Request{Template: &tmpl, Company: testCompany(), Employee: testEmployee(), IssueDate: "2026-12-12", Letterhead: letterhead}
}

func TestRenderDrawsStampAndSignatures(t *testing.T) {
	body := `<p>Corps</p><div data-doc-asset="cachet" data-width-mm="40" data-align="center"></div>` +
		`<div data-doc-asset="signature" data-signatory="drh" data-width-mm="50" data-align="right" data-with-cachet="true" data-caption="true"></div>` +
		`<table data-borders="none"><tr><td><p>Le salarié</p></td><td><p>L'employeur</p><div data-doc-asset="signature" data-caption="true"></div></td></tr></table>`
	request := assetRequest(t, body, signedLetterhead(t))
	out, err := RenderPDF(request)
	if err != nil {
		t.Fatal(err)
	}
	checkPDF(t, out.Data, 1)
	text := uncompressed(t, func() (PDF, error) { return RenderPDF(request) })
	if n := imageCount(text); n != 2 { // one stamp and one signature, each embedded once
		t.Errorf("embedded images = %d, want 2", n)
	}
	if strings.Count(text, "Alaoui") < 2 || !strings.Contains(text, "Directeur") {
		t.Error("signature captions missing")
	}
	doc, err := Render(request)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(doc.HTML, `<img alt="" style="position:absolute`) != 4 || !strings.Contains(doc.HTML, `table class="layout"`) {
		t.Errorf("HTML preview: %d positioned images", strings.Count(doc.HTML, `style="position:absolute`))
	}
}

func TestMissingAssetsFallBackToText(t *testing.T) {
	body := `<p>Corps</p><div data-doc-asset="cachet"></div><div data-doc-asset="signature" data-signatory="dg" data-with-cachet="true"></div>` +
		`<div data-doc-asset="signature" data-signatory="parti"></div>`
	// dg has no image; "parti" no longer exists; no stamp configured.
	letterhead := signedLetterhead(t)
	letterhead.StampPNG = ""
	request := assetRequest(t, body, letterhead)
	request.SignatoryName, request.SignatoryTitle = "Nadia Berrada", "Gérante"
	text := uncompressed(t, func() (PDF, error) { return RenderPDF(request) })
	if n := imageCount(text); n != 0 {
		t.Errorf("images = %d, want none", n)
	}
	for _, want := range []string{"Salma", "Idrissi", "Nadia", "Berrada"} {
		if !strings.Contains(text, want) {
			t.Errorf("fallback text %q missing", want)
		}
	}
	doc, err := Render(request)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(doc.HTML, "<img") {
		t.Error("HTML preview must not contain an image")
	}
	// Nothing configured at all: still renders, dotted line instead of a name.
	empty := assetRequest(t, `<div data-doc-asset="signature"></div>`, Letterhead{})
	if text := uncompressed(t, func() (PDF, error) { return RenderPDF(empty) }); imageCount(text) != 0 {
		t.Error("image drawn without assets")
	}
}

func TestBlocSignatureUsesAssetsOfTheNamedSignatory(t *testing.T) {
	body := `<p>Corps</p><p><span data-placeholder="bloc_signature">{{bloc_signature}}</span></p>`
	count := func(letterhead Letterhead, name string) int {
		request := assetRequest(t, body, letterhead)
		request.SignatoryName = name
		return imageCount(uncompressed(t, func() (PDF, error) { return RenderPDF(request) }))
	}
	if n := count(Letterhead{}, "Karim Alaoui"); n != 0 {
		t.Errorf("no assets: %d images", n)
	}
	if n := count(signedLetterhead(t), "karim  ALAOUI"); n != 2 {
		t.Errorf("named signatory: %d images, want signature + stamp", n)
	}
	if n := count(signedLetterhead(t), "Quelqu'un d'autre"); n != 1 {
		t.Errorf("other signatory: %d images, want the stamp only", n)
	}
	// No signatory typed: the default (first) signatory signs and is named.
	request := assetRequest(t, body, signedLetterhead(t))
	text := uncompressed(t, func() (PDF, error) { return RenderPDF(request) })
	if imageCount(text) != 2 || !strings.Contains(text, "Alaoui") {
		t.Error("default signatory not used")
	}
}

func TestTableCellKeepsOneAssetAndNoStrayBreak(t *testing.T) {
	blocks := parseBlocks(SanitizeHTML(`<table><tr><td><p>Avant</p><p><img data-logo="company"></p><div data-doc-asset="cachet"></div>` +
		`<div data-doc-asset="signature" data-signatory="drh"></div><p>Après</p></td></tr></table>`))
	if len(blocks) != 1 || blocks[0].Kind != blockTable {
		t.Fatalf("blocks = %+v", blocks)
	}
	c := blocks[0].Rows[0][0]
	if c.Asset == nil || c.Asset.Kind != "cachet" {
		t.Fatalf("cell asset = %+v, want the first one (cachet)", c.Asset)
	}
	breaks := 0
	for _, r := range c.Runs {
		if r.Break {
			breaks++
		}
	}
	if breaks != 1 {
		t.Fatalf("cell runs = %+v: want « Avant », one break, « Après »", c.Runs)
	}
}
