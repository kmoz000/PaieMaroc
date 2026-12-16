package payroll_test

import (
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// warningOn reports whether the issues carry a non-blocking warning on field.
func warningOn(issues []payroll.ValidationIssue, field string) bool {
	for _, issue := range issues {
		if issue.Field == field && issue.Severity == payroll.SeverityWarning {
			return true
		}
	}
	return false
}

// Odd-but-reasonable data saves: ValidateForSave classifies it as a warning and
// BlockingIssues (what the save path refuses on) stays empty.
func TestOddDataSavesWithWarning(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		mutate   func(*payroll.Employee)
		wantWarn string // "" means: no warning expected, just no block
	}{
		{"below-SMIG full month", func(e *payroll.Employee) { e.GrossCentimes = 300_000 }, "grossCentimes"},
		{"more than 26 days", func(e *payroll.Employee) { e.DaysWorked = 28 }, "daysWorked"},
		{"missing CNSS (new entrant)", func(e *payroll.Employee) { e.CNSS = "" }, ""},
		{"missing RIB (cash pay)", func(e *payroll.Employee) { e.RIB = "" }, ""},
		{"odd phone", func(e *payroll.Employee) { e.Phone = "0412345678" }, "phone"},
		{"wrong RIB key", func(e *payroll.Employee) { e.RIB = "011780000012345678901297" }, "rib"},
	}
	for _, tc := range cases {
		employee := validEmployee(800_000)
		tc.mutate(&employee)
		issues := payroll.ValidateForSave(employee)
		if blocking := payroll.BlockingIssues(issues); len(blocking) != 0 {
			t.Errorf("%s: blocked the save: %+v", tc.name, blocking)
		}
		if tc.wantWarn != "" && !warningOn(issues, tc.wantWarn) {
			t.Errorf("%s: want warning on %q, got %+v", tc.name, tc.wantWarn, issues)
		}
	}
}

// Corrupting text is sanitized (not blocked): control characters are stripped
// and over-length text is truncated, each leaving a warning.
func TestSanitizeStripsAndTruncates(t *testing.T) {
	t.Parallel()
	employee := validEmployee(800_000)
	employee.FirstName = "Na\x07dia"
	employee.LastName = strings.Repeat("A", 81)
	employee.JobTitle = "Guide\x00"

	clean, warnings := payroll.Sanitize(employee)
	if clean.FirstName != "Nadia" {
		t.Errorf("control char not stripped: %q", clean.FirstName)
	}
	if n := len([]rune(clean.LastName)); n != 80 {
		t.Errorf("over-length name not truncated: %d runes", n)
	}
	if clean.JobTitle != "Guide" {
		t.Errorf("control char not stripped from jobTitle: %q", clean.JobTitle)
	}
	for _, field := range []string{"firstName", "lastName", "jobTitle"} {
		if !warningOn(warnings, field) {
			t.Errorf("no warning for sanitized field %q: %+v", field, warnings)
		}
	}
	// The sanitized record passes the save-time checks without an error.
	if blocking := payroll.BlockingIssues(payroll.ValidateForSave(clean)); len(blocking) != 0 {
		t.Errorf("sanitized record still blocked: %+v", blocking)
	}
}

// A genuinely corrupting issue still blocks, even once the text is sanitized.
func TestErrorSeverityStillBlocks(t *testing.T) {
	t.Parallel()
	blocked := []struct {
		name   string
		mutate func(*payroll.Employee)
		field  string
	}{
		{"missing first name", func(e *payroll.Employee) { e.FirstName = "" }, "firstName"},
		{"negative advance", func(e *payroll.Employee) { e.AdvanceCentimes = -1 }, "advanceCentimes"},
		{"zero gross", func(e *payroll.Employee) { e.GrossCentimes = 0 }, "grossCentimes"},
		{"malformed CNSS", func(e *payroll.Employee) { e.CNSS = "1234" }, "cnss"},
	}
	for _, tc := range blocked {
		employee := validEmployee(800_000)
		tc.mutate(&employee)
		blocking := payroll.BlockingIssues(payroll.ValidateForSave(employee))
		if len(blocking) == 0 || blocking[0].Severity != payroll.SeverityError {
			t.Errorf("%s: want a blocking error on %q, got %+v", tc.name, tc.field, blocking)
		}
	}

	// A record that has both a sanitizable warning and a real error still blocks.
	employee := validEmployee(0) // zero gross is an Error
	employee.FirstName = "Ok\x07ay"
	clean, warnings := payroll.Sanitize(employee)
	if !warningOn(warnings, "firstName") {
		t.Fatalf("expected a sanitize warning: %+v", warnings)
	}
	if blocking := payroll.BlockingIssues(payroll.ValidateForSave(clean)); len(blocking) == 0 {
		t.Fatalf("sanitized record with a zero gross must still block")
	}
}
