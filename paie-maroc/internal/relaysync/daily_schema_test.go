package relaysync

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// Daily pay and the prime d'ancienneté choice are version-4 fields of the
// employee records, the company default a version-4 field of settings.save:
// stamped in Ext so an older poste sets them aside instead of refusing.
func TestSchemaDailySeniorityStamped(t *testing.T) {
	employee := baseEmployee()
	employee.DailyPaid, employee.DailyRateCentimes, employee.SeniorityMode = true, 15_000, payroll.SeniorityOff
	for kind, data := range map[string]any{
		KindEmployeeSave:       employee,
		KindPeriodEmployeeSave: PeriodEmployee{Period: "2026-11", Employee: employee},
	} {
		change, err := NewChange(kind, "SITE-01", data)
		if err != nil {
			t.Fatal(err)
		}
		stampSchema(&change)
		for _, field := range []string{"dailyPaid", "dailyRateCentimes", "seniorityMode", "seniorityOff"} {
			if change.Ext[field] != 4 {
				t.Fatalf("%s: Ext = %v, want %s at 4", kind, change.Ext, field)
			}
		}
		if fault := CheckChange(wire(t, change)); fault != nil {
			t.Fatalf("%s refused: %v", kind, fault)
		}
	}
	settings, err := NewChange(KindSettingsSave, "*", map[string]any{"name": "Riad", "seniorityBonusOff": true})
	if err != nil {
		t.Fatal(err)
	}
	stampSchema(&settings)
	if settings.SV != SchemaVersion || settings.Ext["seniorityBonusOff"] != 4 {
		t.Fatalf("settings stamp: sv %d ext %v", settings.SV, settings.Ext)
	}
	// What a version-3 poste does with it: the declared field is set aside
	// (simulated one version up: same code path).
	future := wire(t, settings)
	future.SV = SchemaVersion + 1
	var top map[string]any
	_ = json.Unmarshal(future.Data, &top)
	top["seniorityFuture"] = true
	future.Data, _ = json.Marshal(top)
	future.Ext = map[string]int{"seniorityFuture": SchemaVersion + 1}
	if fault := CheckChange(future); fault != nil {
		t.Fatalf("declared settings field refused: %v", fault)
	}
}

// A save from an older poste (models 3, 2, 1 and 0.5.x without SV) never
// wipes daily pay or the fiche's seniority choice, and its own edit applies.
func TestOlderModelSaveKeepsDailyAndSeniority(t *testing.T) {
	for _, sv := range []int{3, 2, 0} {
		a, b := newMergePoste(t, "kid-a", InstallMain), newMergePoste(t, "kid-b", InstallClone)
		start := baseEmployee()
		start.DailyPaid, start.DailyRateCentimes, start.SeniorityMode = true, 15_000, payroll.SeniorityOff
		start.GrossCentimes = 0
		b.receive(t, a.member, a.saveEmployee(t, t0, start))
		if got, _ := b.employee(t, "EMP-0001"); !got.DailyPaid || got.DailyRateCentimes != 15_000 || got.SeniorityMode != payroll.SeniorityOff || !got.SeniorityOff {
			t.Fatalf("sv %d create: %+v", sv, got)
		}
		older := baseEmployee() // an older poste holds none of the v4 fields
		older.FirstName = "Yassine"
		legacy, err := NewChange(KindEmployeeSave, "SITE-01", older)
		if err != nil {
			t.Fatal(err)
		}
		legacy.SV, legacy.At = sv, t0+4000
		if sv > 0 {
			legacy.Fields = map[string]int64{"firstName": t0 + 4000, "dailyPaid": t0 + 4000, "dailyRateCentimes": t0 + 4000,
				"seniorityMode": t0 + 4000, "seniorityOff": t0 + 4000}
		}
		b.receive(t, a.member, wire(t, legacy))
		got, _ := b.employee(t, "EMP-0001")
		if !got.DailyPaid || got.DailyRateCentimes != 15_000 || got.SeniorityMode != payroll.SeniorityOff || !got.SeniorityOff {
			t.Fatalf("sv %d: an older poste's save wiped the v4 fields: %+v", sv, got)
		}
		if got.FirstName != "Yassine" {
			t.Fatalf("sv %d: older save not applied: %q", sv, got.FirstName)
		}
	}
}

// An older poste's settings save never turns the company default back on.
func TestOlderModelSettingsKeepSeniorityDefault(t *testing.T) {
	ctx := context.Background()
	for _, sv := range []int{3, 0} {
		a, b := newMergePoste(t, "kid-a", InstallMain), newMergePoste(t, "kid-b", InstallClone)
		settings, _ := a.db.GetCompanySettings(ctx)
		settings.SeniorityBonusOff = true
		saved, err := a.db.SaveCompanySettings(ctx, settings)
		if err != nil {
			t.Fatal(err)
		}
		change, _ := NewChange(KindSettingsSave, "*", saved)
		b.receive(t, a.member, a.emit(t, t0, change)...)
		if got, _ := b.db.GetCompanySettings(ctx); !got.SeniorityBonusOff {
			t.Fatalf("sv %d: default not received", sv)
		}
		older := saved
		older.SeniorityBonusOff = false // absent from the older poste's record
		older.City = "Agadir"
		legacy, _ := NewChange(KindSettingsSave, "*", older)
		legacy.SV, legacy.At = sv, t0+4000
		if sv > 0 {
			legacy.Fields = map[string]int64{"city": t0 + 4000, "seniorityBonusOff": t0 + 4000}
		}
		b.receive(t, a.member, wire(t, legacy))
		got, _ := b.db.GetCompanySettings(ctx)
		if !got.SeniorityBonusOff || got.City != "Agadir" {
			t.Fatalf("sv %d: off %v city %q", sv, got.SeniorityBonusOff, got.City)
		}
	}
}

// The resolved value is left out of the digest (each poste resolves it with
// its own setting); the fiche's choice is compared.
func TestDigestLeavesResolvedSeniorityOut(t *testing.T) {
	plain := baseEmployee()
	resolved := plain
	resolved.SeniorityOff = true
	h1, err := hashRecord(aeEmployee, plain)
	if err != nil {
		t.Fatal(err)
	}
	h2, _ := hashRecord(aeEmployee, resolved)
	if h1 != h2 {
		t.Fatal("seniorityOff changed the employee digest")
	}
	chosen := plain
	chosen.SeniorityMode = payroll.SeniorityOff
	if h3, _ := hashRecord(aeEmployee, chosen); h3 == h1 {
		t.Fatal("seniorityMode must be compared")
	}
	p1, _ := hashRecord(aePeriodEmployee, PeriodEmployee{Period: "2026-11", Employee: plain})
	p2, _ := hashRecord(aePeriodEmployee, PeriodEmployee{Period: "2026-11", Employee: resolved})
	if p1 != p2 {
		t.Fatal("seniorityOff changed the month-employee digest")
	}
}
