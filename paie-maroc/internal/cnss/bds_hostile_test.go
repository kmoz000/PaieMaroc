package cnss_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/cnss"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// 600 invalid entrants around one valid one: the file declares the valid
// employees, B05/B06 are re-added from the lines (checkBDS), the warning list
// is bounded (500 + one « liste tronquée ») and Excluded counts all 600.
func TestGenerateOneValidAmong600Invalid(t *testing.T) {
	t.Parallel()
	entrants := []cnss.Declaration{}
	for i := range 600 {
		entrants = append(entrants, cnss.Declaration{CNSS: "000000000", EmployeeID: fmt.Sprintf("BAD-%03d", i),
			FullName: "سعيد " + fmt.Sprint(i), CIN: "BE123456", Days: 26, GrossCentimes: 300_000, CappedGrossCentimes: 300_000})
		if i == 300 {
			entrants = append(entrants, cnss.Declaration{CNSS: "000000000", FullName: "NADIA BENNANI", CIN: "BE654321",
				Days: 20, GrossCentimes: 500_000, CappedGrossCentimes: 500_000})
		}
	}
	source := memorySource{
		existing: map[string]cnss.Declaration{
			"168764720": {Days: 26, GrossCentimes: 800_000, CappedGrossCentimes: 600_000},
			"170000001": {Days: 26, GrossCentimes: 400_000, CappedGrossCentimes: 400_000},
		},
		entrants: entrants,
	}
	var output bytes.Buffer
	totals, err := cnss.Generate(strings.NewReader(twoEmployeePreEstablished()), &output, source)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if totals.Excluded != 600 || len(totals.Warnings) != 501 || totals.Warnings[500].Action != "liste tronquée" {
		t.Fatalf("excluded %d, %d warnings (last %+v)", totals.Excluded, len(totals.Warnings), totals.Warnings[len(totals.Warnings)-1])
	}
	records := checkBDS(t, output.String())
	if len(records["B02"]) != 2 || len(records["B04"]) != 1 || totals.EmployeeCount != 3 {
		t.Fatalf("B02 %d, B04 %d, totals %+v", len(records["B02"]), len(records["B04"]), totals.EmployeeCount)
	}
	for _, line := range strings.Split(strings.TrimSuffix(output.String(), "\n"), "\n") {
		for _, b := range []byte(line) {
			if b < 0x20 || b > 0x7e {
				t.Fatalf("non printable ASCII byte 0x%02x in %q", b, line[:3])
			}
		}
	}
}

// Every employee invalid (préétabli and entrants): no file, an error, and the
// warnings say why for each one.
func TestGenerateEveryEmployeeInvalidWritesNothing(t *testing.T) {
	t.Parallel()
	source := memorySource{
		existing: map[string]cnss.Declaration{
			"168764720": {Days: 30, GrossCentimes: 800_000, CappedGrossCentimes: 600_000},
		},
		entrants: []cnss.Declaration{{CNSS: "000000000", FullName: "سعيد", CIN: "BE123456", Days: 26, GrossCentimes: 1, CappedGrossCentimes: 1}},
	}
	var output bytes.Buffer
	totals, err := cnss.Generate(strings.NewReader(twoEmployeePreEstablished()), &output, source)
	if err == nil || !strings.Contains(err.Error(), "aucun salarié déclarable") {
		t.Fatalf("err = %v", err)
	}
	if totals.Excluded != 3 || len(totals.Warnings) != 3 {
		t.Fatalf("totals = %+v", totals)
	}
}

// A préétabli whose A03 family-allowance totals disagree with its A02 lines
// (hand-edited, or a CNSS file with a bad total) and one employee left out:
// B03 must still be the sum of the B02 lines written (FORMATS.md: « B03 …
// recalculés sur les lignes écrites »), never « A03 minus the omitted line ».
func TestGenerateB03IsSumOfWrittenLinesEvenWithInconsistentA03(t *testing.T) {
	t.Parallel()
	pre := twoEmployeePreEstablished()
	// A03 children 000003 → 000009, AF à payer 000000045000 → 000000099000.
	pre = strings.Replace(pre, "000002"+"000003"+"000000045000", "000002"+"000009"+"000000099000", 1)
	source := memorySource{existing: map[string]cnss.Declaration{
		"168764720": {Days: 26, GrossCentimes: 800_000, CappedGrossCentimes: 600_000},
		// SARA missing from the payroll: left out.
	}}
	var output bytes.Buffer
	if _, err := cnss.Generate(strings.NewReader(pre), &output, source); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	checkBDS(t, output.String())
}

// The same CNSS number on two sites, written differently (spaces), plus a
// period with no employee at all against a préétabli: the duplicates are left
// out, never declared twice; an empty payroll declares nobody (error, no file).
func TestPayrollSourceDuplicateCNSSAcrossSitesAndEmptyPeriod(t *testing.T) {
	t.Parallel()
	walk := func(employees []payroll.Employee) cnss.PayrollWalker {
		return func(yield func(payroll.Employee) error) error {
			for _, employee := range employees {
				if err := yield(employee); err != nil {
					return err
				}
			}
			return nil
		}
	}
	open := func(employees []payroll.Employee) *cnss.PayrollSource {
		source, _, err := cnss.OpenPayrollSource(context.Background(), t.TempDir()+"/cnss.db", walk(employees))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = source.Close() })
		return source
	}
	source := open([]payroll.Employee{
		{ID: "CASA-1", FirstName: "Amine", LastName: "Alaoui", CIN: "AB123456", CNSS: "168764720", DaysWorked: 26, GrossCentimes: 800_000, Period: "2026-10", SiteID: "CASA"},
		{ID: "CASA-2", FirstName: "Sara", LastName: "Idrissi", CIN: "BE123456", CNSS: "170000001", DaysWorked: 26, GrossCentimes: 400_000, Period: "2026-10", SiteID: "CASA"},
		{ID: "AGA-7", FirstName: "Sara", LastName: "Idrissi", CIN: "BE123456", CNSS: "170 000 001", DaysWorked: 26, GrossCentimes: 400_000, Period: "2026-10", SiteID: "AGADIR"},
	})
	var output bytes.Buffer
	totals, err := cnss.Generate(strings.NewReader(twoEmployeePreEstablished()), &output, source)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	records := checkBDS(t, output.String())
	if strings.Contains(output.String(), "170000001SARA") || totals.EmployeeCount != 1 || len(records["B02"]) != 1 {
		t.Fatalf("duplicate CNSS declared: totals %+v\n%s", totals, output.String())
	}
	if !strings.Contains(fmt.Sprint(totals.Warnings), "CASA-2") || !strings.Contains(fmt.Sprint(totals.Warnings), "AGA-7") {
		t.Fatalf("warnings must name both carriers: %+v", totals.Warnings)
	}

	// An empty period is refused before any file (the screen says why).
	if source, _, err := cnss.OpenPayrollSource(context.Background(), t.TempDir()+"/empty.db", walk(nil)); err == nil {
		_ = source.Close()
		t.Fatal("empty period accepted")
	}
}
