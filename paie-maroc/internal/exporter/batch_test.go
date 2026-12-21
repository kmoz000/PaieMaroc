package exporter_test

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
)

func TestGenerateBundleOneFilePerPeriod(t *testing.T) {
	t.Parallel()

	october := validRequest(exporter.FormatSIMT500)
	november := validRequest(exporter.FormatSIMT500)
	november.Period = "2026-11"
	november.BatchNumber = october.BatchNumber + 1

	bundle, err := exporter.GenerateBundle([]exporter.Request{october, november})
	if err != nil {
		t.Fatalf("GenerateBundle() error = %v", err)
	}
	if len(bundle.Entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(bundle.Entries))
	}
	// Aggregate totals are the sum of the per-period files.
	if bundle.RecordCount != 4 || bundle.TotalCentimes != 2*1_211_500 {
		t.Fatalf("records=%d total=%d, want 4 / %d", bundle.RecordCount, bundle.TotalCentimes, 2*1_211_500)
	}
	if !strings.Contains(bundle.Name, "2026-10") || !strings.Contains(bundle.Name, "2026-11") {
		t.Fatalf("bundle name %q should span both periods", bundle.Name)
	}
	reader, err := zip.NewReader(bytes.NewReader(bundle.Content), int64(len(bundle.Content)))
	if err != nil {
		t.Fatalf("zip.NewReader() error = %v", err)
	}
	if len(reader.File) != 2 {
		t.Fatalf("zip has %d files, want 2 (one per period)", len(reader.File))
	}
	names := map[string]bool{}
	for _, f := range reader.File {
		names[f.Name] = true
	}
	if !names["PAIE_SIMT500_2026-10.txt"] || !names["PAIE_SIMT500_2026-11.txt"] {
		t.Fatalf("zip entries = %v, want one file per period", names)
	}
}

func TestGenerateBundleWarnsAndKeepsOtherPeriods(t *testing.T) {
	t.Parallel()

	october := validRequest(exporter.FormatSIMT500)
	november := validRequest(exporter.FormatSIMT500)
	november.Period = "2026-11"
	november.Payroll.Rows[0].Employee.RIB = "" // one row left out
	december := validRequest(exporter.FormatSIMT500)
	december.Period = "2026-12"
	for i := range december.Payroll.Rows {
		december.Payroll.Rows[i].Employee.RIB = "" // nothing to pay: period left out
	}

	bundle, err := exporter.GenerateBundle([]exporter.Request{october, november, december})
	if err != nil {
		t.Fatalf("GenerateBundle() error = %v, want the valid periods written", err)
	}
	if len(bundle.Entries) != 2 || bundle.RecordCount != 3 {
		t.Fatalf("entries=%d records=%d, want 2 / 3", len(bundle.Entries), bundle.RecordCount)
	}
	var novemberRow, decemberPeriod bool
	for _, warning := range bundle.Warnings {
		novemberRow = novemberRow || (warning.EmployeeID == "EMP-001" && strings.HasPrefix(warning.Message, "2026-11"))
		decemberPeriod = decemberPeriod || warning.Field == "période 2026-12"
	}
	if !novemberRow || !decemberPeriod {
		t.Fatalf("warnings = %+v", bundle.Warnings)
	}

	if _, err := exporter.GenerateBundle([]exporter.Request{december}); err == nil || !strings.Contains(err.Error(), "2026-12") {
		t.Fatalf("all periods empty: error = %v, want one naming 2026-12", err)
	}
}

func TestGenerateBundleRejectsEmptySelection(t *testing.T) {
	t.Parallel()
	if _, err := exporter.GenerateBundle(nil); err == nil {
		t.Fatal("GenerateBundle(nil) error = nil, want an empty-selection error")
	}
}

func TestGenerateAnalyticsSummary(t *testing.T) {
	t.Parallel()

	rows := []exporter.AnalyticsRow{
		{Period: "2026-10", Site: "SITE-01", Headcount: 2, Gross: 1_400_000, EmployeeSocial: 100_000,
			IncomeTax: 88_500, Deductions: 188_500, Net: 1_211_500, TransferNet: 1_211_500, EmployerCharges: 300_000, EmployerCost: 1_700_000},
		{Period: "2026-11", Site: "SITE-01", Headcount: 2, Gross: 1_400_000, EmployeeSocial: 100_000,
			IncomeTax: 88_500, Deductions: 188_500, Net: 1_211_500, CashNet: 1_211_500, EmployerCharges: 300_000, EmployerCost: 1_700_000},
	}
	file, err := exporter.GenerateAnalytics("Atlas Conseil", rows)
	if err != nil {
		t.Fatalf("GenerateAnalytics() error = %v", err)
	}
	if file.RecordCount != 2 || file.TotalCentimes != 2*1_211_500 {
		t.Fatalf("records=%d total=%d", file.RecordCount, file.TotalCentimes)
	}
	content := string(file.Content)
	if !strings.HasPrefix(content, "\xEF\xBB\xBF") {
		t.Fatal("expected a UTF-8 BOM for Excel")
	}
	// Comma decimals, per the annual-statement convention.
	if !strings.Contains(content, "12115,00") {
		t.Fatalf("net should use a comma decimal separator; got:\n%s", content)
	}
	// Grand total line present, amounts summed.
	if !strings.Contains(content, "TOTAL") || !strings.Contains(content, "24230,00") {
		t.Fatalf("missing summed TOTAL line:\n%s", content)
	}
	if !strings.Contains(file.Name, "2026-10") || !strings.Contains(file.Name, "2026-11") {
		t.Fatalf("file name %q should span both periods", file.Name)
	}
}

func TestGenerateAnalyticsNeutralisesFormulaInSiteName(t *testing.T) {
	t.Parallel()
	rows := []exporter.AnalyticsRow{{Period: "2026-10", Site: "=HYPERLINK()", Headcount: 1, Net: 100}}
	file, err := exporter.GenerateAnalytics("Atlas", rows)
	if err != nil {
		t.Fatalf("GenerateAnalytics() error = %v", err)
	}
	if !strings.Contains(string(file.Content), "'=HYPERLINK()") {
		t.Fatal("expected formula-like site name to be escaped")
	}
}

func TestGenerateAnalyticsRejectsEmpty(t *testing.T) {
	t.Parallel()
	if _, err := exporter.GenerateAnalytics("Atlas", nil); err == nil {
		t.Fatal("GenerateAnalytics(nil) error = nil, want an empty-selection error")
	}
}
