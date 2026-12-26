package main

import (
	"context"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// « Aucun » rest day follows the model-v4 gate: refused while an older poste
// is in the group, kept when already set (with a notice), allowed when open;
// the CSV import gives new fiches « Aucun » only when open, and never
// changes a stored employee's rest day.
func TestRestDayNoneGate(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	blocked := HourlyPayStatus{DailyBlocked: true, DailyPostes: []string{"Agadir"}}
	e := payroll.Employee{ID: "EMP-0001", FirstName: "Sara", LastName: "Amrani", DaysWorked: 26, GrossCentimes: 500_000,
		SiteID: "SITE-01", RestDay: store.RestDayNone}
	if err := app.refuseNewHourlyPayWith(ctx, e, blocked); err == nil || !strings.Contains(err.Error(), "Agadir") || !strings.HasPrefix(err.Error(), "restDay") {
		t.Fatalf("new « Aucun » accepted while blocked: %v", err)
	}
	if err := app.refuseNewHourlyPayWith(ctx, e, HourlyPayStatus{}); err != nil {
		t.Fatalf("refused while open: %v", err)
	}
	if _, err := app.SaveEmployee(e); err != nil {
		t.Fatal(err)
	}
	if err := app.refuseNewHourlyPayWith(ctx, e, blocked); err != nil {
		t.Fatalf("already « Aucun » refused: %v", err)
	}
	sunday := e
	sunday.ID, sunday.RestDay, sunday.CIN = "EMP-0002", "", "BK654321"
	if err := app.refuseNewHourlyPayWith(ctx, sunday, blocked); err != nil {
		t.Fatalf("Sunday refused while blocked: %v", err)
	}
	if _, err := app.SaveEmployee(sunday); err != nil {
		t.Fatal(err)
	}
	if err := app.refuseNewHourlyPayWith(ctx, payroll.Employee{ID: "EMP-0002", RestDay: "AUC"}, blocked); err == nil {
		t.Fatal("switching a stored employee to « Aucun » accepted while blocked")
	}
	if list, err := app.store.RestDayNoneEmployees(ctx, nil); err != nil || strings.Join(list, ",") != "EMP-0001" {
		t.Fatalf("RestDayNoneEmployees = %v, %v", list, err)
	}
	// Import: new fiche « Aucun » when open, Sunday when gated; EMP-0002 unchanged.
	csv := "matricule;prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad\n" +
		"EMP-0002;Sara;Amrani;BK654321;;;26;0;5000\n" +
		"EMP-0010;Lina;Benjelloun;AB223456;;;26;0;5000\n"
	if _, err := app.store.ImportCSV(importGateContextWith(ctx, HourlyPayStatus{}), strings.NewReader(csv)); err != nil {
		t.Fatal(err)
	}
	gated := "matricule;prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad\n" +
		"EMP-0011;Omar;Haddad;BE223456;;;26;0;5000\n"
	if _, err := app.store.ImportCSV(importGateContextWith(ctx, blocked), strings.NewReader(gated)); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"EMP-0002": "", "EMP-0010": store.RestDayNone, "EMP-0011": ""} {
		if got, _ := app.store.GetEmployee(ctx, id); got.RestDay != want {
			t.Fatalf("%s rest day %q, want %q", id, got.RestDay, want)
		}
	}
}

// The model-v4 gate asks the group for hellos again (throttled by
// requestHellos), like the hourly gate with silent postes: an update hello
// missed here does not keep daily pay locked for hours.
func TestDailyGateRequestsHellos(t *testing.T) {
	t.Parallel()
	if gateNeedsHellos(HourlyPayStatus{}) {
		t.Fatal("open gate requests hellos")
	}
	if !gateNeedsHellos(HourlyPayStatus{DailyBlocked: true, DailyPostes: []string{"Agadir"}}) {
		t.Fatal("daily gate blocked by a v3 poste: no hello request")
	}
	if gateNeedsHellos(HourlyPayStatus{Blocked: true, Postes: []string{"Fès"}}) {
		t.Fatal("hourly gate without silent postes requests hellos")
	}
	if !gateNeedsHellos(HourlyPayStatus{Blocked: true, Postes: []string{"Fès"}, silent: 1}) {
		t.Fatal("silent poste: no hello request")
	}
}
