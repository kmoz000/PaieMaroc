package payroll_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/demo"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// demoMonth is the demo company (every pay mode: gross, base + items, net
// cible, CIMR, mutuelle, overtime, advances) as paid in period.
func demoMonth(n int, period string) []payroll.Employee {
	employees := demo.HiredBy(demo.Employees(n), period)
	for i := range employees {
		employees[i].Period = period
	}
	return employees
}

// engineFingerprint hashes everything the engine returns for the demo company
// over several months, plus per-employee Calculate results and errors.
func engineFingerprint(t testing.TB) string {
	hash := sha256.New()
	for _, period := range []string{"2025-01", "2026-02", "2026-07", "2026-12"} {
		employees := demoMonth(2000, period)
		batch, issues := payroll.CalculateBatch(employees)
		encoded, err := json.Marshal(struct {
			Batch  payroll.BatchResult
			Issues []payroll.ValidationIssue
		}{batch, issues})
		if err != nil {
			t.Fatal(err)
		}
		hash.Write(encoded)
		for _, employee := range employees {
			for _, days := range []int{0, 13, 26} {
				employee.DaysWorked = days
				row, err := payroll.Calculate(employee)
				fmt.Fprintf(hash, "%v|", err)
				encoded, _ := json.Marshal(row)
				hash.Write(encoded)
			}
		}
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// The engine's output for the demo company must stay byte-identical across
// performance work. Update the constant only for an intended rules change.
const engineGolden = "86c179f02eb2c806193a8ee3e3469b32fa2eb510132176f46190cc005e3250cb"

func TestEngineOutputIsUnchanged(t *testing.T) {
	if got := engineFingerprint(t); got != engineGolden {
		t.Fatalf("engine output changed: fingerprint %s, want %s", got, engineGolden)
	}
}

func BenchmarkCalculateBatchDemo2000(b *testing.B) {
	employees := demoMonth(2000, "2026-12")
	for b.Loop() {
		if _, issues := payroll.CalculateBatch(employees); len(issues) > 0 {
			b.Fatal(issues[0])
		}
	}
}
