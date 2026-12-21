package payroll_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

func boolPtr(value bool) *bool { return &value }

func seniorityEmployee(items ...payroll.PayItem) payroll.Employee {
	employee := validEmployee(1)
	employee.GrossCentimes = 0
	employee.BaseSalaryCentimes = 400_000
	employee.DaysWorked = 26
	employee.HireDate = "2021-01-01" // 5 full years at 2026-11-30 → 10 %
	employee.Period = "2026-11"
	employee.Items = items
	return employee
}

// Code du travail art. 350-351: the seniority rate applies to the salary and
// its taxable elements (primes, indemnités that are salary).
func TestSeniorityBaseIncludesTaxablePrime(t *testing.T) {
	t.Parallel()
	result, err := payroll.Calculate(seniorityEmployee(
		payroll.PayItem{Code: "3010", Label: "Prime de rendement", Kind: payroll.ItemGain, AmountCentimes: 50_000, Taxable: true},
	))
	if err != nil {
		t.Fatal(err)
	}
	if result.SeniorityRateBP != 1_000 || result.SeniorityBonus != 45_000 {
		t.Fatalf("seniority %d bp = %d, want 10 %% of 4 500,00 = 45 000", result.SeniorityRateBP, result.SeniorityBonus)
	}
	if result.SeniorityBase != 450_000 {
		t.Fatalf("seniority base %d", result.SeniorityBase)
	}
	if result.Employee.GrossCentimes != 400_000+50_000+45_000 {
		t.Fatalf("gross %d", result.Employee.GrossCentimes)
	}
}

// Excluded by art. 351: family allowances, tips, gratifications and bonuses
// tied to profit, occasional gifts, expense indemnities, indemnités de
// responsabilité, pénibilité or intérim of a higher job; deductions never count.
func TestSeniorityBaseExclusions(t *testing.T) {
	t.Parallel()
	excluded := []payroll.PayItem{
		{Code: "3040", Label: "Gratification / 13e mois", Kind: payroll.ItemGain, AmountCentimes: 100_000, Taxable: true},
		{Code: "3065", Label: "Pourboires", Kind: payroll.ItemGain, AmountCentimes: 20_000, Taxable: true},
		{Code: "3070", Label: "Indemnité de responsabilité", Kind: payroll.ItemGain, AmountCentimes: 30_000, Taxable: true},
		{Code: "3080", Label: "Indemnité de pénibilité", Kind: payroll.ItemGain, AmountCentimes: 15_000, Taxable: true},
		{Code: "3090", Label: "Participation aux bénéfices", Kind: payroll.ItemGain, AmountCentimes: 40_000, Taxable: true},
		{Code: "3095", Label: "Intérim poste supérieur", Kind: payroll.ItemGain, AmountCentimes: 25_000, Taxable: true},
		{Code: "5010", Label: "Indemnité de transport", Kind: payroll.ItemGain, AmountCentimes: 30_000},
		{Code: "", Label: "Allocations familiales", Kind: payroll.ItemGain, AmountCentimes: 30_000},
		{Code: "", Label: "Cadeau", Kind: payroll.ItemGain, AmountCentimes: 10_000},
		{Code: "9100", Label: "Remboursement prêt", Kind: payroll.ItemDeduction, AmountCentimes: 50_000, Seniority: boolPtr(true)},
	}
	for _, item := range excluded {
		if item.InSeniorityBase() {
			t.Errorf("%s (%s) in the seniority base", item.Label, item.Code)
		}
	}
	result, err := payroll.Calculate(seniorityEmployee(excluded...))
	if err != nil {
		t.Fatal(err)
	}
	if result.SeniorityBonus != 40_000 {
		t.Fatalf("seniority bonus %d, want 10 %% of the base only", result.SeniorityBonus)
	}
}

// The flag decides when set; otherwise the item type does.
func TestSeniorityFlagOverridesType(t *testing.T) {
	t.Parallel()
	prime := payroll.PayItem{Code: "3010", Label: "Prime", Kind: payroll.ItemGain, AmountCentimes: 50_000, Taxable: true, Seniority: boolPtr(false)}
	gift := payroll.PayItem{Code: "3040", Label: "Gratification contractuelle", Kind: payroll.ItemGain, AmountCentimes: 20_000, Taxable: true, Seniority: boolPtr(true)}
	result, err := payroll.Calculate(seniorityEmployee(prime, gift))
	if err != nil {
		t.Fatal(err)
	}
	if result.SeniorityBonus != 42_000 {
		t.Fatalf("seniority bonus %d, want 10 %% of 4 000 + 200", result.SeniorityBonus)
	}
	free := payroll.PayItem{Label: "Prime libre", Kind: payroll.ItemGain, Taxable: true}
	if !payroll.DefaultSeniorityBase(free) || payroll.DefaultSeniorityBase(payroll.PayItem{Label: "Libre", Kind: payroll.ItemGain}) {
		t.Fatal("free items: taxable in, exempt out")
	}
}

// Migration: missing flags are filled from the type (open months) or false
// (payslips frozen before the flag, computed on base and overtime only).
func TestWithSeniorityFlags(t *testing.T) {
	t.Parallel()
	items := []payroll.PayItem{
		{Code: "3010", Label: "Prime", Kind: payroll.ItemGain, AmountCentimes: 1, Taxable: true},
		{Code: "3040", Label: "Gratification", Kind: payroll.ItemGain, AmountCentimes: 1, Taxable: true},
		{Code: "3020", Label: "Assiduité", Kind: payroll.ItemGain, AmountCentimes: 1, Taxable: true, Seniority: boolPtr(false)},
	}
	derived := payroll.WithSeniorityFlags(items, true)
	if *derived[0].Seniority != true || *derived[1].Seniority != false || *derived[2].Seniority != false {
		t.Fatalf("derived %v %v %v", *derived[0].Seniority, *derived[1].Seniority, *derived[2].Seniority)
	}
	legacy := payroll.WithSeniorityFlags(items, false)
	if *legacy[0].Seniority || *legacy[1].Seniority || *legacy[2].Seniority {
		t.Fatal("legacy flags must be false")
	}
	if items[0].Seniority != nil {
		t.Fatal("input modified")
	}
}

// The flag travels with the item JSON (variables, snapshots, relay): absent
// when unset, kept when false.
func TestSeniorityFlagJSON(t *testing.T) {
	t.Parallel()
	raw, _ := json.Marshal(payroll.PayItem{Code: "3010", Label: "P", Kind: payroll.ItemGain, AmountCentimes: 1})
	if strings.Contains(string(raw), "seniority") {
		t.Fatalf("unset flag serialized: %s", raw)
	}
	raw, _ = json.Marshal(payroll.PayItem{Code: "3010", Label: "P", Kind: payroll.ItemGain, AmountCentimes: 1, Seniority: boolPtr(false)})
	var back payroll.PayItem
	if err := json.Unmarshal(raw, &back); err != nil || back.Seniority == nil || *back.Seniority {
		t.Fatalf("round trip %s → %+v", raw, back)
	}
}

func warningsOn(issues []payroll.ValidationIssue, field string) []string {
	out := []string{}
	for _, issue := range issues {
		if issue.Field == field && issue.Severity == payroll.SeverityWarning {
			out = append(out, issue.Message)
		}
	}
	return out
}

// Typed gross: the engine computes no seniority bonus, so the save warns to
// include it, only when a bonus is due.
func TestTypedGrossSeniorityWarning(t *testing.T) {
	t.Parallel()
	employee := validEmployee(1)
	employee.GrossCentimes = 600_000
	employee.DaysWorked = 26
	employee.Period = "2026-11"
	employee.HireDate = "2021-01-01"
	got := strings.Join(warningsOn(payroll.ValidateForSave(employee), "grossCentimes"), " | ")
	if !strings.Contains(got, "prime d'ancienneté (10 %, 5 ans de service) n'est pas calculée") {
		t.Fatalf("warnings %q", got)
	}
	employee.HireDate = "2026-01-01"
	if got := warningsOn(payroll.ValidateForSave(employee), "grossCentimes"); len(got) != 0 {
		t.Fatalf("new hire warned: %v", got)
	}
	employee.HireDate = "2021-01-01"
	employee.BaseSalaryCentimes = 600_000
	for _, message := range warningsOn(payroll.ValidateForSave(employee), "grossCentimes") {
		if strings.Contains(message, "ancienneté") {
			t.Fatal("itemized employee warned about seniority")
		}
	}
}

// The SMIG warning (never blocking) fires in every pay mode.
func TestSMIGWarningInEveryPayMode(t *testing.T) {
	t.Parallel()
	smig := payroll.SMIGHourlyCentimes * payroll.StandardMonthlyHours // 3 422,72 MAD
	base := validEmployee(1)
	base.DaysWorked = 26
	base.Period = "2026-11"

	gross := base
	gross.GrossCentimes = smig - 100
	if len(warningsOn(payroll.ValidateForSave(gross), "grossCentimes")) != 1 {
		t.Error("typed gross under the SMIG not flagged")
	}

	itemized := base
	itemized.GrossCentimes, itemized.BaseSalaryCentimes = 0, smig-100
	itemized.DaysWorked = 10 // the contractual base is checked, not the prorated month
	if len(warningsOn(payroll.ValidateForSave(itemized), "baseSalaryCentimes")) != 1 {
		t.Error("base salary under the SMIG not flagged")
	}
	itemized.BaseSalaryCentimes = smig
	if len(warningsOn(payroll.ValidateForSave(itemized), "baseSalaryCentimes")) != 0 {
		t.Error("base salary at the SMIG flagged")
	}

	net := base
	net.GrossCentimes, net.TargetNetCentimes = 0, 250_000 // solved base ≈ 2 650 MAD
	issues := payroll.ValidateForSave(net)
	if len(warningsOn(issues, "targetNetCentimes")) != 1 {
		t.Errorf("net target under the SMIG not flagged: %+v", issues)
	}
	for _, issue := range issues {
		if issue.Severity == payroll.SeverityError {
			t.Errorf("blocking issue %+v", issue)
		}
	}
	net.TargetNetCentimes = 320_000 // solved base 3 431,27 ≥ SMIG
	if len(warningsOn(payroll.ValidateForSave(net), "targetNetCentimes")) != 0 {
		t.Error("net target above the SMIG flagged")
	}
}
