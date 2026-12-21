package exporter_test

import (
	"archive/zip"
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// missingDataBatch is a pay month where one employee has no matricule CNSS, no
// RIB (paid by transfer) and one cannot be calculated at all (no first name,
// brut à zéro).
func missingDataBatch(t *testing.T) (payroll.BatchResult, []exporter.Warning) {
	t.Helper()
	complete := qaEmployee("E1", "Amine", "Alaoui")
	incomplete := qaEmployee("E2", "Sara", "Bennani")
	incomplete.CNSS, incomplete.RIB = "", ""
	broken := qaEmployee("E3", "", "Fassi")
	broken.GrossCentimes = 0
	return exporter.BuildBatch([]payroll.Employee{complete, incomplete, broken})
}

func hasWarning(warnings []exporter.Warning, employeeID, field, action string) bool {
	for _, warning := range warnings {
		if warning.EmployeeID == employeeID && warning.Field == field && warning.Action == action {
			return true
		}
	}
	return false
}

func TestBuildBatchLeavesOutOnlyTheBrokenEmployee(t *testing.T) {
	t.Parallel()
	batch, warnings := missingDataBatch(t)
	if len(batch.Rows) != 2 {
		t.Fatalf("rows = %d, want the 2 calculable employees", len(batch.Rows))
	}
	var net int64
	for _, row := range batch.Rows {
		net += row.NetPay
	}
	if net != batch.NetTotalCentimes {
		t.Fatalf("net total %d != rows %d", batch.NetTotalCentimes, net)
	}
	if !hasWarning(warnings, "E3", "firstName", exporter.ActionExcluded) || !hasWarning(warnings, "E3", "grossCentimes", exporter.ActionExcluded) {
		t.Fatalf("warnings = %+v", warnings)
	}
	if warnings[0].Employee != "Fassi" {
		t.Fatalf("warning does not name the employee: %+v", warnings[0])
	}

	dup := qaEmployee("E1", "Autre", "Personne")
	dup.RIB = "022780000098765432109887"
	batch, warnings = exporter.BuildBatch([]payroll.Employee{qaEmployee("E1", "Amine", "Alaoui"), dup})
	if len(batch.Rows) != 1 || !hasWarning(warnings, "E1", "id", exporter.ActionExcluded) {
		t.Fatalf("duplicate matricule: rows=%d warnings=%+v", len(batch.Rows), warnings)
	}
}

// Every format still writes a file when an employee misses data, and says what
// it did.
func TestEveryFormatExportsDespiteMissingEmployeeData(t *testing.T) {
	t.Parallel()
	for _, format := range []exporter.Format{
		exporter.FormatSage100, exporter.FormatCSV, exporter.FormatCNSSControl, exporter.FormatLivrePaie,
		exporter.FormatSIMT500, exporter.FormatISO20022,
	} {
		batch, _ := missingDataBatch(t)
		request := qaRequest(t, format, qaEmployee("X", "x", "x"))
		request.Payroll = batch
		request.Sage = exporter.DefaultSageConfig()
		file, err := exporter.Generate(request)
		if err != nil {
			t.Fatalf("%s: export refused: %v", format, err)
		}
		if len(file.Content) == 0 || file.RecordCount == 0 {
			t.Fatalf("%s: empty file", format)
		}
		if file.Warnings == nil {
			t.Fatalf("%s: warnings must be a list, never null", format)
		}
		switch format {
		case exporter.FormatSIMT500, exporter.FormatISO20022:
			if file.RecordCount != 1 || !hasWarning(file.Warnings, "E2", "rib", exporter.ActionExcluded) {
				t.Errorf("%s: records=%d warnings=%+v", format, file.RecordCount, file.Warnings)
			}
		case exporter.FormatCSV:
			rows := qaRows(t, file.Content)
			if len(rows) != 3 || rows[2][2] != "" || !hasWarning(file.Warnings, "E2", "rib", exporter.ActionBlank) {
				t.Errorf("csv: rows=%v warnings=%+v", rows, file.Warnings)
			}
		case exporter.FormatCNSSControl:
			if !hasWarning(file.Warnings, "E2", "cnss", exporter.ActionBlank) {
				t.Errorf("cnss-control: warnings=%+v", file.Warnings)
			}
		}
	}
}

// Sage: accounts left blank fall back to the CGNC defaults (warned), and an
// employee with a negative net is posted (warned, kept) with the amount owed
// as a debit of the advances account, while the OD stays balanced.
func TestSageWarnsOnDefaultAccountsAndPostsNegativeNet(t *testing.T) {
	t.Parallel()
	other := qaEmployee("E9", "Omar", "Fassi")
	other.RIB = "022780000098765432109887"
	batch, warnings := exporter.BuildBatch([]payroll.Employee{qaEmployee("E1", "Amine", "Alaoui"), other})
	if len(warnings) != 0 || len(batch.Rows) != 2 {
		t.Fatalf("setup: rows=%d warnings=%+v", len(batch.Rows), warnings)
	}
	// A negative net (an advance larger than the net, from an older calculation).
	batch.NetTotalCentimes -= batch.Rows[1].NetPay + 10_000
	batch.Rows[1].NetPay = -10_000
	request := qaRequest(t, exporter.FormatSage100, qaEmployee("X", "x", "x"))
	request.Payroll = batch
	request.Sage = exporter.DefaultSageConfig()
	request.Sage.Gross.Account = "" // mapping missing in the settings
	file, err := exporter.Generate(request)
	if err != nil {
		t.Fatalf("Sage export refused: %v", err)
	}
	if !hasWarning(file.Warnings, "E9", "netPay", exporter.ActionKept) {
		t.Fatalf("negative net not reported: %+v", file.Warnings)
	}
	owed := false
	defaulted := false
	for _, warning := range file.Warnings {
		defaulted = defaulted || (warning.Action == exporter.ActionDefault && strings.Contains(warning.Message, "61710000"))
	}
	if !defaulted {
		t.Fatalf("default account not reported: %+v", file.Warnings)
	}
	var debit, credit int64
	for _, row := range qaRows(t, file.Content) {
		if len(row) < 11 {
			continue
		}
		if row[9] != "" {
			debit += qaCents(t, row[9])
		}
		if row[10] != "" {
			credit += qaCents(t, row[10])
		}
		if strings.Contains(row[6], "Fassi") {
			t.Fatalf("negative-net employee on its own net line: %v", row)
		}
		owed = owed || (row[3] == "34310000" && row[7] == "D" && row[9] == "100,00")
	}
	if !owed {
		t.Fatalf("100,00 owed by E9 not debited on 34310000:\n%s", file.Content)
	}
	if debit == 0 || debit != credit {
		t.Fatalf("OD unbalanced: debit=%d credit=%d", debit, credit)
	}
}

// The bulk SIMT export leaves out a row with a bad RIB instead of aborting the
// stream, and every file in the ZIP stays well-formed.
func TestStreamSIMTSkipsInvalidRows(t *testing.T) {
	t.Parallel()
	rows := validRequest(exporter.FormatSIMT500).Payroll.Rows
	rows[0].Employee.RIB = "1234"
	walk := func(_ context.Context, yield func(payroll.Result) error) error {
		for _, row := range rows {
			if err := yield(row); err != nil {
				return err
			}
		}
		return nil
	}
	var output bytes.Buffer
	result, err := exporter.Stream(context.Background(), streamRequest(exporter.FormatSIMT500), walk, &output)
	if err != nil {
		t.Fatalf("Stream() error = %v", err)
	}
	if result.RecordCount != 1 || result.SkippedCount != 1 || !hasWarning(result.Warnings, "EMP-001", "rib", exporter.ActionExcluded) {
		t.Fatalf("result = %+v", result)
	}
	archive, err := zip.NewReader(bytes.NewReader(output.Bytes()), int64(output.Len()))
	if err != nil || len(archive.File) != 1 {
		t.Fatalf("zip: %v", err)
	}
	reader, _ := archive.File[0].Open()
	var content bytes.Buffer
	_, _ = content.ReadFrom(reader)
	for _, line := range strings.Split(strings.TrimSuffix(content.String(), "\r\n"), "\r\n") {
		if len(line) != 500 {
			t.Fatalf("SIMT line of %d characters", len(line))
		}
	}
}

// A pay month whose year has no confirmed rules file is exported (warn, never
// block) and the export feedback says which rules were applied, once, first.
func TestBuildBatchCarriesRulesWarning(t *testing.T) {
	old := qaEmployee("E1", "Amine", "Alaoui")
	old.Period = "2019-11" // before the first rules file
	other := qaEmployee("E2", "Sara", "Bennani")
	other.Period = "2019-11"
	batch, warnings := exporter.BuildBatch([]payroll.Employee{old, other})
	if len(batch.Rows) != 2 || len(batch.RulesWarnings) != 1 || len(batch.RulesIDs) != 1 {
		t.Fatalf("batch rows %d, rules %v %v", len(batch.Rows), batch.RulesIDs, batch.RulesWarnings)
	}
	want := payroll.RulesWarning(2019, batch.RulesIDs[0])
	rules := 0
	for _, warning := range warnings {
		if warning.Action == exporter.ActionRules {
			rules++
			if warning.Message != want || warning.EmployeeID != "" {
				t.Fatalf("rules warning %+v, want %q", warning, want)
			}
		}
	}
	if rules != 1 || warnings[0].Action != exporter.ActionRules {
		t.Fatalf("%d rules warnings, first %+v", rules, warnings[0])
	}
	if got := exporter.RulesWarningsFor("2019-11"); len(got) != 1 || got[0].Message != want {
		t.Fatalf("period warning %+v", got)
	}

	confirmed := qaEmployee("E3", "Nadia", "Idrissi")
	confirmed.Period = "2026-12"
	batch, warnings = exporter.BuildBatch([]payroll.Employee{confirmed})
	for _, warning := range warnings {
		if warning.Action == exporter.ActionRules {
			t.Fatalf("confirmed year flagged: %+v", warning)
		}
	}
	if len(batch.RulesWarnings) != 0 || len(exporter.RulesWarningsFor("2026-12")) != 0 || len(exporter.RulesWarningsFor("")) != 0 {
		t.Fatalf("confirmed year: %v", batch.RulesWarnings)
	}
}

// Several sites of one unconfirmed-year period: the rules warning once.
func TestAppendNewWarningsSkipsRepeats(t *testing.T) {
	rules := exporter.RulesWarningsFor("2019-11")
	if len(rules) != 1 {
		t.Fatalf("rules warning %v", rules)
	}
	kept := exporter.Warning{EmployeeID: "E1", Field: "rib", Message: "ce RIB est aussi celui de E2", Action: exporter.ActionKept}
	list := exporter.AppendNewWarnings(nil, rules...)
	list = exporter.AppendNewWarnings(list, append(rules, kept)...)
	list = exporter.AppendNewWarnings(list, rules...)
	if len(list) != 2 || list[0] != rules[0] || list[1] != kept {
		t.Fatalf("warnings %+v", list)
	}
}
