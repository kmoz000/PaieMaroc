package hrdocs

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

func init() {
	fixedTime = func() time.Time { return time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC) }
}

func testCompany() Company {
	return Company{Name: "ATLAS HOSPITALITY SARL", Address: "45, bd Mohammed V", City: "Casablanca", ICE: "002345678000091",
		IF: "45678912", RC: "123456", Patente: "34567890", AffiliateCNSS: "6389408"}
}

func testEmployee() payroll.Employee {
	return payroll.Employee{ID: "00085", FirstName: "Aïcha", LastName: "Bennani", CIN: "JM53498", Gender: "F", HireDate: "2019-01-01",
		JobTitle: "Comptable principale", CNSS: "123453128", ContractType: "CDI", DaysWorked: 26, GrossCentimes: 900_000}
}

func testLogo(t *testing.T) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 240, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 240; x++ {
			img.Set(x, y, color.NRGBA{R: uint8(x), G: 60, B: 140, A: uint8(120 + y)})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	normalized, err := NormalizeLogo(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(normalized)
}

// pdfText returns the uncompressed content of a PDF rendered without
// compression (tests only), decoded from Windows-1252.
func checkPDF(t *testing.T, data []byte, wantPages int) {
	t.Helper()
	if !bytes.HasPrefix(data, []byte("%PDF-1.")) {
		t.Fatalf("missing PDF header: %q", data[:min(8, len(data))])
	}
	if !bytes.HasSuffix(bytes.TrimSpace(data), []byte("%%EOF")) || !bytes.Contains(data, []byte("trailer")) || !bytes.Contains(data, []byte("startxref")) {
		t.Fatal("missing PDF trailer")
	}
	count := regexp.MustCompile(`/Type /Pages\s*/Kids \[[^\]]*\]\s*/Count (\d+)`).FindSubmatch(data)
	if count == nil {
		t.Fatal("page tree not found")
	}
	if n, _ := strconv.Atoi(string(count[1])); n != wantPages {
		t.Fatalf("pages = %d, want %d", n, wantPages)
	}
}

func uncompressed(t *testing.T, render func() (PDF, error)) string {
	t.Helper()
	disableCompression = true
	defer func() { disableCompression = false }()
	out, err := render()
	if err != nil {
		t.Fatal(err)
	}
	// Text is written word by word as Windows-1252 literal strings: join them
	// with spaces and decode the accents the tests check.
	raw := string(out.Data)
	parts := []string{raw}
	for _, m := range regexp.MustCompile(`\(((?:\\.|[^\\)])*)\) Tj`).FindAllStringSubmatch(raw, -1) {
		parts = append(parts, m[1])
	}
	text := strings.Join(parts, " ")
	return strings.NewReplacer("\xe9", "é", "\xe8", "è", "\xef", "ï", "\xe0", "à", "\xc7", "Ç", "\\(", "(", "\\)", ")").Replace(text)
}

func dump(t *testing.T, name string, data []byte) {
	if dir := os.Getenv("PAIEMAROC_PDF_DUMP"); dir != "" {
		_ = os.WriteFile(filepath.Join(dir, name), data, 0o600)
	}
}

func TestRenderPDFEveryBuiltinDocument(t *testing.T) {
	logo := testLogo(t)
	for _, kind := range []string{KindAttestationTravail, KindAttestationSalaire, KindCertificatTravail, KindSoldeToutCompte} {
		request := Request{Kind: kind, Company: testCompany(), Employee: testEmployee(), IssueDate: "2026-12-12", ExitDate: "2026-12-31",
			SignatoryName: "Karim Benali", SignatoryTitle: "Directeur des ressources humaines", MonthlyGross: 900_000, MonthlyNet: 742_310,
			Letterhead: Letterhead{LogoPNG: logo, Tagline: "Hôtellerie & restauration", LegalForm: "SARL", Capital: "100000", Phone: "05 22 00 00 00", Email: "rh@atlas.ma"},
			STC:        &STCInput{Reason: ReasonDismissal, MonthlyGrossCentimes: 900_000, DaysWorkedLastMonth: 26, RemainingLeaveDays: 12}}
		out, err := RenderPDF(request)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		checkPDF(t, out.Data, out.Pages)
		if out.Pages != 1 {
			t.Errorf("%s: %d pages, want 1", kind, out.Pages)
		}
		dump(t, kind+".pdf", out.Data)
		text := uncompressed(t, func() (PDF, error) { return RenderPDF(request) })
		for _, want := range []string{"BENNANI", "Aïcha", "ATLAS HOSPITALITY SARL", "Fait à Casablanca, le 12 décembre 2026", "Karim Benali",
			"RC 123456", "ICE 002345678000091", "capital de 100", "/Subtype /Image"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: PDF text misses %q", kind, want)
			}
		}
		if kind == KindSoldeToutCompte {
			for _, want := range []string{"soixante (60) jours", "deux exemplaires", "lu et approuvé", "Total brut à percevoir"} {
				if !strings.Contains(text, want) {
					t.Errorf("STC misses %q", want)
				}
			}
		}
		if kind == KindCertificatTravail && !strings.Contains(text, "article 72") {
			t.Error("certificat must cite article 72")
		}
	}
}

func TestRenderPDFPaginatesLongTemplates(t *testing.T) {
	body := `<h1 style="text-align:center">NOTE</h1>` + strings.Repeat(`<p style="text-align:justify">Paragraphe <strong>gras</strong> et <em>italique</em> pour <span data-placeholder="salarie.nom">x</span>, `+
		`avec du texte suffisamment long pour remplir plusieurs lignes et forcer la pagination automatique du document A4.</p>`, 60) +
		`<div data-page-break="true"></div><p>Dernière page</p>`
	tmpl := Template{ID: "note_longue", Title: "Note", Body: body, Format: FormatHTML}
	request := Request{Template: &tmpl, Company: testCompany(), Employee: testEmployee(), IssueDate: "2026-12-12"}
	out, err := RenderPDF(request)
	if err != nil {
		t.Fatal(err)
	}
	if out.Pages < 3 {
		t.Fatalf("pages = %d, want ≥ 3", out.Pages)
	}
	checkPDF(t, out.Data, out.Pages)
	text := uncompressed(t, func() (PDF, error) { return RenderPDF(request) })
	if !strings.Contains(text, "Page 1 / ") || !strings.Contains(text, "Dernière page") {
		t.Error("page numbers or final page missing")
	}
	dump(t, "long.pdf", out.Data)
}

func TestRenderPDFRichFormatting(t *testing.T) {
	body := `<h2>Titre 2</h2><p style="text-align:center;line-height:1.6"><span style="font-family:'Times New Roman';font-size:14pt;color:#c0392b">Rouge</span> ` +
		`<u>souligné</u> <s>barré</s> <span style="background-color:#fff176">surligné</span></p><ul><li><p>un</p><ol><li><p>sous</p></li></ol></li></ul>` +
		`<table><tbody><tr><th>A</th><th>B</th></tr><tr><td colspan="2">fusion</td></tr></tbody></table><hr><p style="margin-left:48px">retrait</p><img data-logo="company">`
	tmpl := Template{ID: "riche", Title: "Riche", Body: body, Format: FormatHTML, Page: PageSetup{FontFamily: "Times New Roman", FontSize: 12, HideFooter: true}}
	request := Request{Template: &tmpl, Company: testCompany(), Employee: testEmployee(), Letterhead: Letterhead{LogoPNG: testLogo(t), LogoPosition: "center"}}
	out, err := RenderPDF(request)
	if err != nil {
		t.Fatal(err)
	}
	checkPDF(t, out.Data, 1)
	text := uncompressed(t, func() (PDF, error) { return RenderPDF(request) })
	for _, want := range []string{"/Times-Roman", "/Helvetica-Bold", "Rouge", "fusion", "1.", "retrait"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(text, "RC 123456") {
		t.Error("footer must be hidden")
	}
	dump(t, "rich.pdf", out.Data)
}

// Two bulletins per A4 sheet: three employees print on two sheets.
func TestPayslipsPDFTwoPerSheet(t *testing.T) {
	rows := []Payslip{}
	for i, name := range []string{"Bennani", "Haddad", "El Idrissi"} {
		e := testEmployee()
		e.LastName, e.ID, e.RIB = name, "0000"+strconv.Itoa(i), "011780000012345678901234"
		e.Period = "2026-11"
		result, err := payroll.Calculate(e)
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, Payslip{Period: "2026-11", Row: result})
	}
	for _, onPayslips := range []bool{false, true} {
		out, err := RenderPayslipsPDF(testCompany(), Letterhead{OnPayslips: onPayslips, LogoPNG: testLogo(t)}, rows)
		if err != nil {
			t.Fatal(err)
		}
		checkPDF(t, out.Data, 2)
		dump(t, "payslips-"+strconv.FormatBool(onPayslips)+".pdf", out.Data)
	}
	text := uncompressed(t, func() (PDF, error) { return RenderPayslipsPDF(testCompany(), Letterhead{}, rows[:1]) })
	for _, want := range []string{"BULLETIN DE PAIE", "BENNANI", "Novembre 2026", "Cotisation CNSS", "NET ", "Total Brut"} {
		if !strings.Contains(text, want) {
			t.Errorf("payslip misses %q", want)
		}
	}
	if _, err := RenderPayslipsPDF(testCompany(), Letterhead{}, nil); err == nil {
		t.Error("empty batch must fail")
	}
}

func TestTextTransliteratesOutsideWindows1252(t *testing.T) {
	w := newWriter(PageSetup{}, testCompany(), Letterhead{}, false, false)
	if got := w.text("é€’«»"); got != "\xe9\x80\x92\xab\xbb" {
		t.Errorf("cp1252 = %q", got)
	}
	if got := w.text("Ł ō 中"); got != "? o ?" {
		t.Errorf("fallback = %q", got)
	}
}

func TestDocumentFileName(t *testing.T) {
	e := payroll.Employee{LastName: "Bennani", FirstName: "Aïcha"}
	if got := DocumentFileName(KindAttestationTravail, "", e, "2026-12-12"); got != "Attestation_travail_BENNANI_Aicha_2026-12-12.pdf" {
		t.Errorf("name = %q", got)
	}
	if got := PayslipFileName("2026-11", payroll.Employee{LastName: "El Idrissi", FirstName: "Omar"}); got != "Bulletin_2026-11_EL_IDRISSI_Omar.pdf" {
		t.Errorf("payslip name = %q", got)
	}
}

// Sites that are separate companies: each payslip prints its own company.
func TestPayslipsPDFPerSlipIdentity(t *testing.T) {
	rows := []Payslip{}
	for i, name := range []string{"Bennani", "Haddad"} {
		e := testEmployee()
		e.LastName, e.ID, e.RIB = name, "0000"+strconv.Itoa(i), "011780000012345678901234"
		e.Period = "2026-11"
		result, err := payroll.Calculate(e)
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, Payslip{Period: "2026-11", Row: result})
	}
	other := testCompany()
	other.Name, other.ICE = "SEVEN WAVES SARL", "003359195000033"
	rows[1].Company = &other
	rows[1].Letterhead = &Letterhead{OnPayslips: true, LogoPNG: testLogo(t), Tagline: "Transport touristique"}
	out, err := RenderPayslipsPDF(testCompany(), Letterhead{OnPayslips: true, LogoPNG: testLogo(t)}, rows)
	if err != nil {
		t.Fatal(err)
	}
	checkPDF(t, out.Data, 1)
	text := uncompressed(t, func() (PDF, error) {
		return RenderPayslipsPDF(testCompany(), Letterhead{OnPayslips: true}, rows)
	})
	for _, want := range []string{testCompany().Name, "SEVEN WAVES SARL", "003359195000033"} {
		if !strings.Contains(text, want) {
			t.Errorf("payslips miss %q", want)
		}
	}
}
