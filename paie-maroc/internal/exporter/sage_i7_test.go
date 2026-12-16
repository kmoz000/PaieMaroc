package exporter_test

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

func TestGenerateSage100BalancedCGNC(t *testing.T) {
	t.Parallel()

	employees := []payroll.Employee{
		{
			ID: "EMP-01", FirstName: "Majda", LastName: "Mrhaimimi", CIN: "AB123456",
			CNSS: "168764720", RIB: "011780000012345678901296", DaysWorked: 26,
			Dependants: 1, GrossCentimes: 1_000_000, ExemptCentimes: 50_000,
			AdvanceCentimes: 100_000, CIMRRateBP: 300, SiteID: "ODYSSEE-PARK",
		},
		{
			ID: "EMP-02", FirstName: "Said", LastName: "Zarah", CIN: "BK654321",
			CNSS: "123456784", RIB: "022780000098765432109887", DaysWorked: 26,
			Dependants: 0, GrossCentimes: 600_000, SiteID: "DEEP-CURL",
		},
	}
	batch, issues := payroll.CalculateBatch(employees)
	if len(issues) != 0 {
		t.Fatalf("CalculateBatch() issues = %+v", issues)
	}

	file, err := exporter.Generate(exporter.Request{
		Format:      exporter.FormatSage100,
		Company:     exporter.Company{Name: "RSC_MAROC", AffiliateCNSS: "6389401", RIB: "011780000000000000000150", Participant: "011"},
		Payroll:     batch,
		Period:      "2026-11",
		ExecutionAt: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
		BatchNumber: 1,
	})
	if err != nil {
		t.Fatalf("Generate(sage100) error = %v", err)
	}
	if !strings.HasPrefix(file.Name, "SAGE100_I7_PAIE_202611") {
		t.Fatalf("unexpected filename: %s", file.Name)
	}
	rows := readSageRows(t, file.Content)
	if len(rows) < 10 {
		t.Fatalf("expected >=10 rows, got %d", len(rows))
	}
	var debit, credit int64
	for _, row := range rows {
		if len(row) != 11 {
			t.Fatalf("row has %d columns: %v", len(row), row)
		}
		if row[0] != "OD" || row[1] != "301126" || row[2] != "PAIE202611" {
			t.Fatalf("journal/date/piece = %v (date must be period end JJMMAA)", row[:3])
		}
		if n := utf8.RuneCountInString(row[6]); n > 35 {
			t.Fatalf("libellé %q is %d chars, Sage limit is 35", row[6], n)
		}
		debit += parseSageAmount(t, row[9])
		credit += parseSageAmount(t, row[10])
	}
	if debit != credit || debit <= 0 {
		t.Fatalf("unbalanced Sage 100 entry: debit=%d credit=%d", debit, credit)
	}
	if bytes.HasPrefix(file.Content, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("ANSI export must not start with a UTF-8 BOM")
	}
	if !bytes.Contains(file.Content, []byte{0xE0}) { // "à" in Windows-1252
		t.Fatal("expected Windows-1252 encoded accents")
	}
}

func TestSage100ConfigurableAccountsAndNetPerEmployee(t *testing.T) {
	t.Parallel()
	employees := []payroll.Employee{{
		ID: "00002", FirstName: "Said", LastName: "Zarah", CIN: "BK654321",
		CNSS: "123456784", RIB: "022780000098765432109887", DaysWorked: 26,
		GrossCentimes: 600_000, Period: "2026-10",
		MutuelleEmployeeCentimes: 5_000,
		Items:                    []payroll.PayItem{{Label: "Prêt", Kind: payroll.ItemDeduction, AmountCentimes: 10_000}},
	}}
	batch, issues := payroll.CalculateBatch(employees)
	if len(issues) != 0 {
		t.Fatalf("issues = %+v", issues)
	}
	config := exporter.DefaultSageConfig()
	config.AccountLength = 8
	config.NetPerEmployee = true
	config.IncludeHeader = true
	config.CNSS.Tiers = "CNSS"
	file, err := exporter.Generate(exporter.Request{
		Format: exporter.FormatSage100, Payroll: batch, Period: "2026-10",
		Company:     exporter.Company{Name: "RSC_MAROC", AffiliateCNSS: "6389401", RIB: "011780000000000000000150", Participant: "011"},
		ExecutionAt: time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC), Sage: config,
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	rows := readSageRows(t, file.Content)
	if rows[0][0] != "Journal" {
		t.Fatalf("missing header: %v", rows[0])
	}
	found := map[string][]string{}
	for _, row := range rows[1:] {
		found[row[3]] = row
	}
	if found["61710000"] == nil || found["44410000"][4] != "CNSS" {
		t.Fatalf("accounts not padded / tiers missing: %v", found)
	}
	if net := found["44320000"]; net == nil || net[4] != "00002" {
		t.Fatalf("net per employee line missing: %v", net)
	}
	if found["44480000"] == nil || found["44870000"] == nil {
		t.Fatalf("mutuelle / other deduction lines missing: %v", found)
	}
}

func readSageRows(t *testing.T, content []byte) [][]string {
	t.Helper()
	decoded, err := charmap.Windows1252.NewDecoder().Bytes(content)
	if err != nil {
		t.Fatal(err)
	}
	r := csv.NewReader(bytes.NewReader(decoded))
	r.Comma = ';'
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatalf("csv.ReadAll() error = %v", err)
	}
	return rows
}

func parseSageAmount(t *testing.T, value string) int64 {
	t.Helper()
	if value == "" {
		return 0
	}
	f, err := strconv.ParseFloat(strings.Replace(value, ",", ".", 1), 64)
	if err != nil {
		t.Fatalf("amount %q: %v", value, err)
	}
	return int64(f*100 + 0.5)
}

// A batch with rows but only zero amounts must fail loudly, not return a silent
// empty OD — what "the Sage export responds with nothing" looked like.
func TestSage100EmptyODIsAnError(t *testing.T) {
	t.Parallel()
	// Cash so validateRequest's transfer-RIB check doesn't fire first; the point
	// is the empty OD (all amounts zero), not a missing RIB.
	zero := payroll.Result{Employee: payroll.Employee{ID: "EMP-0", FirstName: "A", LastName: "B", SiteID: "SIEGE", PaymentMethod: "Espèces"}}
	_, err := exporter.Generate(exporter.Request{
		Format:      exporter.FormatSage100,
		Company:     exporter.Company{Name: "RSC", AffiliateCNSS: "6389401", RIB: "011780000000000000000150", Participant: "011"},
		Payroll:     payroll.BatchResult{Rows: []payroll.Result{zero}},
		Period:      "2026-11",
		ExecutionAt: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
		BatchNumber: 1,
	})
	if err == nil || !strings.Contains(err.Error(), "aucune écriture Sage") {
		t.Fatalf("empty Sage OD must error, got %v", err)
	}
}
