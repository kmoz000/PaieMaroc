package talents

import (
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

func TestStageTaxTreatmentAllUnconfirmedExceptNone(t *testing.T) {
	for _, regime := range []StageRegime{RegimeANAPEC, RegimeAcademic, RegimePreEmploi} {
		rule := StageTaxTreatment(regime, 2026)
		if rule.Confirmed {
			t.Errorf("%s: expected à confirmer (Confirmed=false)", regime)
		}
		if !rule.ConfirmBeforeApplying() {
			t.Errorf("%s: ConfirmBeforeApplying should be true", regime)
		}
		if rule.Source == "" {
			t.Errorf("%s: a source note is expected", regime)
		}
	}
	none := StageTaxTreatment(RegimeNone, 2026)
	if !none.Confirmed || none.IRExempt {
		t.Fatalf("RegimeNone should be confirmed with no exemption: %+v", none)
	}
}

func TestANAPECExemptionShape(t *testing.T) {
	rule := StageTaxTreatment(RegimeANAPEC, 2026)
	if !rule.IRExempt || rule.IRMonthlyCeilingCentimes != StageIndemniteIRCeilingCentimes {
		t.Fatalf("ANAPEC ceiling mismatch: %+v", rule)
	}
	// LF 2025 reduced the eligible period from 24 to 12 months (à confirmer).
	if rule.IRMaxDurationMonths != 12 {
		t.Fatalf("2026 duration should be 12 months, got %d", rule.IRMaxDurationMonths)
	}
	if m := StageTaxTreatment(RegimeANAPEC, 2024).IRMaxDurationMonths; m != 24 {
		t.Fatalf("pre-2025 duration should be 24 months, got %d", m)
	}
	if !rule.IRExemptionLostIfAboveCeiling {
		t.Fatal("ANAPEC: whole exemption expected lost above ceiling (à confirmer)")
	}
	if rule.CNSSApplicable {
		t.Fatal("ANAPEC stagiaire not expected CNSS-affiliated (à confirmer)")
	}
}

func TestDurationDays(t *testing.T) {
	s := StageConvention{StartDate: "2026-01-01", EndDate: "2026-01-31"}
	days, ok := s.DurationDays()
	if !ok || days != 31 {
		t.Fatalf("got %d ok=%v, want 31 true", days, ok)
	}
	if _, ok := (StageConvention{StartDate: "2026-02-01", EndDate: "2026-01-01"}).DurationDays(); ok {
		t.Fatal("end before start should be ok=false")
	}
	if _, ok := (StageConvention{StartDate: "nope"}).DurationDays(); ok {
		t.Fatal("bad date should be ok=false")
	}
	months, ok := (StageConvention{StartDate: "2026-01-01", EndDate: "2026-07-01"}).DurationMonths()
	if !ok || months != 6 {
		t.Fatalf("months=%d ok=%v, want 6 true", months, ok)
	}
}

func TestValidateBlocksOnlyStructuralFields(t *testing.T) {
	issues := ValidateForSave(Talent{Kind: "bogus", Status: "weird"})
	blocking := payroll.BlockingIssues(issues)
	if len(blocking) != 2 {
		t.Fatalf("expected 2 blocking issues (kind, status), got %d: %+v", len(blocking), blocking)
	}
}

func TestValidateIdentityAndStageAreWarnings(t *testing.T) {
	// A stagiaire with a bad CNSS, no convention, and a bad email: all warnings.
	tal := Talent{
		Kind:   KindStagiaire,
		Status: StatusActive,
		CNSS:   "12", // too short
		Email:  "not-an-email",
	}
	issues := ValidateForSave(tal)
	if n := len(payroll.BlockingIssues(issues)); n != 0 {
		t.Fatalf("expected no blocking issues, got %d: %+v", n, payroll.BlockingIssues(issues))
	}
	if !hasField(issues, "stage") {
		t.Error("a stagiaire without a convention should warn on stage")
	}
	if !hasField(issues, "cnss") || !hasField(issues, "email") {
		t.Errorf("expected cnss and email warnings: %+v", issues)
	}
}

func TestValidateANAPECNeedsNumber(t *testing.T) {
	tal := Talent{
		Kind: KindStagiaire, Status: StatusActive,
		Stage: &StageConvention{Regime: RegimeANAPEC, StartDate: "2026-01-01", EndDate: "2026-12-31"},
	}
	if !hasField(ValidateForSave(tal), "stage.anapecNumber") {
		t.Error("ANAPEC regime without a number should warn")
	}
}

func TestToEmployeeDraftMapsIdentityNotIndemnite(t *testing.T) {
	tal := Talent{
		ID: "abc", Kind: KindStagiaire, Status: StatusActive,
		FirstName: "Sara", LastName: "Bennani", CIN: "AB123456",
		Nationality: "Marocaine", SiteID: "AGADIR", JobTitle: "Développeuse",
		PersonUID: "uid-1",
		Stage:     &StageConvention{Regime: RegimeANAPEC, StartDate: "2026-01-01", IndemniteMonthlyCentimes: 450_000},
	}
	emp, err := tal.ToEmployeeDraft(UpgradeInput{
		Matricule: "E-001", HireDate: "2026-07-01", ContractType: "CDI", GrossCentimes: 700_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if emp.ID != "E-001" || emp.HireDate != "2026-07-01" || emp.ContractType != "CDI" {
		t.Fatalf("employment terms not taken from input: %+v", emp)
	}
	if emp.GrossCentimes != 700_000 {
		t.Fatalf("gross should come from input, got %d", emp.GrossCentimes)
	}
	// The indemnité (450000) must NOT leak into the salary, and the stage start
	// must NOT become the hire date.
	if emp.GrossCentimes == tal.Stage.IndemniteMonthlyCentimes {
		t.Fatal("indemnité de stage must not be mapped to the salary")
	}
	if emp.HireDate == tal.Stage.StartDate {
		t.Fatal("stage start must not be mapped to the hire date")
	}
	if emp.CIN != "AB123456" || emp.SiteID != "AGADIR" || emp.PersonUID != "uid-1" {
		t.Fatalf("identity/person not carried: %+v", emp)
	}
	// The draft must have no blocking payroll issues (valid matricule + gross > 0).
	if n := len(payroll.BlockingIssues(payroll.ValidateForSave(emp))); n != 0 {
		t.Fatalf("draft has blocking issues: %+v", payroll.BlockingIssues(payroll.ValidateForSave(emp)))
	}
}

func TestToEmployeeDraftGuards(t *testing.T) {
	if _, err := (Talent{Status: StatusConverted}).ToEmployeeDraft(UpgradeInput{Matricule: "X"}); err != ErrAlreadyConverted {
		t.Errorf("converted talent should be refused, got %v", err)
	}
	if _, err := (Talent{ConvertedEmployeeID: "E-1"}).ToEmployeeDraft(UpgradeInput{Matricule: "X"}); err != ErrAlreadyConverted {
		t.Errorf("already-linked talent should be refused, got %v", err)
	}
	if _, err := (Talent{}).ToEmployeeDraft(UpgradeInput{}); err != ErrMatriculeRequired {
		t.Errorf("missing matricule should be refused, got %v", err)
	}
}

func hasField(issues []payroll.ValidationIssue, field string) bool {
	for _, i := range issues {
		if i.Field == field {
			return true
		}
	}
	return false
}

// LF 2027 (loi n° 60.26, BO 7568 bis, art. 57-16° and application rule 8):
// 8 000 MAD/month for conventions concluded from 2027-01-01, 6 000 before.
func TestStageCeilingFollowsConventionDate(t *testing.T) {
	cases := map[string]int64{
		"2026-12-31": 600_000, "2027-01-01": 800_000, "2027-06-15": 800_000, "": 600_000, "bad": 600_000,
	}
	for start, want := range cases {
		if got := StageTaxTreatmentForConvention(RegimeANAPEC, 2027, start).IRMonthlyCeilingCentimes; got != want {
			t.Errorf("convention %q: ceiling %d, want %d", start, got, want)
		}
	}
	if rule := StageTaxTreatmentForConvention(RegimeAcademic, 2027, "2027-02-01"); rule.IRMonthlyCeilingCentimes != 0 {
		t.Fatalf("academic stage has no known ceiling: %+v", rule)
	}
}
