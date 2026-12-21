package exporter_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// hostileRow builds a payroll row by hand (amounts the engine would never
// produce: negative nets, charges below the gross, rows that do not balance).
func hostileRow(id, last, site, center string, gross, net, employerCost int64) payroll.Result {
	return payroll.Result{
		Employee: payroll.Employee{ID: id, FirstName: "", LastName: last, SiteID: site, CostCenter: center,
			GrossCentimes: gross, PaymentMethod: "Virement", Period: "2026-11"},
		NetPay: net, EmployerCost: employerCost,
		EmployeeCNSS: gross / 20, EmployerCNSS: gross / 10, EmployeeAMO: gross / 50, EmployerAMO: gross / 25,
		IncomeTax: gross / 10,
	}
}

// Multi-site OD with hostile rows: negative nets, an Arabic-only name posted
// per employee in ANSI, a site whose charges are below zero, and sections that
// do not balance by different amounts. Every section must balance (read back
// by sagecheck, section by section), every gap is on the suspense account
// with one warning per section, and no Montant is negative or empty.
func TestSage100HostileMultiSiteBalancesEverySection(t *testing.T) {
	t.Parallel()
	rows := []payroll.Result{
		// SIEGE: balanced by construction (net = gross - employee share - IR).
		hostileRow("E1", "ALAOUI", "SIEGE", "", 1_000_000, 1_000_000-50_000-20_000-100_000, 1_000_000+100_000+40_000),
		// AGADIR: a negative net (advance larger than the pay) and an Arabic-only name: posted, the amount owed on 3431.
		hostileRow("E2", "سعيد", "AGADIR", "", 100_000, -250_000, 100_000+10_000+4_000),
		// TANGER: charges below the gross (negative employer side), net off by 0,01.
		hostileRow("E3", "TAZI", "TANGER", "", 500_000, 500_000-25_000-10_000-50_000+1, 400_000),
		// A row without site: goes to SIEGE (merged, still balanced per section).
		hostileRow("E4", "IDRISSI", "", "", 200_000, 1, 200_000),
		// Arabic-only name posted per employee in ANSI: the matricule replaces it.
		hostileRow("E5", "سعيد", "TANGER", "", 300_000, 300_000-15_000-6_000-30_000, 300_000+30_000+12_000),
	}
	batch := payroll.BatchResult{Rows: rows}
	for _, row := range rows {
		batch.NetTotalCentimes += row.NetPay
		batch.GrossTotalCentimes += row.Employee.GrossCentimes
	}
	for _, perEmployee := range []bool{false, true} {
		config := exporter.DefaultSageConfig()
		config.NetPerEmployee = perEmployee
		file, err := exporter.Generate(sageRequest(batch, config))
		if err != nil {
			t.Fatalf("perEmployee=%v: hostile OD must not fail: %v", perEmployee, err)
		}
		report := sageCheck(t, file, config)
		if !report.OK() {
			t.Fatalf("perEmployee=%v: rejected: %v\n%s", perEmployee, report.Errors, file.Content)
		}
		if report.Total.Debit != report.Total.Credit || report.Total.Debit != file.TotalCentimes {
			t.Fatalf("perEmployee=%v: total %+v, file %d", perEmployee, report.Total, file.TotalCentimes)
		}
		for section, totals := range report.Sections {
			if totals.Debit != totals.Credit {
				t.Fatalf("perEmployee=%v: section %s unbalanced %+v", perEmployee, section, totals)
			}
		}
		for _, line := range report.Lines {
			if line.Amount <= 0 {
				t.Fatalf("perEmployee=%v: line %d amount %d", perEmployee, line.Number, line.Amount)
			}
		}
		suspense := 0
		for _, warning := range file.Warnings {
			if warning.Field == "compte d'attente" {
				suspense++
			}
		}
		lines := 0
		for _, line := range report.Lines {
			if line.Account == "47100000" {
				lines++
			}
		}
		if suspense != lines || suspense == 0 {
			t.Fatalf("perEmployee=%v: %d suspense warnings for %d suspense lines: %+v", perEmployee, suspense, lines, file.Warnings)
		}
		if perEmployee && !strings.Contains(string(file.Content), ";E5;TANGER;Net 11/26 E5;C;2490,00;;2490,00") {
			t.Fatalf("Arabic-only name not posted under its matricule:\n%s", file.Content)
		}
		// The negative net (E2, Arabic-only name) is posted: gross and charges
		// as usual, the 2 500,00 owed as a debit of the advances account 3431
		// (per employee under its matricule), never on the net account; a
		// warning names it and says the row was kept.
		owed := ";34310000;;AGADIR;D" + "\xfb salari\xe9s 11/26 AGADIR;D;2500,00;2500,00;"
		if perEmployee {
			owed = ";34310000;E2;AGADIR;D\xfb 11/26 E2;D;2500,00;2500,00;"
		}
		if !strings.Contains(string(file.Content), owed) || !strings.Contains(string(file.Content), ";61710000;;AGADIR;Salaires bruts 11/26 AGADIR;D;1000,00;") {
			t.Fatalf("perEmployee=%v: negative net not posted as owed on 3431:\n%s", perEmployee, file.Content)
		}
		if strings.Contains(string(file.Content), ";44320000;E2;") {
			t.Fatalf("perEmployee=%v: negative net on the net account:\n%s", perEmployee, file.Content)
		}
		kept := false
		for _, warning := range file.Warnings {
			if warning.EmployeeID == "E2" && warning.Field == "netPay" && warning.Action == exporter.ActionKept {
				kept = true
			}
		}
		if !kept {
			t.Fatalf("perEmployee=%v: no kept warning for E2: %+v", perEmployee, file.Warnings)
		}
	}
}

// Every employee invalid, or one valid among 200 invalid: the OD of the one
// valid employee balances, the 200 others are warnings (bounded list).
func TestSage100OneValidAmong200Invalid(t *testing.T) {
	t.Parallel()
	employees := make([]payroll.Employee, 0, 201)
	for i := range 200 {
		employees = append(employees, payroll.Employee{ID: fmt.Sprintf("BAD-%03d", i), FirstName: "X", LastName: "Y",
			CIN: "AB123456", DaysWorked: 26, GrossCentimes: -int64(i + 1), Period: "2026-11", SiteID: "SIEGE"})
	}
	for _, withValid := range []bool{false, true} {
		list := employees
		if withValid {
			list = append(append([]payroll.Employee{}, employees[:100]...), payroll.Employee{ID: "OK-1", FirstName: "Amine", LastName: "Alaoui",
				CIN: "AB123456", CNSS: "168764720", DaysWorked: 26, GrossCentimes: 800_000, Period: "2026-11", SiteID: "SIEGE"})
			list = append(list, employees[100:]...)
		}
		batch, warnings := exporter.BuildBatch(list)
		if len(warnings) < 200 {
			t.Fatalf("withValid=%v: %d warnings for 200 invalid employees", withValid, len(warnings))
		}
		file, err := exporter.Generate(sageRequest(batch, exporter.DefaultSageConfig()))
		if err != nil {
			t.Fatalf("withValid=%v: %v", withValid, err)
		}
		report := sageCheck(t, file, exporter.DefaultSageConfig())
		if withValid {
			if !report.OK() || file.RecordCount == 0 || report.Total.Debit != report.Total.Credit {
				t.Fatalf("one valid: report %v, file %+v", report.Errors, file.RecordCount)
			}
			for _, warning := range file.Warnings {
				if warning.Field == "compte d'attente" {
					t.Fatalf("the valid employee's OD must balance without suspense: %+v", warning)
				}
			}
		} else if len(file.Content) != 0 || file.RecordCount != 0 {
			t.Fatalf("all invalid: file %q", file.Content)
		}
	}
}

// A 6-digit chart (AccountLength 6, or 0 with 6-digit accounts typed): the
// suspense account and every other default left blank, or still at its
// 8-digit value as loaded from older settings, are written at 6 digits.
func TestSage100DefaultsFollowTheChartLength(t *testing.T) {
	t.Parallel()
	batch, issues := payroll.CalculateBatch([]payroll.Employee{{ID: "E1", FirstName: "Amine", LastName: "Alaoui", CIN: "AB123456",
		CNSS: "168764720", DaysWorked: 26, GrossCentimes: 800_000, Period: "2026-11", SiteID: "SIEGE"}})
	if len(issues) != 0 {
		t.Fatal(issues)
	}
	batch.Rows[0].NetPay -= 123 // unbalanced: a suspense line
	batch.NetTotalCentimes -= 123
	for _, test := range []struct {
		name     string
		length   int
		gross    string
		suspense string // as stored: "" blank, or the 8-digit value preloaded for an absent key
		want     []string
	}{
		{"length 6, blanks", 6, "", "", []string{";617100;", ";617400;", ";444100;", ";443200;", ";445250;", ";471000;"}},
		{"length 6, preloaded 8-digit suspense", 6, "617100", "47100000", []string{";617100;", ";471000;"}},
		{"length 0, 6-digit accounts typed", 0, "617100", "47100000", []string{";617100;", ";617400;", ";471000;"}},
		{"length 8", 8, "", "", []string{";61710000;", ";47100000;"}},
		{"length 6, custom suspense kept", 6, "", "4718", []string{";471800;"}},
	} {
		config := exporter.DefaultSageConfig()
		config.AccountLength = test.length
		config.Gross = exporter.SageAccount{Account: test.gross}
		config.Suspense = exporter.SageAccount{Account: test.suspense}
		if test.length != 8 {
			// Older settings: the other accounts blank or at their 8-digit default.
			config.EmployerSocial = exporter.SageAccount{}
			config.CNSS = exporter.SageAccount{}
			config.AMO = exporter.SageAccount{Account: exporter.LegacyAMOAccount}
		}
		file, err := exporter.Generate(sageRequest(batch, config))
		if err != nil {
			t.Fatalf("%s: %v", test.name, err)
		}
		if report := sageCheck(t, file, config); !report.OK() {
			t.Fatalf("%s: rejected %v\n%s", test.name, report.Errors, file.Content)
		}
		for _, want := range test.want {
			if !strings.Contains(string(file.Content), want) {
				t.Fatalf("%s: missing %s\n%s", test.name, want, file.Content)
			}
		}
		if test.length != 8 {
			for _, line := range strings.Split(string(file.Content), "\r\n") {
				if fields := strings.Split(line, ";"); len(fields) > 3 && len(fields[3]) != 6 {
					t.Fatalf("%s: account %q not at 6 digits\n%s", test.name, fields[3], file.Content)
				}
			}
		}
	}
}
