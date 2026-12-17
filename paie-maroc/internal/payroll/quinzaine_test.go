package payroll_test

import (
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

func quinzaineEmployee() payroll.Employee {
	e := validEmployee(0)
	e.Period = "2026-03"
	e.BaseSalaryCentimes = 1_200_000 // 12 000,00 MAD/month, itemized
	e.DaysWorked = 26
	return e
}

// The two half-month nets must sum to the monthly net to the centime, and the
// monthly reconciliation must match the ordinary Calculate (contributions are
// computed once, on the full month).
func TestQuinzaineSumInvariant(t *testing.T) {
	t.Parallel()
	cases := map[string]func(payroll.Employee) payroll.Employee{
		"ordinary": func(e payroll.Employee) payroll.Employee { return e },
		"above CNSS ceiling": func(e payroll.Employee) payroll.Employee {
			e.BaseSalaryCentimes = 3_000_000 // 30 000,00 MAD, past the 6 000 ceiling
			return e
		},
		"with dependants": func(e payroll.Employee) payroll.Employee {
			e.Dependants = 4
			return e
		},
		"target net": func(e payroll.Employee) payroll.Employee {
			e.BaseSalaryCentimes = 0
			e.TargetNetCentimes = 900_000 // 9 000,00 MAD net
			return e
		},
		"with advance and deduction": func(e payroll.Employee) payroll.Employee {
			e.AdvanceCentimes = 100_000
			e.Items = []payroll.PayItem{{Code: "RET", Label: "Prêt", Kind: payroll.ItemDeduction, AmountCentimes: 50_000}}
			return e
		},
	}
	for name, mutate := range cases {
		mutate := mutate
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := mutate(quinzaineEmployee())
			monthly, err := payroll.Calculate(e)
			if err != nil {
				t.Fatalf("monthly Calculate: %v", err)
			}
			split, err := payroll.CalculateQuinzaine(e)
			if err != nil {
				t.Fatalf("CalculateQuinzaine: %v", err)
			}
			// Monthly reconciliation is identical to the unchanged engine.
			if split.Monthly.NetPay != monthly.NetPay ||
				split.Monthly.IncomeTax != monthly.IncomeTax ||
				split.Monthly.EmployeeCNSS != monthly.EmployeeCNSS ||
				split.Monthly.EmployerCost != monthly.EmployerCost {
				t.Fatalf("monthly reconciliation drifted from Calculate")
			}
			if !split.First.Active || !split.Second.Active {
				t.Fatalf("both halves should be active for a full month")
			}
			if !split.First.IsAcompte {
				t.Fatalf("first half should be an acompte")
			}
			sum := split.First.NetPayCentimes + split.Second.NetPayCentimes
			if sum != monthly.NetPay {
				t.Fatalf("H1(%d)+H2(%d)=%d, want monthly net %d", split.First.NetPayCentimes, split.Second.NetPayCentimes, sum, monthly.NetPay)
			}
			if split.First.NetPayCentimes < 0 || split.Second.NetPayCentimes < 0 {
				t.Fatalf("a half net went negative: H1=%d H2=%d", split.First.NetPayCentimes, split.Second.NetPayCentimes)
			}
		})
	}
}

// Hired after the 15th: no first half; the whole month is paid as the solde.
func TestQuinzaineHireAfterSplitDay(t *testing.T) {
	t.Parallel()
	e := quinzaineEmployee()
	e.HireDate = "2026-03-20"
	split, err := payroll.CalculateQuinzaine(e)
	if err != nil {
		t.Fatalf("CalculateQuinzaine: %v", err)
	}
	if split.First.Active {
		t.Fatalf("first half should be inactive when hired after the 15th")
	}
	if !split.Second.Active || split.Second.IsAcompte {
		t.Fatalf("second half should be the full monthly bulletin")
	}
	if split.Second.NetPayCentimes != split.Monthly.NetPay {
		t.Fatalf("solde net %d, want monthly %d", split.Second.NetPayCentimes, split.Monthly.NetPay)
	}
}

// Left before the 16th: no second half; the whole month is paid in the first.
func TestQuinzaineExitBeforeSplitDay(t *testing.T) {
	t.Parallel()
	e := quinzaineEmployee()
	e.HireDate = "2020-01-01"
	e.ExitDate = "2026-03-10"
	e.ExitReason = "demission"
	split, err := payroll.CalculateQuinzaine(e)
	if err != nil {
		t.Fatalf("CalculateQuinzaine: %v", err)
	}
	if split.Second.Active {
		t.Fatalf("second half should be inactive when gone before the 16th")
	}
	if !split.First.Active || split.First.IsAcompte {
		t.Fatalf("first half should be the full monthly bulletin")
	}
	if split.First.NetPayCentimes != split.Monthly.NetPay {
		t.Fatalf("first-half net %d, want monthly %d", split.First.NetPayCentimes, split.Monthly.NetPay)
	}
}

func TestNormalizeScheme(t *testing.T) {
	t.Parallel()
	// Monthly is the canonical off value "" so the switch leaves no trace.
	for in, want := range map[string]string{
		"":            "",
		"monthly":     "",
		"MONTHLY":     "",
		"quinzaine":   payroll.SchemeQuinzaine,
		" Quinzaine ": payroll.SchemeQuinzaine,
		"weekly":      "weekly", // unknown: trimmed, left for Validate to reject
	} {
		if got := payroll.NormalizeScheme(in); got != want {
			t.Fatalf("NormalizeScheme(%q)=%q, want %q", in, got, want)
		}
	}
	if !payroll.SchemeIsQuinzaine("quinzaine") || payroll.SchemeIsQuinzaine("") || payroll.SchemeIsQuinzaine("monthly") {
		t.Fatalf("SchemeIsQuinzaine misclassified a scheme")
	}
}
