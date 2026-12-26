package payroll

import (
	"testing"
	"time"
)

// The fiche's choice wins over a stale resolved SeniorityOff: « on » applies
// the bonus even when the company default (off) left seniorityOff true.
func TestSeniorityModeOnWinsOverStaleOff(t *testing.T) {
	e := Employee{ID: "S1", FirstName: "A", LastName: "B", Period: "2026-06", DaysWorked: 26,
		BaseSalaryCentimes: 400_000, HireDate: "2015-01-01", SeniorityMode: SeniorityOn, SeniorityOff: true}
	if e.SeniorityWaived() {
		t.Fatal("mode on with a stale seniorityOff: waived")
	}
	result, err := Calculate(e)
	if err != nil {
		t.Fatal(err)
	}
	if result.SeniorityBonus == 0 || result.SeniorityWaivedBP != 0 {
		t.Fatalf("mode on: bonus %d, waived %d", result.SeniorityBonus, result.SeniorityWaivedBP)
	}
	e.SeniorityMode = ""
	if !e.SeniorityWaived() {
		t.Fatal("inherit: the resolved seniorityOff applies")
	}
	e.SeniorityMode, e.SeniorityOff = SeniorityOff, false
	if !e.SeniorityWaived() {
		t.Fatal("mode off: not waived")
	}
}

// The waived warning only when the bonus would legally apply (rate > 0) and
// the engine computes it (not a typed gross).
func TestSeniorityWaivedWarningScope(t *testing.T) {
	ref := time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)
	senior := Employee{ID: "S2", FirstName: "A", LastName: "B", Period: "2026-06", DaysWorked: 26,
		BaseSalaryCentimes: 400_000, HireDate: "2015-01-01", SeniorityMode: SeniorityOff}
	if !SeniorityWaivedWarns(senior, ref) {
		t.Fatal("senior with base, waived: no warning")
	}
	junior := senior
	junior.HireDate = "2025-01-01"
	if SeniorityWaivedWarns(junior, ref) {
		t.Fatal("junior (rate 0): warned")
	}
	typed := senior
	typed.BaseSalaryCentimes, typed.GrossCentimes = 0, 400_000
	if SeniorityWaivedWarns(typed, ref) {
		t.Fatal("typed gross: warned")
	}
	hasWarning := func(e Employee) bool {
		for _, issue := range ValidateForSave(e) {
			if issue.Field == "seniorityMode" {
				return true
			}
		}
		return false
	}
	if !hasWarning(senior) || hasWarning(junior) || hasWarning(typed) {
		t.Fatalf("Warnings: senior %v junior %v typed %v", hasWarning(senior), hasWarning(junior), hasWarning(typed))
	}
	if r, _ := Calculate(typed); r.SeniorityWaivedBP != 0 {
		t.Fatalf("typed gross: SeniorityWaivedBP %d", r.SeniorityWaivedBP)
	}
}
