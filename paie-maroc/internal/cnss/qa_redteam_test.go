package cnss_test

// QA red-team tests. Each TestQA_F<n> proves finding F-<n> in $TMPDIR/qa/findings.md
// and is EXPECTED TO FAIL until the bug is fixed.

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/cnss"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// F-19: payroll accepts 27-30 days worked (Validate allows 0..30) but the BDS rejects
// anything above 26, so one employee typed with a calendar month (30 days) blocks the whole
// CNSS declaration instead of being declared with the 26-day CNSS maximum.
func TestQA_F19_ThirtyDaysBlocksBDS(t *testing.T) {
	employees := []payroll.Employee{{ID: "EMP-001", FirstName: "Amine", LastName: "Alaoui", CIN: "AB123456",
		CNSS: "168764721", RIB: "011780000012345678901296", DaysWorked: 30, GrossCentimes: 300_000, Period: "2026-10"}}
	if _, err := payroll.Calculate(employees[0]); err != nil {
		t.Fatalf("payroll itself rejects 30 days: %v", err)
	}
	walker := func(yield func(payroll.Employee) error) error {
		for _, e := range employees {
			if err := yield(e); err != nil {
				return err
			}
		}
		return nil
	}
	source, _, err := cnss.OpenPayrollSource(context.Background(), t.TempDir()+"/cnss.db", walker)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	var out bytes.Buffer
	if _, err := cnss.Generate(strings.NewReader(testPreEstablished()), &out, source); err != nil {
		t.Fatalf("BDS rejected a payroll-valid employee (30 days): %v", err)
	}
}
