package hrdocs

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

func livreRows(t *testing.T, n int) []payroll.Result {
	t.Helper()
	rows := make([]payroll.Result, 0, n)
	for i := 0; i < n; i++ {
		e := testEmployee()
		e.ID = fmt.Sprintf("E%04d", i)
		e.RIB = "011780000012345678901234"
		e.GrossCentimes = int64(500_000 + i*1_000)
		row, err := payroll.Calculate(e)
		if err != nil {
			t.Fatalf("calcul: %v", err)
		}
		rows = append(rows, row)
	}
	return rows
}

func TestRenderLivrePDFIsLandscapeWithTotals(t *testing.T) {
	disableCompression = true
	defer func() { disableCompression = false }()
	rows := livreRows(t, 3)
	pdf, err := RenderLivrePDF(testCompany(), "2026-10", payroll.RulesVersion, rows)
	if err != nil {
		t.Fatal(err)
	}
	if pdf.Pages != 1 || pdf.Title != "Livre de paie octobre 2026" {
		t.Fatalf("pages=%d title=%q", pdf.Pages, pdf.Title)
	}
	// Landscape A4: 841.89 x 595.28 pt.
	if !bytes.Contains(pdf.Data, []byte("/MediaBox [0 0 841.89 595.28]")) {
		t.Fatalf("not landscape A4")
	}
	var net int64
	for _, r := range rows {
		net += r.NetPay
	}
	for _, want := range []string{"LIVRE DE PAIE", "TOTAL", "3 salari", amountFR(net)} {
		if !bytes.Contains(pdf.Data, []byte(want)) && !bytes.Contains(pdf.Data, []byte(strings.ReplaceAll(want, " ", "\xa0"))) {
			t.Errorf("PDF sans %q", want)
		}
	}
	dump(t, "livre-sample.pdf", pdf.Data)
}

// The Livre de paie prints no letterhead (no logo, no designed header or
// footer, no legal footer line): a compact identity line heads each page.
func TestRenderLivrePDFHasNoLetterhead(t *testing.T) {
	rows := livreRows(t, 60)
	text := uncompressed(t, func() (PDF, error) { return RenderLivrePDF(testCompany(), "2026-10", payroll.RulesVersion, rows) })
	for _, want := range []string{testCompany().Name, "ICE : " + testCompany().ICE, "N\xb0 CNSS : " + testCompany().AffiliateCNSS,
		"LIVRE DE PAIE", "OCTOBRE 2026", "Page 1 /", "Page 2 /"} {
		if !strings.Contains(text, want) {
			t.Errorf("livre misses %q", want)
		}
	}
	// FooterLine would print "RC …", "IF …" and "ICE 0023…" (no colon); a logo
	// would be an image XObject.
	for _, banned := range []string{"RC " + testCompany().RC, "ICE " + testCompany().ICE, "IF " + testCompany().IF, "/Subtype /Image"} {
		if strings.Contains(text, banned) {
			t.Errorf("livre prints letterhead %q", banned)
		}
	}
}

func TestRenderLivrePDFPaginatesBigMonths(t *testing.T) {
	pdf, err := RenderLivrePDF(testCompany(), "2026-10", payroll.RulesVersion, livreRows(t, 200))
	if err != nil {
		t.Fatal(err)
	}
	if pdf.Pages < 5 {
		t.Fatalf("200 salariés sur %d page(s)", pdf.Pages)
	}
	if _, err := RenderLivrePDF(testCompany(), "2026-13", payroll.RulesVersion, livreRows(t, 1)); err == nil {
		t.Fatal("période invalide acceptée")
	}
	if _, err := RenderLivrePDF(testCompany(), "2026-10", payroll.RulesVersion, nil); err == nil {
		t.Fatal("livre vide accepté")
	}
}
