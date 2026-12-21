package exporter_test

import (
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/sagecheck"
)

func sageRequest(batch payroll.BatchResult, config exporter.SageConfig) exporter.Request {
	return exporter.Request{
		Format:      exporter.FormatSage100,
		Company:     exporter.Company{Name: "RSC", AffiliateCNSS: "6389401", RIB: "011780000000000000000150", Participant: "011"},
		Payroll:     batch,
		Period:      "2026-11",
		ExecutionAt: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
		BatchNumber: 1,
		Sage:        config,
	}
}

func sageCheck(t *testing.T, file exporter.File, config exporter.SageConfig) sagecheck.Report {
	t.Helper()
	accounts := map[string]bool{}
	for _, line := range exporter.SageChart(config) {
		accounts[line.Account] = true
	}
	return sagecheck.Check(file.Content, sagecheck.Options{
		Period: "2026-11", Journal: "OD", Accounts: accounts, DecimalComma: true, HasHeader: config.IncludeHeader,
	})
}

// Every montant à zéro: a valid file with no écriture (header only when it is
// enabled) and a warning, never an error.
func TestSage100ZeroAmountsWritesEmptyFileWithWarning(t *testing.T) {
	t.Parallel()
	zero := payroll.Result{Employee: payroll.Employee{ID: "EMP-0", FirstName: "A", LastName: "B", SiteID: "SIEGE", PaymentMethod: "Espèces"}}
	for _, header := range []bool{false, true} {
		config := exporter.DefaultSageConfig()
		config.IncludeHeader = header
		file, err := exporter.Generate(sageRequest(payroll.BatchResult{Rows: []payroll.Result{zero}}, config))
		if err != nil {
			t.Fatalf("header=%v: zero OD must not fail: %v", header, err)
		}
		if file.RecordCount != 0 || file.TotalCentimes != 0 {
			t.Fatalf("header=%v: file = %+v", header, file)
		}
		lines := strings.Split(strings.TrimSuffix(string(file.Content), "\r\n"), "\r\n")
		if header && (len(lines) != 1 || !strings.HasPrefix(lines[0], "Journal;Date;")) {
			t.Fatalf("header only expected, got %q", file.Content)
		}
		if !header && len(file.Content) != 0 {
			t.Fatalf("empty file expected, got %q", file.Content)
		}
		if len(file.Warnings) != 1 || !strings.Contains(file.Warnings[0].Message, "aucun montant pour cette période") {
			t.Fatalf("header=%v: warnings = %+v", header, file.Warnings)
		}
	}
}

// An OD that does not balance posts the difference on the compte d'attente
// (default 4710, configurable) so that each section balances, with a warning
// giving the amount; AMO goes to 4441 with the CNSS by default.
func TestSage100UnbalancedODUsesSuspenseAccount(t *testing.T) {
	t.Parallel()
	batch, issues := payroll.CalculateBatch([]payroll.Employee{{
		ID: "00001", FirstName: "Amine", LastName: "Alaoui", CIN: "AB123456", CNSS: "168764720",
		RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000, Period: "2026-11", SiteID: "SIEGE",
	}})
	if len(issues) != 0 {
		t.Fatalf("issues = %+v", issues)
	}
	balanced, err := exporter.Generate(sageRequest(batch, exporter.DefaultSageConfig()))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(balanced.Content), "44450000") || strings.Contains(string(balanced.Content), "47100000") {
		t.Fatalf("balanced OD with the defaults: AMO on 4441, no suspense line:\n%s", balanced.Content)
	}
	if !strings.Contains(string(balanced.Content), ";44410000;;SIEGE;AMO ") {
		t.Fatalf("AMO not on 44410000:\n%s", balanced.Content)
	}

	// A net 1,23 MAD short of the charges (rounding bug, hand-edited row…).
	batch.Rows[0].NetPay -= 123
	batch.NetTotalCentimes -= 123
	for _, test := range []struct {
		suspense, want string
	}{{"", "47100000"}, {"4718", "47180000"}} {
		config := exporter.DefaultSageConfig()
		config.Suspense = exporter.SageAccount{Account: test.suspense}
		file, err := exporter.Generate(sageRequest(batch, config))
		if err != nil {
			t.Fatalf("unbalanced OD must not fail: %v", err)
		}
		if report := sageCheck(t, file, config); !report.OK() {
			t.Fatalf("file rejected by the reader: %v\n%s", report.Errors, file.Content)
		}
		if !strings.Contains(string(file.Content), "OD;301126;PAIE202611;"+test.want+";;SIEGE;Écart paie 11/26 SIEGE;C;1,23;;1,23") &&
			!strings.Contains(string(file.Content), test.want+";;SIEGE;\xc9cart paie 11/26 SIEGE;C;1,23;;1,23") {
			t.Fatalf("suspense line missing on %s:\n%s", test.want, file.Content)
		}
		found := false
		for _, warning := range file.Warnings {
			if strings.Contains(warning.Message, "1,23 MAD") && strings.Contains(warning.Action, test.want) {
				found = true
			}
		}
		if !found {
			t.Fatalf("warnings = %+v", file.Warnings)
		}
	}
}

// What the app sends when no employee of the month can be calculated (brut à
// zéro excluded by BuildBatch): the Sage OD is still a valid empty file.
func TestSage100NoCalculableEmployeeStillWritesFile(t *testing.T) {
	t.Parallel()
	batch, warnings := exporter.BuildBatch([]payroll.Employee{{ID: "EMP-0", FirstName: "A", LastName: "B", CIN: "AB123456", DaysWorked: 0, GrossCentimes: 0, Period: "2026-11"}})
	if len(batch.Rows) != 0 || len(warnings) == 0 {
		t.Fatalf("batch = %+v, warnings = %+v", batch, warnings)
	}
	file, err := exporter.Generate(sageRequest(batch, exporter.DefaultSageConfig()))
	if err != nil || file.RecordCount != 0 || len(file.Content) != 0 {
		t.Fatalf("Generate() = %+v, %v", file, err)
	}
	if len(file.Warnings) != 1 || !strings.Contains(file.Warnings[0].Message, "aucun montant pour cette période") {
		t.Fatalf("warnings = %+v", file.Warnings)
	}
}
