package main

import (
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// An HR document is valued with the rules of its subject month, never the
// day it is printed: a December 2026 exit issued in January 2027 keeps 2026.
func TestHRDocumentPeriodFollowsExitNotToday(t *testing.T) {
	t.Parallel()
	january := time.Date(2027, 1, 12, 10, 0, 0, 0, time.UTC)
	leaver := payroll.Employee{ID: "E1", ExitDate: "2026-12-31"}
	for name, tc := range map[string]struct {
		input HRDocumentInput
		want  string
	}{
		"exit date":       {HRDocumentInput{Kind: "stc", ExitDate: "2026-12-31", IssueDate: "2027-01-12"}, "2026-12"},
		"stc exit date":   {HRDocumentInput{Kind: "stc", IssueDate: "2027-01-12", STC: &hrdocs.STCInput{ExitDate: "2026-12-20"}}, "2026-12"},
		"stc master exit": {HRDocumentInput{Kind: "stc", IssueDate: "2027-01-12", STC: &hrdocs.STCInput{}}, "2026-12"},
		"issue date":      {HRDocumentInput{Kind: "attestation", IssueDate: "2026-11-30"}, "2026-11"},
		"nothing: today":  {HRDocumentInput{Kind: "attestation"}, "2027-01"},
		"malformed dates": {HRDocumentInput{Kind: "attestation", ExitDate: "31/12/2026", IssueDate: "x"}, "2027-01"},
	} {
		if got := hrDocumentPeriod(tc.input, leaver, january); got != tc.want {
			t.Errorf("%s: period %s, want %s", name, got, tc.want)
		}
	}
	employee := payroll.Employee{ID: "E1", FirstName: "A", LastName: "B", DaysWorked: 26, GrossCentimes: 1_000_000,
		Period: hrDocumentPeriod(HRDocumentInput{ExitDate: "2026-12-31"}, leaver, january)}
	result, err := payroll.Calculate(employee)
	if err != nil || result.RulesID != "MA-2026-01-01" {
		t.Fatalf("STC valued with %s (%v), want MA-2026-01-01", result.RulesID, err)
	}
}
