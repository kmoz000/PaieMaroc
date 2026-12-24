package hrdocs

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

func designedLetterhead(t *testing.T) Letterhead {
	t.Helper()
	l := Letterhead{LogoPNG: testLogo(t), Tagline: "Hôtellerie & restauration", LegalForm: "SARL", Capital: "100000", Phone: "05 22 00 00 00", Email: "rh@atlas.ma"}
	frames := DefaultFrames(l)
	frames.Header.Items = append(frames.Header.Items,
		FrameItem{ID: "badge", Kind: "text", Anchor: "right", Y: 4, W: 40, H: 8, Z: 5, Background: "#e8f3ec", Border: 0.2, Padding: 1,
			HTML: `<p style="text-align: right"><strong><span style="color: #02522a">ICE <span data-placeholder="societe.ice">{{societe.ice}}</span></span></strong></p><script>alert(1)</script>`},
		FrameItem{ID: "cols", Kind: "columns", Anchor: "full", Y: 22, H: 6, Z: 3, Columns: []FrameColumn{
			{Weight: 1, HTML: `<p>RC <span data-placeholder="societe.rc">x</span></p>`},
			{Weight: 2, HTML: `<p style="text-align: center">Le <span data-placeholder="date">x</span></p>`},
		}},
		FrameItem{ID: "crop", Kind: "image", X: 150, Y: 14, W: 20, H: 8, Image: l.LogoPNG, CropLeft: 10, CropRight: 10, Z: -1},
	)
	frames.FirstPageDifferent = true
	frames.FirstHeader = Frame{HeightMM: 50, Items: []FrameItem{{ID: "cover", Kind: "text", Anchor: "center", Y: 10, W: 120, H: 20,
		HTML: `<h1 style="text-align: center">PREMIÈRE PAGE <span data-placeholder="societe.nom">x</span></h1>`}}}
	l.Layout = &frames
	return l
}

// A designed header/footer is sanitized, validated and drawn by every PDF
// (HR documents, payslips, Livre de paie): fields resolved, page numbers per
// page, first page different, scripts dropped, body kept above the footer.
func TestDesignedFramesInEveryPDF(t *testing.T) {
	l := designedLetterhead(t)
	if err := l.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	sanitized := l.Sanitized()
	for _, item := range sanitized.Layout.Header.Items {
		if strings.Contains(item.HTML, "script") || strings.Contains(item.HTML, "alert") {
			t.Fatalf("script kept: %s", item.HTML)
		}
	}
	long := strings.Repeat("<p>Ligne de contenu suffisamment longue pour remplir la page.</p>", 120)
	request := Request{Kind: KindAttestationTravail, Company: testCompany(), Employee: testEmployee(), IssueDate: "2026-12-12",
		SignatoryName: "Karim Benali", Letterhead: l,
		Template: &Template{ID: "long", Title: "Long", Format: "html", Body: "<h1>Note</h1>" + long}}
	out, err := RenderPDF(request)
	if err != nil {
		t.Fatal(err)
	}
	if out.Pages < 3 {
		t.Fatalf("pages = %d, want ≥ 3", out.Pages)
	}
	checkPDF(t, out.Data, out.Pages)
	dump(t, "frames-document.pdf", out.Data)
	text := uncompressed(t, func() (PDF, error) { return RenderPDF(request) })
	for _, want := range []string{"PREMIÈRE", "ICE 002345678000091", "RC 123456", "Le 12/12/2026", "Page 1 /", "Page 2 /", "Page 3 /", "restauration"} {
		if !strings.Contains(text, strings.ReplaceAll(want, "È", "\xc8")) && !strings.Contains(text, want) {
			t.Errorf("PDF misses %q", want)
		}
	}
	if strings.Contains(text, "alert") || strings.Contains(text, "{{") {
		t.Error("unresolved field or script in the PDF")
	}
	// The first page uses its own header only (uncompressed() lists each
	// string twice: raw stream + extracted text).
	if strings.Count(text, "PREMI") != 2 {
		t.Errorf("first-page header drawn %d times", strings.Count(text, "PREMI"))
	}

	slips, err := RenderPayslipsPDF(testCompany(), Letterhead{OnPayslips: true, Layout: l.Layout, LogoPNG: l.LogoPNG},
		[]Payslip{{Period: "2026-11", Row: mustCalc(t)}, {Period: "2026-11", Row: mustCalc(t)}})
	if err != nil || slips.Pages != 1 {
		t.Fatalf("payslips: %d pages, %v", slips.Pages, err)
	}
	dump(t, "frames-payslips.pdf", slips.Data)
	// The Livre de paie prints no letterhead: neither the designed header and
	// footer nor the logo, only its own company identity line.
	livre, err := RenderLivrePDF(testCompany(), "2026-11", "2026", []payroll.Result{mustCalc(t)})
	if err != nil || livre.Pages != 1 {
		t.Fatalf("livre: %d pages, %v", livre.Pages, err)
	}
	livreText := uncompressed(t, func() (PDF, error) {
		return RenderLivrePDF(testCompany(), "2026-11", "2026", []payroll.Result{mustCalc(t)})
	})
	for _, banned := range []string{"PREMI", "ICE 002345678000091", "RC 123456", "Le 12/12/2026", "restauration", "Page 1 /", "/Subtype /Image"} {
		if strings.Contains(livreText, banned) {
			t.Errorf("livre prints letterhead %q", banned)
		}
	}

	plain := request
	plain.Template = nil
	samePages := *l.Layout
	samePages.FirstPageDifferent = false
	plain.Letterhead.Layout = &samePages
	if single, err := RenderPDF(plain); err != nil {
		t.Fatal(err)
	} else {
		dump(t, "frames-attestation.pdf", single.Data)
	}

	doc, err := Render(request)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc.HTML, "lh-frame lh-header") || !strings.Contains(doc.HTML, "002345678000091") || strings.Contains(doc.HTML, "<script") {
		t.Error("HTML preview misses the designed header")
	}
}

func mustCalc(t *testing.T) payroll.Result {
	t.Helper()
	e := testEmployee()
	e.RIB = "011780000012345678901296"
	e.Period = "2026-11"
	row, err := payroll.Calculate(e)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func TestFramesValidateAndClamp(t *testing.T) {
	bad := Letterhead{Layout: &Frames{Enabled: true, Header: Frame{HeightMM: 500}}}
	if err := bad.Validate(); err == nil {
		t.Error("a 500 mm header must be refused")
	}
	notPNG := Letterhead{Layout: &Frames{Enabled: true, Header: Frame{HeightMM: 20, Items: []FrameItem{{ID: "x", Kind: "image", Image: base64.StdEncoding.EncodeToString([]byte("GIF89a"))}}}}}
	if err := notPNG.Validate(); err == nil {
		t.Error("a non-PNG image must be refused")
	}
	clamped := SanitizeFrames(&Frames{Header: Frame{HeightMM: 30, Items: []FrameItem{
		{ID: "<bad id>", Kind: "text", X: 9999, Y: -500, W: -3, Anchor: "nowhere", Border: 50, Background: "red;}"},
		{ID: "gone", Kind: "iframe"},
		{ID: "empty-image", Kind: "image"},
	}}})
	items := clamped.Header.Items
	if len(items) != 1 || items[0].ID == "<bad id>" || items[0].X != maxFramePageMM || items[0].Y != -20 || items[0].W != 0 ||
		items[0].Anchor != "free" || items[0].Border != 3 || items[0].Background != "" {
		t.Fatalf("clamped = %+v", items)
	}
}

func TestCropAndNormalizeFrameImage(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 3000, 1000))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	out, err := NormalizeFrameImage(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := png.DecodeConfig(bytes.NewReader(out))
	if cfg.Width != maxFramePixels || cfg.Height != 600 {
		t.Fatalf("normalized to %dx%d", cfg.Width, cfg.Height)
	}
	cropped, err := croppedPNG(FrameItem{Image: base64.StdEncoding.EncodeToString(out), CropLeft: 25, CropTop: 10})
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ = png.DecodeConfig(bytes.NewReader(cropped))
	if cfg.Width != 1350 || cfg.Height != 540 {
		t.Fatalf("cropped to %dx%d", cfg.Width, cfg.Height)
	}
}

// A line made only of empty fields disappears (no slogan → no blank line); a
// deliberately empty paragraph keeps its line.
func TestEmptyFieldLinesAreDropped(t *testing.T) {
	values := map[string]string{"societe.slogan": "", "societe.nom": "Atlas"}
	field := func(key string) []run { return []run{{Placeholder: key}} }
	if !emptyFieldLine(field("societe.slogan"), resolveFrameRuns(field("societe.slogan"), values, 1)) {
		t.Error("an empty slogan line must be dropped")
	}
	withSeparator := []run{{Placeholder: "societe.slogan"}, {Text: " — "}, {Placeholder: "societe.slogan"}}
	if !emptyFieldLine(withSeparator, resolveFrameRuns(withSeparator, values, 1)) {
		t.Error("separators alone must not keep the line")
	}
	if emptyFieldLine(field("societe.nom"), resolveFrameRuns(field("societe.nom"), values, 1)) {
		t.Error("a filled field keeps its line")
	}
	if emptyFieldLine(nil, nil) {
		t.Error("an empty paragraph keeps its line")
	}
}

// Payslips of two companies sharing a sheet: each half prints its own
// employer (company settings), never the designed header.
func TestPayslipHalvesPrintTheirOwnEmployer(t *testing.T) {
	l := designedLetterhead(t)
	l.OnPayslips = true
	l.Layout.FirstPageDifferent = false
	other := testCompany()
	other.Name, other.ICE = "SEVEN WAVES SARL", "003359195000033"
	slips := []Payslip{
		{Period: "2026-11", Row: mustCalc(t)},
		{Period: "2026-11", Row: mustCalc(t), Company: &other, Letterhead: &l},
	}
	text := uncompressed(t, func() (PDF, error) { return RenderPayslipsPDF(testCompany(), l, slips) })
	for _, want := range []string{testCompany().Name, "ICE : " + testCompany().ICE, "SEVEN WAVES SARL", "ICE : 003359195000033"} {
		if !strings.Contains(text, want) {
			t.Errorf("payslip halves miss %q", want)
		}
	}
	for _, banned := range []string{"ICE " + testCompany().ICE, "ICE 003359195000033", "restauration", "/Subtype /Image"} {
		if strings.Contains(text, banned) {
			t.Errorf("letterhead %q printed on a built-in payslip", banned)
		}
	}
}
