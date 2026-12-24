package relaysync

import (
	"encoding/json"
	"reflect"
	"testing"
)

// Half days and hourly pay are version-2 fields of employee.save and of the
// "employee" record of period.employee.save: stamped in Ext, accepted by the
// strict model and decoded back unchanged.
func TestSchemaHourlyHalfDayRoundTrip(t *testing.T) {
	employee := baseEmployee()
	employee.HalfDay, employee.HourlyPaid, employee.HourlyRateCentimes, employee.HoursWorked = true, true, 2_050, 150.5
	for kind, data := range map[string]any{
		KindEmployeeSave:       employee,
		KindPeriodEmployeeSave: PeriodEmployee{Period: "2026-11", Employee: employee},
	} {
		change, err := NewChange(kind, "SITE-01", data)
		if err != nil {
			t.Fatal(err)
		}
		stampSchema(&change)
		for _, field := range []string{"halfDay", "hourlyPaid", "hourlyRateCentimes", "hoursWorked"} {
			if change.Ext[field] != 2 {
				t.Fatalf("%s: Ext = %v, want %s at 2", kind, change.Ext, field)
			}
		}
		received := wire(t, change)
		if fault := CheckChange(received); fault != nil {
			t.Fatalf("%s refused: %v", kind, fault)
		}
		var got PeriodEmployee
		if kind == KindEmployeeSave {
			if err := json.Unmarshal(received.Data, &got.Employee); err != nil {
				t.Fatal(err)
			}
		} else if err := json.Unmarshal(received.Data, &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Employee, employee) {
			t.Fatalf("%s: decoded %+v, want %+v", kind, got.Employee, employee)
		}
	}
}

// A model newer than this one: its added fields are set aside, also inside
// the record container of period.employee.save.
func TestSchemaNewerNestedFieldSetAside(t *testing.T) {
	change := strictChange(t, KindPeriodEmployeeSave, PeriodEmployee{Period: "2026-11", Employee: baseEmployee()})
	var outer map[string]any
	_ = json.Unmarshal(change.Data, &outer)
	outer["employee"].(map[string]any)["futureField"] = 1
	change.Data, _ = json.Marshal(outer)
	change.SV = SchemaVersion + 1
	if fault := CheckChange(change); fault == nil || fault.Code != FaultSchemaTooNew {
		t.Fatalf("undeclared nested field: %v", fault)
	}
	change.Ext = map[string]int{"futureField": SchemaVersion + 1}
	if fault := CheckChange(change); fault != nil {
		t.Fatalf("declared nested field refused: %v", fault)
	}
}

// An older poste lists as emptied the fields it received but cannot hold:
// its save must not wipe the hourly pay held here, and its own edit applies.
func TestOlderModelSaveKeepsHourlyPay(t *testing.T) {
	a, b := newMergePoste(t, "kid-a", InstallMain), newMergePoste(t, "kid-b", InstallClone)
	start := baseEmployee()
	start.HourlyPaid, start.HourlyRateCentimes = true, 2_000
	b.receive(t, a.member, a.saveEmployee(t, t0, start))
	if got, _ := b.employee(t, "EMP-0001"); !got.HourlyPaid || got.HourlyRateCentimes != 2_000 {
		t.Fatalf("create: %+v", got)
	}
	older := baseEmployee() // what a version-1 poste holds: no hourly fields
	older.FirstName = "Yassine"
	legacy, err := NewChange(KindEmployeeSave, "SITE-01", older)
	if err != nil {
		t.Fatal(err)
	}
	legacy.SV, legacy.At = 1, t0+4000
	legacy.Fields = map[string]int64{"firstName": t0 + 4000, "hourlyPaid": t0 + 4000, "hourlyRateCentimes": t0 + 4000}
	b.receive(t, a.member, wire(t, legacy))
	got, _ := b.employee(t, "EMP-0001")
	if !got.HourlyPaid || got.HourlyRateCentimes != 2_000 {
		t.Fatalf("an older poste's save wiped the hourly pay: %v %d", got.HourlyPaid, got.HourlyRateCentimes)
	}
	if got.FirstName != "Yassine" {
		t.Fatalf("older save not applied: %q", got.FirstName)
	}
	// A current poste clearing the flag still clears it.
	cleared := got
	cleared.HourlyPaid, cleared.HourlyRateCentimes = false, 0
	b2 := a.saveEmployee(t, t0+8000, cleared)
	b2.SV = SchemaVersion // stamped by Engine.Enqueue
	b.receive(t, a.member, b2)
	if got, _ := b.employee(t, "EMP-0001"); got.HourlyPaid || got.HourlyRateCentimes != 0 {
		t.Fatalf("a current clear was ignored: %v %d", got.HourlyPaid, got.HourlyRateCentimes)
	}
}
