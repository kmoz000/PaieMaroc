package cnss

import (
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// The salaire plafonné follows the CNSS ceiling of the declared month (payroll
// rules), for the préétabli's AAAAMM and the payroll's AAAA-MM alike.
func TestMonthlyCeilingFollowsPayrollRules(t *testing.T) {
	t.Parallel()
	for _, period := range []string{"2021-06", "2026-12", "2029-01"} {
		rules, _ := payroll.RulesFor(period)
		want := rules.CNSS.MonthlyCeilingCentimes
		if want <= 0 {
			t.Fatalf("%s: no ceiling in the rules", period)
		}
		if got := monthlyCeiling(period); got != want {
			t.Fatalf("%s: ceiling %d, rules %d", period, got, want)
		}
		if got := monthlyCeiling(strings.ReplaceAll(period, "-", "")); got != want {
			t.Fatalf("%s as AAAAMM: ceiling %d, rules %d", period, got, want)
		}
		over := Declaration{CNSS: "168764720", Days: 26, GrossCentimes: want + 1, CappedGrossCentimes: want + 1}
		if err := validateDeclaration(over, false, want); err == nil || !strings.Contains(err.Error(), "plafond CNSS") {
			t.Fatalf("%s: capped above the ceiling accepted: %v", period, err)
		}
		over.CappedGrossCentimes = want
		if err := validateDeclaration(over, false, want); err != nil {
			t.Fatalf("%s: capped at the ceiling refused: %v", period, err)
		}
	}
}
