package main

import (
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/attendance"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// A v4 poste (0.5.35) would keep a deleted punch: the deletion waits for v5.
func TestPunchDeleteGateVersion5(t *testing.T) {
	t.Parallel()
	self := store.RelayPoste{Kid: "k-self", Label: "Siège", Status: relaysync.StatusActive}
	other := store.RelayPoste{Kid: "k-other", Label: "Agadir", Status: relaysync.StatusActive}
	if got := punchDeleteGate("room-1", "k-self", groupPostes(map[string]int{"k-other": 4}, self, other)); strings.Join(got, ",") != "Agadir" {
		t.Fatalf("v4 poste in the group: %v", got)
	}
	if got := punchDeleteGate("room-1", "k-self", groupPostes(map[string]int{"k-other": 5}, self, other)); len(got) != 0 {
		t.Fatalf("every poste on v5, still blocked: %v", got)
	}
	if got := punchDeleteGate("", "k-self", store.RelayPostes{}); len(got) != 0 {
		t.Fatalf("no group blocked: %v", got)
	}
	if got := punchDeleteGate("room-1", "k-self", store.RelayPostes{}); len(got) == 0 {
		t.Fatal("unread member list allowed the deletion")
	}
}

// Hello requests also run while only the deletion gate waits.
func TestPunchDeleteGateRequestsHellos(t *testing.T) {
	t.Parallel()
	if helloNeeded(HourlyPayStatus{}, nil) {
		t.Fatal("no gate waiting, hellos requested")
	}
	if !helloNeeded(HourlyPayStatus{}, []string{"Agadir"}) {
		t.Fatal("deletion gate waiting, no hello requested")
	}
}

// The app method: admin only, reason required, the punch leaves the journal.
func TestDeleteAttendancePunchApp(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	if err := app.DeleteAttendancePunch(1, "Doublon de saisie"); err == nil {
		t.Fatal("deletion without a session accepted")
	}
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SaveEmployee(payroll.Employee{ID: "EMP-0001", FirstName: "Sara", LastName: "Amrani", DaysWorked: 20,
		GrossCentimes: 400_000, SiteID: "SITE-01"}); err != nil {
		t.Fatal(err)
	}
	punch, err := app.SaveAttendancePunch(attendance.PunchInput{EmployeeID: "EMP-0001", OccurredAt: "2026-12-10T09:00:00Z",
		Direction: attendance.DirectionEntry, Verification: attendance.VerificationManual})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.DeleteAttendancePunch(punch.ID, "   ab "); err == nil || !strings.HasPrefix(err.Error(), "reason:") {
		t.Fatalf("short reason: %v", err)
	}
	if err := app.DeleteAttendancePunch(punch.ID, "Doublon de saisie"); err != nil {
		t.Fatal(err)
	}
	page, err := app.ListAttendancePunches(attendance.PunchFilter{})
	if err != nil || page.Total != 0 {
		t.Fatalf("journal after delete = %+v, %v", page, err)
	}
	history, err := app.ListAttendancePunchChanges(punch.ID)
	if err != nil || len(history) != 2 || history[0].Action != "delete" {
		t.Fatalf("history = %+v, %v", history, err)
	}
}
