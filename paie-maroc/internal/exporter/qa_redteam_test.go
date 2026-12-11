package exporter_test

// QA red-team tests. Each TestQA_F<n> proves the finding F-<n> in $TMPDIR/qa/findings.md
// and is EXPECTED TO FAIL until the bug is fixed.

import (
	"bytes"
	"encoding/csv"
	"html"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

func qaEmployee(id, first, last string) payroll.Employee {
	return payroll.Employee{
		ID: id, FirstName: first, LastName: last, CIN: "AB123456", CNSS: "168764721",
		RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 500_000, Period: "2026-10",
	}
}

func qaRequest(t *testing.T, format exporter.Format, employees ...payroll.Employee) exporter.Request {
	t.Helper()
	batch, issues := payroll.CalculateBatch(employees)
	if len(issues) > 0 {
		t.Fatalf("batch issues: %+v", issues)
	}
	return exporter.Request{
		Format:      format,
		Company:     exporter.Company{Name: "Atlas Conseil", AffiliateCNSS: "1234567", RIB: "011780000000000000000150", Participant: "011"},
		Payroll:     batch,
		Period:      "2026-10",
		ExecutionAt: time.Date(2026, 10, 30, 9, 0, 0, 0, time.UTC),
		BatchNumber: 1,
	}
}

func qaRows(t *testing.T, content []byte) [][]string {
	t.Helper()
	reader := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(content, []byte("\xEF\xBB\xBF"))))
	reader.Comma = ';'
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil {
		t.Fatalf("csv: %v", err)
	}
	return rows
}

func qaCents(t *testing.T, value string) int64 {
	t.Helper()
	value = strings.ReplaceAll(value, ",", ".")
	parts := strings.SplitN(value, ".", 2)
	var whole, frac int64
	for _, c := range parts[0] {
		whole = whole*10 + int64(c-'0')
	}
	if len(parts) == 2 {
		for _, c := range (parts[1] + "00")[:2] {
			frac = frac*10 + int64(c-'0')
		}
	}
	return whole*100 + frac
}

// F-6: livre de paie "Salaire de base" subtracts non-taxable gain items twice for
// gross-entry (non-itemized) employees, so the rubric lines no longer add up to Total Brut.
func TestQA_F6_LivreBaseLineDoubleSubtractsExemptGains(t *testing.T) {
	e := qaEmployee("E1", "Amine", "Alaoui")
	e.Items = []payroll.PayItem{{Code: "P1", Label: "Panier", Kind: payroll.ItemGain, AmountCentimes: 30_000, Taxable: false}}
	file, err := exporter.Generate(qaRequest(t, exporter.FormatLivrePaie, e))
	if err != nil {
		t.Fatal(err)
	}
	var parts, total int64
	for _, row := range qaRows(t, file.Content) {
		if len(row) < 3 {
			continue
		}
		switch row[1] {
		case "Salaire de base", "Heures supplémentaires", "Prime d'ancienneté", "Primes et gains imposables", "Indemnités exonérées":
			parts += qaCents(t, row[2])
		case "Total Brut":
			total = qaCents(t, row[2])
		}
	}
	if parts != total {
		t.Fatalf("gain lines sum to %d but Total Brut is %d (base line wrong by %d)", parts, total, total-parts)
	}
}

// F-7: a legitimate zero net (salary fully covered by an advance) blocks the Sage OD,
// livre de paie and CNSS control exports for the whole company.
func TestQA_F7_ZeroNetBlocksAccountingExports(t *testing.T) {
	probe, err := payroll.Calculate(qaEmployee("E2", "Sara", "Bennani"))
	if err != nil {
		t.Fatal(err)
	}
	zero := qaEmployee("E2", "Sara", "Bennani")
	zero.AdvanceCentimes = probe.NetPay
	other := qaEmployee("E3", "Omar", "Fassi")
	other.RIB = "022780000098765432109887"
	for _, format := range []exporter.Format{exporter.FormatSage100, exporter.FormatLivrePaie, exporter.FormatCNSSControl} {
		if _, err := exporter.Generate(qaRequest(t, format, zero, other)); err != nil {
			t.Errorf("%s export rejected because one employee has a zero net: %v", format, err)
		}
	}
}

// F-8: CNSS control file writes last name / first name / CIN without the
// spreadsheet formula guard used by the CSV export.
func TestQA_F8_CNSSControlFormulaInjection(t *testing.T) {
	e := qaEmployee("E4", "@SUM(1+1)", "=HYPERLINK(\"http://x\",\"pwn\")")
	file, err := exporter.Generate(qaRequest(t, exporter.FormatCNSSControl, e))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range qaRows(t, file.Content)[1:] {
		for _, cell := range row {
			if cell != "" && strings.ContainsRune("=+-@", rune(cell[0])) {
				t.Fatalf("formula cell written unescaped: %q", cell)
			}
		}
	}
}

// F-9: Sage 100 ANSI (default) export fails entirely when one employee name
// contains a character outside Windows-1252 (Arabic name, Turkish ğ, …) with net-per-employee lines.
func TestQA_F9_SageANSIFailsOnNonLatinName(t *testing.T) {
	request := qaRequest(t, exporter.FormatSage100, qaEmployee("E5", "محمد", "العلوي"))
	request.Sage = exporter.DefaultSageConfig()
	request.Sage.NetPerEmployee = true
	// Acceptable fixes: transliterate/replace, or reject with an error naming the employee (E5).
	if _, err := exporter.Generate(request); err != nil && !strings.Contains(err.Error(), "E5") {
		t.Fatalf("one Arabic name aborts the whole OD export with an anonymous error: %v", err)
	}
}

// F-10: SIMT500 beneficiary name becomes 35 blanks for names written in Arabic
// (or other non-Latin scripts): the bank file is generated silently without a beneficiary.
func TestQA_F10_SIMTBlankBeneficiaryForNonLatinName(t *testing.T) {
	file, err := exporter.Generate(qaRequest(t, exporter.FormatSIMT500, qaEmployee("E6", "محمد", "العلوي")))
	if err != nil {
		return // rejecting the file with a clear error is acceptable
	}
	lines := strings.Split(string(file.Content), "\r\n")
	detail := lines[1]
	// name block: after 2+3+3+3+3+3+26+4+16+37+2+34+1 = 137 chars + 35 company name
	name := detail[172 : 172+35]
	if strings.TrimSpace(name) == "" {
		t.Fatalf("beneficiary name is blank in SIMT detail line: %q", name)
	}
}

// F-28: Sage 100 OD writes the site (Section column) raw; SiteID is free text on the
// employee master, so "=HYPERLINK(...)" reaches the spreadsheet unescaped.
func TestQA_F28_SageSectionFormulaInjection(t *testing.T) {
	e := qaEmployee("E7", "Amine", "Alaoui")
	e.SiteID = "=HYPERLINK(\"http://x\")"
	request := qaRequest(t, exporter.FormatSage100, e)
	request.Sage = exporter.DefaultSageConfig()
	request.Sage.UTF8 = true
	file, err := exporter.Generate(request)
	if err != nil {
		return // rejecting an unsafe site id is acceptable
	}
	for _, row := range qaRows(t, file.Content) {
		for _, cell := range row {
			if cell != "" && strings.ContainsRune("=+-@", rune(cell[0])) {
				t.Fatalf("unescaped formula cell in Sage OD: %q", cell)
			}
		}
	}
}

// Large-data consistency (skipped with -short): 5 000 demo employees, every format must
// carry the batch totals exactly and stay fast.
func TestQA_LargeBatchExportTotals(t *testing.T) {
	if testing.Short() {
		t.Skip("heavy")
	}
	request := demoRequest(t, exporter.FormatCSV, 5000)
	batch := request.Payroll
	for _, format := range []exporter.Format{exporter.FormatSIMT500, exporter.FormatCSV, exporter.FormatISO20022, exporter.FormatCNSSControl, exporter.FormatSage100, exporter.FormatLivrePaie} {
		request.Format = format
		request.Sage = exporter.DefaultSageConfig()
		started := time.Now()
		file, err := exporter.Generate(request)
		if err != nil {
			t.Errorf("%s: %v", format, err)
			continue
		}
		if elapsed := time.Since(started); elapsed > 2*time.Second {
			t.Errorf("%s took %s for 5000 employees", format, elapsed)
		}
		switch format {
		case exporter.FormatSage100:
			if file.TotalCentimes != batch.EmployerCostCentimes {
				t.Errorf("Sage debit total %d != batch employer cost %d", file.TotalCentimes, batch.EmployerCostCentimes)
			}
		case exporter.FormatCNSSControl, exporter.FormatLivrePaie:
			if file.TotalCentimes != batch.GrossTotalCentimes {
				t.Errorf("%s total %d != gross %d", format, file.TotalCentimes, batch.GrossTotalCentimes)
			}
		default:
			if file.TotalCentimes != batch.NetTotalCentimes || file.RecordCount != len(batch.Rows) {
				t.Errorf("%s total %d/%d rows vs batch %d/%d", format, file.TotalCentimes, file.RecordCount, batch.NetTotalCentimes, len(batch.Rows))
			}
		}
	}
	// Livre: the "Total" column of Net à payer must equal the batch net.
	request.Format = exporter.FormatLivrePaie
	file, _ := exporter.Generate(request)
	for _, row := range qaRows(t, file.Content) {
		if len(row) > 2 && row[1] == "Net à payer" && qaCents(t, row[len(row)-1]) != batch.NetTotalCentimes {
			t.Errorf("livre Net à payer total %s != batch %d", row[len(row)-1], batch.NetTotalCentimes)
		}
	}
}

// F-35: pain.001.001.03 limits Nm to Max70Text; the company name is written untruncated in
// InitgPty/Nm and Dbtr/Nm (the creditor name is truncated) → the bank rejects the file.
// Also the CNSS control file writes the payroll day count unclamped (30) while the BDS clamps to 26.
func TestQA_F35_ISOCompanyNameAndControlDays(t *testing.T) {
	request := qaRequest(t, exporter.FormatISO20022, qaEmployee("E8", "Amine", "Alaoui"))
	request.Company.Name = "SOCIETE MAROCAINE DE GESTION HOTELIERE ET TOURISTIQUE DE L'ATLAS ET DU SUD SARL AU"
	file, err := exporter.Generate(request)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(file.Content), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "<Nm>") {
			name := html.UnescapeString(strings.TrimSuffix(strings.TrimPrefix(line, "<Nm>"), "</Nm>"))
			if len([]rune(name)) > 70 {
				t.Errorf("Nm longer than Max70Text (%d chars): %s", len([]rune(name)), name)
			}
		}
	}
	e := qaEmployee("E9", "Sara", "Bennani")
	e.DaysWorked = 30
	control, err := exporter.Generate(qaRequest(t, exporter.FormatCNSSControl, e))
	if err != nil {
		t.Fatal(err)
	}
	if rows := qaRows(t, control.Content); rows[1][6] != "26" {
		t.Errorf("CNSS control JOURS = %s, BDS declares 26", rows[1][6])
	}
}
