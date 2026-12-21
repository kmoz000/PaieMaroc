package payroll_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// Every item type against the « soumis ancienneté » default, with the flag
// unset, forced on and forced off: the bonus is 10 % of base + the items in
// the base, and a deduction never enters it whatever its flag.
func TestSeniorityEveryItemTypeAgainstFlag(t *testing.T) {
	t.Parallel()
	type itemType struct {
		code    string
		kind    string
		taxable bool
		inBase  bool // default
	}
	types := []itemType{
		{"3010", payroll.ItemGain, true, true}, {"3020", payroll.ItemGain, true, true},
		{"3030", payroll.ItemGain, true, true}, {"3050", payroll.ItemGain, true, true},
		{"", payroll.ItemGain, true, true}, // free taxable item
		{"3040", payroll.ItemGain, true, false}, {"3060", payroll.ItemGain, true, false},
		{"3065", payroll.ItemGain, true, false}, {"3070", payroll.ItemGain, true, false},
		{"3080", payroll.ItemGain, true, false}, {"3090", payroll.ItemGain, true, false},
		{"3095", payroll.ItemGain, true, false}, {" 3040 ", payroll.ItemGain, true, false},
		{"5010", payroll.ItemGain, false, false}, {"5020", payroll.ItemGain, false, false},
		{"5030", payroll.ItemGain, false, false}, {"3010", payroll.ItemGain, false, false}, // exempt prime
		{"9100", payroll.ItemDeduction, false, false}, {"9110", payroll.ItemDeduction, false, false},
		{"9120", payroll.ItemDeduction, true, false},
	}
	for _, typ := range types {
		for _, flag := range []*bool{nil, boolPtr(true), boolPtr(false)} {
			item := payroll.PayItem{Code: typ.code, Label: "Rubrique " + typ.code, Kind: typ.kind, AmountCentimes: 30_000, Taxable: typ.taxable, Seniority: flag}
			want := typ.inBase
			if flag != nil {
				want = *flag
			}
			if typ.kind == payroll.ItemDeduction {
				want = false
			}
			name := fmt.Sprintf("%q %s taxable=%v flag=%v", typ.code, typ.kind, typ.taxable, flag != nil && *flag)
			if flag == nil {
				name = fmt.Sprintf("%q %s taxable=%v flag=nil", typ.code, typ.kind, typ.taxable)
			}
			if item.InSeniorityBase() != want {
				t.Errorf("%s: in base %v, want %v", name, item.InSeniorityBase(), want)
			}
			result, err := payroll.Calculate(seniorityEmployee(item))
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			wantBonus := int64(40_000)
			if want {
				wantBonus = 43_000
			}
			if result.SeniorityBonus != wantBonus {
				t.Errorf("%s: bonus %d, want %d", name, result.SeniorityBonus, wantBonus)
			}
			wantGross := int64(400_000) + wantBonus
			if typ.kind == payroll.ItemGain {
				wantGross += 30_000
			}
			if result.Employee.GrossCentimes != wantGross {
				t.Errorf("%s: gross %d, want %d", name, result.Employee.GrossCentimes, wantGross)
			}
		}
	}
}

// No hire date: no seniority, no bonus, no typed-gross warning, nothing blocks.
func TestSeniorityWithoutHireDate(t *testing.T) {
	t.Parallel()
	itemized := seniorityEmployee(payroll.PayItem{Code: "3010", Label: "Prime", Kind: payroll.ItemGain, AmountCentimes: 50_000, Taxable: true})
	itemized.HireDate = ""
	result, err := payroll.Calculate(itemized)
	if err != nil {
		t.Fatal(err)
	}
	if result.SeniorityYears != 0 || result.SeniorityRateBP != 0 || result.SeniorityBonus != 0 || result.SeniorityBase != 0 {
		t.Fatalf("seniority without hire date: %d y %d bp %d / base %d", result.SeniorityYears, result.SeniorityRateBP, result.SeniorityBonus, result.SeniorityBase)
	}
	typed := validEmployee(800_000)
	typed.Period, typed.HireDate = "2026-11", ""
	for _, message := range warningsOn(payroll.ValidateForSave(typed), "grossCentimes") {
		if strings.Contains(message, "ancienneté") {
			t.Fatalf("typed gross without hire date warned: %q", message)
		}
	}
}

// Typed-gross mode: the seniority warning fires exactly from the 2-year step
// (bonus due), never before, and follows the period (not today).
func TestTypedGrossSeniorityWarningOnlyWhenDue(t *testing.T) {
	t.Parallel()
	employee := validEmployee(800_000)
	employee.Period = "2026-11"
	for _, tc := range []struct {
		hire string
		want string
	}{
		{"2024-12-01", ""},           // 1 year 11 months at 2026-11-30
		{"2024-11-30", "5 %, 2 ans"}, // 2 full years on the last day of the period
		{"2021-11-30", "10 %, 5 ans"},
		{"2001-11-30", "25 %, 25 ans"},
	} {
		employee.HireDate = tc.hire
		got := ""
		for _, message := range warningsOn(payroll.ValidateForSave(employee), "grossCentimes") {
			if strings.Contains(message, "ancienneté") {
				got = message
			}
		}
		if (tc.want == "") != (got == "") || (tc.want != "" && !strings.Contains(got, tc.want)) {
			t.Errorf("hired %s: warning %q, want %q", tc.hire, got, tc.want)
		}
		if result, err := payroll.Calculate(employee); err != nil || result.SeniorityBonus != 0 || result.Employee.GrossCentimes != 800_000 {
			t.Errorf("hired %s: typed gross changed (%v): bonus %d gross %d", tc.hire, err, result.SeniorityBonus, result.Employee.GrossCentimes)
		}
	}
}

// Net → brut with seniority on the base and on a taxable prime: the solved
// month still pays the contractual net (to the centime above), for 2026 and
// 2027 rules, with and without the prime in the seniority base.
func TestNetTargetWithSeniorityHitsTarget(t *testing.T) {
	t.Parallel()
	for _, period := range []string{"2026-11", "2027-03", "2031-06"} {
		for _, flag := range []*bool{nil, boolPtr(false)} {
			for _, target := range []int64{320_000, 650_000, 1_234_567, 4_000_000} {
				employee := validEmployee(0)
				employee.GrossCentimes = 0
				employee.TargetNetCentimes = target
				employee.HireDate = "2008-03-01"
				employee.Period = period
				employee.Dependants = 3
				employee.Items = []payroll.PayItem{
					{Code: "3010", Label: "Prime de rendement", Kind: payroll.ItemGain, AmountCentimes: 75_000, Taxable: true, Seniority: flag},
					{Code: "5010", Label: "Transport", Kind: payroll.ItemGain, AmountCentimes: 30_000},
				}
				result, err := payroll.Calculate(employee)
				if err != nil {
					t.Fatalf("%s %d: %v", period, target, err)
				}
				if result.SeniorityBonus == 0 {
					t.Fatalf("%s %d: no seniority bonus", period, target)
				}
				net := result.NetPay + result.Employee.AdvanceCentimes + result.OtherDeductions
				if net < target || net > target+2 {
					t.Errorf("%s target %d flag=%v: net %d", period, target, flag != nil, net)
				}
				// One centime less of base no longer reaches the target.
				lower := employee
				lower.TargetNetCentimes = 0
				lower.BaseSalaryCentimes = result.Employee.BaseSalaryCentimes - 1
				if below, err := payroll.Calculate(lower); err == nil && below.NetPay+below.OtherDeductions >= target {
					t.Errorf("%s target %d: base %d is not the smallest", period, target, result.Employee.BaseSalaryCentimes)
				}
			}
		}
	}
}

// Parity with the UI: the same list is pinned in pay-items-seniority.test.tsx
// (which reads it from the generated rules snapshot).
func TestSeniorityExcludedCodesList(t *testing.T) {
	t.Parallel()
	got := strings.Join(payroll.SeniorityExcludedCodes(), ",")
	if got != "3040,3060,3065,3070,3080,3090,3095" {
		t.Fatalf("excluded codes %s", got)
	}
}

// SMIG warning only with a verified value for the period: a 2025 month at the
// 2025 SMIG is not judged against the 2026 SMIG (no verified 2025 value in
// the rules files), a 2026 month under the 2026 SMIG is.
func TestSMIGWarningOnlyWithVerifiedValue(t *testing.T) {
	t.Parallel()
	employee := validEmployee(326_610) // 17,10 MAD × 191 h
	employee.DaysWorked = 26
	for _, tc := range []struct {
		period string
		warns  bool
	}{{"2019-06", false}, {"2023-10", false}, {"2025-06", false}, {"2026-01", true}, {"2027-03", true}} {
		employee.Period = tc.period
		base := employee
		base.GrossCentimes, base.BaseSalaryCentimes = 0, 326_610
		smig := func(messages []string) bool {
			for _, message := range messages {
				if strings.Contains(message, "SMIG") {
					return true
				}
			}
			return false
		}
		got := smig(warningsOn(payroll.ValidateForSave(employee), "grossCentimes")) ||
			smig(warningsOn(payroll.ValidateForSave(base), "baseSalaryCentimes"))
		if got != tc.warns {
			t.Errorf("%s: SMIG warning %v, want %v", tc.period, got, tc.warns)
		}
	}
	if _, ok := mustRules(t, "2025-06").SMIGMonthlyOn(time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)); ok {
		t.Fatal("2025 has no verified SMIG")
	}
	if smig, ok := mustRules(t, "2026-06").SMIGMonthlyOn(time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)); !ok || smig != 1792*191 {
		t.Fatalf("2026 SMIG %d %v", smig, ok)
	}
}

func mustRules(t *testing.T, period string) payroll.RuleSet {
	t.Helper()
	set, _ := payroll.RulesFor(period)
	return set
}
