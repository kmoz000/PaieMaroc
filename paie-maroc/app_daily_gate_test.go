package main

import (
	"context"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// The v4 gate: a 0.5.33/0.5.34 poste (model 2 or 3) still allows hourly pay
// and half days but blocks daily pay and the prime d'ancienneté off.
func TestDailyPayGateVersion4(t *testing.T) {
	t.Parallel()
	self := store.RelayPoste{Kid: "k-self", Label: "Siège", Status: relaysync.StatusActive}
	v3 := store.RelayPoste{Kid: "k-v3", Label: "Agadir", Status: relaysync.StatusActive}
	v4 := store.RelayPoste{Kid: "k-v4", Label: "Fès", Status: relaysync.StatusActive}
	gate := hourlyPayGate("room-1", "k-self", groupPostes(map[string]int{"k-v3": 3, "k-v4": 4}, self, v3, v4))
	if gate.Blocked || !gate.DailyBlocked || strings.Join(gate.DailyPostes, ",") != "Agadir" {
		t.Fatalf("v3 poste in the group: %+v", gate)
	}
	if gate := hourlyPayGate("room-1", "k-self", groupPostes(map[string]int{"k-v3": 4, "k-v4": 4}, self, v3, v4)); gate.DailyBlocked {
		t.Fatalf("every poste on v4, still blocked: %+v", gate)
	}
	if gate := hourlyPayGate("", "k-self", store.RelayPostes{}); gate.DailyBlocked {
		t.Fatalf("no group blocked: %+v", gate)
	}
	if gate := hourlyPayGate("room-1", "k-self", store.RelayPostes{}); !gate.DailyBlocked {
		t.Fatalf("unread list allowed: %+v", gate)
	}
}

// While blocked: no new daily employee, no new « Non appliquée », no
// company default off; what is already set is kept; open: allowed.
func TestDailyChoicesRefusedWhileBlocked(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	blocked := HourlyPayStatus{DailyBlocked: true, DailyPostes: []string{"Agadir"}}
	daily := payroll.Employee{ID: "EMP-0001", FirstName: "Sara", LastName: "Amrani", DaysWorked: 20,
		DailyPaid: true, DailyRateCentimes: 15_000, SiteID: "SITE-01"}
	if err := app.refuseNewHourlyPayWith(ctx, daily, blocked); err == nil || !strings.Contains(err.Error(), "Agadir") {
		t.Fatalf("new daily employee accepted while blocked: %v", err)
	}
	if err := app.refuseNewHourlyPayWith(ctx, daily, HourlyPayStatus{}); err != nil {
		t.Fatalf("refused while open: %v", err)
	}
	if _, err := app.SaveEmployee(daily); err != nil {
		t.Fatal(err)
	}
	daily.DailyRateCentimes = 16_000
	if err := app.refuseNewHourlyPayWith(ctx, daily, blocked); err != nil {
		t.Fatalf("already-daily employee refused: %v", err)
	}
	daily.SeniorityMode = payroll.SeniorityOff
	if err := app.refuseNewHourlyPayWith(ctx, daily, blocked); err == nil || !strings.HasPrefix(err.Error(), "seniorityMode:") {
		t.Fatalf("new « Non appliquée » accepted while blocked: %v", err)
	}
	daily.SeniorityMode = "OFF " // MCP spelling: normalised before the gate
	if err := app.refuseNewHourlyPayWith(ctx, daily, blocked); err == nil {
		t.Fatal("« OFF » accepted while blocked")
	}
	daily.SeniorityMode = payroll.SeniorityOn // an older poste drops it too
	if err := app.refuseNewHourlyPayWith(ctx, daily, blocked); err == nil {
		t.Fatal("« Appliquée » accepted while blocked")
	}
	daily.SeniorityMode = ""
	if err := app.refuseNewHourlyPayWith(ctx, daily, blocked); err != nil {
		t.Fatalf("« Selon les paramètres » refused: %v", err)
	}
	settings := store.CompanySettings{SeniorityBonusOff: true}
	if err := app.refuseSeniorityDefaultOffWith(ctx, settings, blocked); err == nil || !strings.HasPrefix(err.Error(), "seniorityBonusOff:") {
		t.Fatalf("company default off accepted while blocked: %v", err)
	}
	if err := app.refuseSeniorityDefaultOffWith(ctx, settings, HourlyPayStatus{}); err != nil {
		t.Fatalf("refused while open: %v", err)
	}
	current, _ := app.store.GetCompanySettings(ctx)
	current.SeniorityBonusOff = true
	if _, err := app.store.SaveCompanySettings(ctx, current); err != nil {
		t.Fatal(err)
	}
	if err := app.refuseSeniorityDefaultOffWith(ctx, current, blocked); err != nil {
		t.Fatalf("default already off refused: %v", err)
	}
}
