package sagekit_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding/charmap"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/sagecheck"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/sagekit"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Main(m)) }

// December 2026 of the one-year simulation, exported like the Sage screen does,
// must pass the independent Sage reader and match the payroll control totals
// account by account. PAIEMAROC_SAGE_KIT_DIR keeps the generated kit.
func TestDecember2026SageKit(t *testing.T) {
	if testing.Short() {
		t.Skip("simulation annuelle: test long")
	}
	ctx := context.Background()
	db, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.LoadYearSimulation(ctx, 2026); err != nil {
		t.Fatalf("LoadYearSimulation: %v", err)
	}
	dir := os.Getenv("PAIEMAROC_SAGE_KIT_DIR")
	if dir == "" {
		dir = t.TempDir()
	}
	kit, err := sagekit.Build(ctx, db, "2026-12", dir)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	months, err := sagekit.YearTotals(ctx, db, "2026", dir)
	if err != nil || len(months) != 12 {
		t.Fatalf("YearTotals = %d months, %v", len(months), err)
	}
	report := kit.Report
	if !report.OK() {
		t.Fatalf("Sage file rejected:\n%s", strings.Join(report.Errors, "\n"))
	}
	if kit.OD.Name != "SAGE100_I7_PAIE_202612.txt" || len(kit.Sections) != 3 {
		t.Fatalf("OD %s, sections %v", kit.OD.Name, kit.Sections)
	}
	for _, line := range report.Lines {
		if line.Date != "311226" || line.Piece != "PAIE202612" || line.Journal != "OD" {
			t.Fatalf("line %d: %+v", line.Number, line)
		}
	}
	b := kit.Batch
	var cnss, amo, cimr, mutuelle, deductions int64
	for _, row := range b.Rows {
		cnss += row.EmployeeCNSS + row.EmployerCNSS + row.FamilyAllowance + row.TrainingTax
		amo += row.EmployeeAMO + row.EmployerAMO
		cimr += row.EmployeeCIMR + row.EmployerCIMR
		mutuelle += row.MutuelleEmployee + row.MutuelleEmployer
		deductions += row.OtherDeductions
	}
	acc := report.Accounts
	checks := []struct {
		account string
		got     int64
		want    int64
	}{
		// Default Sage account length is 8 (CGNC codes padded right with zeros).
		{"61710000", acc["61710000"].Debit, b.GrossTotalCentimes},
		{"61740000", acc["61740000"].Debit, b.EmployerChargesTotal},
		{"44320000", acc["44320000"].Credit, b.NetTotalCentimes},
		{"44525000", acc["44525000"].Credit, b.IncomeTaxTotal},
		{"34310000", acc["34310000"].Credit, kit.Advances},
		{"44870000", acc["44870000"].Credit, deductions},
		// AMO is paid to the CNSS: same account 4441 by default.
		{"44410000", acc["44410000"].Credit, cnss + amo},
		{"44430000", acc["44430000"].Credit, cimr},
		{"44480000", acc["44480000"].Credit, mutuelle},
		// Every social contribution (employee + employer) lands on a 444x account.
		{"444x", cnss + amo + cimr + mutuelle, b.EmployeeSocialTotal + b.EmployerChargesTotal},
		{"total", report.Total.Debit, b.GrossTotalCentimes + b.EmployerChargesTotal},
	}
	for _, c := range checks {
		if c.got != c.want || c.want == 0 {
			t.Errorf("%s = %d, payroll total %d", c.account, c.got, c.want)
		}
	}
	dec := months[11]
	if dec.Period != "2026-12" || dec.Gross != b.GrossTotalCentimes || dec.Net != b.NetTotalCentimes {
		t.Fatalf("year totals December %+v", dec)
	}
	// The kit README (docs/sage-i7-kit) quotes these totals: it must stay in step.
	readme, err := os.ReadFile(filepath.Join("..", "..", "docs", "sage-i7-kit", "README.md"))
	if err == nil {
		for _, account := range kit.Accounts {
			amount := acc[account].Debit + acc[account].Credit
			if !strings.Contains(string(readme), sagekit.MAD(amount)) {
				t.Errorf("README.md ne cite pas %s pour %s", sagekit.MAD(amount), account)
			}
		}
	}
	// Mutations the reader must catch.
	chart := map[string]bool{}
	for _, account := range kit.Accounts {
		chart[account] = true
	}
	options := sagecheck.Options{Period: "2026-12", Journal: "OD", Accounts: chart, DecimalComma: true}
	for name, mutate := range map[string]func(string) string{
		"utf8": func(s string) string { return strings.Replace(s, "\xe0", "\xc3\xa0", 1) },
		"utf8-full": func(s string) string {
			decoded, _ := charmap.Windows1252.NewDecoder().String(s)
			return decoded
		},
		"lf":         func(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") },
		"date":       func(s string) string { return strings.Replace(s, "311226", "301126", 1) },
		"account":    func(s string) string { return strings.Replace(s, ";61710000;", ";6171;", 1) },
		"unbalanced": func(s string) string { return strings.Replace(s, ";D;", ";D;1", 1) },
		"dot":        func(s string) string { return strings.Replace(s, ",", ".", 1) },
	} {
		if sagecheck.Check([]byte(mutate(string(kit.OD.Content))), options).OK() {
			t.Errorf("mutation %s not detected", name)
		}
	}
}
