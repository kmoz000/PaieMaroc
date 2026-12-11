package payroll_test

// QA red-team tests. Each TestQA_F<n> proves finding F-<n> in $TMPDIR/qa/findings.md
// and is EXPECTED TO FAIL until the bug is fixed.

import (
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// F-13: employer CIMR share = 1.3 x employee rate is computed with integer basis points
// (375*13/10 = 487 instead of 487.5), under-charging the very common 3.75% / 5.25% / 8.25% rates.
func TestQA_F13_CIMREmployerRateTruncated(t *testing.T) {
	for _, tc := range []struct {
		rateBP int
		want   int64 // employer share on 10 000,00 MAD
	}{{375, 48_750}, {525, 68_250}, {825, 107_250}} {
		e := validEmployee(1_000_000)
		e.Period = "2026-10"
		e.CIMRRateBP = tc.rateBP
		r, err := payroll.Calculate(e)
		if err != nil {
			t.Fatal(err)
		}
		if r.EmployerCIMR != tc.want {
			t.Errorf("CIMR %d bp: employer share %d, want %d", tc.rateBP, r.EmployerCIMR, tc.want)
		}
	}
}

// F-14: an employee hired on 29 February never reaches an anniversary in common years
// before 1 March: hired 2024-02-29, period 2026-02 (ref 2026-02-28) -> 1 year, no 5% bonus.
func TestQA_F14_LeapDayHireSeniority(t *testing.T) {
	if got := payroll.SeniorityYears("2024-02-29", "2026-02-28"); got != 2 {
		t.Fatalf("seniority at 2026-02-28 for hire 2024-02-29 = %d, want 2", got)
	}
}

// F-15: net cible below the non-taxable gains is "solved" with a 0,01 MAD base and the
// payslip net silently exceeds the contractual net (no "net cible inatteignable" error).
func TestQA_F15_TargetNetOvershootIsSilent(t *testing.T) {
	e := validEmployee(0)
	e.Period = "2026-10"
	e.TargetNetCentimes = 400_000
	e.Items = []payroll.PayItem{{Label: "Indemnité transport", Kind: payroll.ItemGain, AmountCentimes: 500_000}}
	r, err := payroll.Calculate(e)
	if err == nil && r.NetPay != e.TargetNetCentimes {
		t.Fatalf("target net 4000 MAD silently became net %d with base %d", r.NetPay, r.Employee.BaseSalaryCentimes)
	}
	if err != nil && !strings.Contains(err.Error(), "inatteignable") {
		t.Fatalf("unexpected error %v", err)
	}
}

// F-16: employees with more than 6 dependants cannot be paid at all: Validate rejects 7,
// while the law only caps the IR relief at 6 (calculate already applies min(dependants, 6)).
func TestQA_F16_SevenDependantsRejected(t *testing.T) {
	e := validEmployee(2_000_000)
	e.Period = "2026-10"
	e.Dependants = 7
	r, err := payroll.Calculate(e)
	if err != nil {
		t.Fatalf("7 dependants rejected: %v", err)
	}
	e.Dependants = 6
	r6, _ := payroll.Calculate(e)
	if r.IncomeTax != r6.IncomeTax {
		t.Fatalf("relief must be capped at 6: IR %d vs %d", r.IncomeTax, r6.IncomeTax)
	}
}

// F-38: periods before 2025 are accepted (store regex 20xx-MM, relief table has a ≤2024
// branch) but the IR barème is always the LF 2025 one. 2024 barème: 0–30k 0%, 30–50k 10% −3 000,
// 50–60k 20% −8 000, 60–80k 30% −14 000, 80–180k 34% −17 200, >180k 38% −24 400.
func TestQA_F38_PreReformYearUsesNewBareme(t *testing.T) {
	e := validEmployee(450_000) // ≈ 3 900 MAD/month net taxable → ≈ 46 900 MAD/year: taxed in 2024, exempt in 2025+
	e.Period = "2024-06"
	r, err := payroll.Calculate(e)
	if err != nil {
		t.Fatal(err)
	}
	if r.IncomeTax == 0 {
		t.Fatalf("2024-06 payslip: net taxable %d/month is taxable under the 2024 barème (>30 000/yr) but IR = 0", r.NetTaxable)
	}
}
