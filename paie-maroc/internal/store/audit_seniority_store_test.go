package store_test

import (
	"context"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// The stored gross of a save uses the prime d'ancienneté choice the profile
// ends up with: fiche « on » wins over a stale seniorityOff:true, and a
// fiche following the company (default off) is computed without it even
// when the edited record still carries seniorityOff false.
func TestSaveGrossUsesResolvedSeniority(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openStore(t)
	settings, _ := db.GetCompanySettings(ctx)
	settings.SeniorityBonusOff = true
	if _, err := db.SaveCompanySettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	on := seniorStoreEmployee("EMP-A01", "168764720")
	on.SeniorityMode, on.SeniorityOff = payroll.SeniorityOn, true // stale resolved value
	inherit := seniorStoreEmployee("EMP-A02", "123456789")
	inherit.SeniorityOff = false // stale: the company default is off
	for _, e := range []payroll.Employee{on, inherit} {
		if err := db.Upsert(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	withBonus, _ := payroll.Calculate(seniorStoreEmployee("X", "168764720"))
	if withBonus.SeniorityBonus == 0 {
		t.Fatal("expected a legal bonus")
	}
	got, _ := db.GetEmployee(ctx, "EMP-A01")
	if got.SeniorityOff || got.GrossCentimes != withBonus.Employee.GrossCentimes {
		t.Fatalf("mode on: off %v gross %d, want %d", got.SeniorityOff, got.GrossCentimes, withBonus.Employee.GrossCentimes)
	}
	got, _ = db.GetEmployee(ctx, "EMP-A02")
	if want := withBonus.Employee.GrossCentimes - withBonus.SeniorityBonus; !got.SeniorityOff || got.GrossCentimes != want {
		t.Fatalf("inherit (company off): off %v gross %d, want %d", got.SeniorityOff, got.GrossCentimes, want)
	}
	// Same on a numbered create (CreateEmployee) and a relay apply.
	created := seniorStoreEmployee("EMP-A03", "")
	created.CIN, created.SeniorityMode, created.SeniorityOff = "BE998877", payroll.SeniorityOn, true
	if got, err := db.CreateEmployee(ctx, created); err != nil || got.GrossCentimes != withBonus.Employee.GrossCentimes {
		t.Fatalf("create, mode on: gross %d (%v), want %d", got.GrossCentimes, err, withBonus.Employee.GrossCentimes)
	}
	remote := seniorStoreEmployee("EMP-A04", "")
	remote.CIN, remote.SeniorityMode, remote.SeniorityOff = "BE998866", payroll.SeniorityOn, true
	if err := db.ApplyRemoteEmployee(ctx, remote, "kid-x"); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetEmployee(ctx, "EMP-A04"); got.GrossCentimes != withBonus.Employee.GrossCentimes {
		t.Fatalf("remote apply, mode on: gross %d, want %d", got.GrossCentimes, withBonus.Employee.GrossCentimes)
	}
	without := withBonus.Employee.GrossCentimes - withBonus.SeniorityBonus
	inheritCreated := seniorStoreEmployee("EMP-A05", "")
	inheritCreated.CIN = "BE998855" // follows the company (off); stale seniorityOff false
	if got, err := db.CreateEmployee(ctx, inheritCreated); err != nil || got.GrossCentimes != without {
		t.Fatalf("create, inherit: gross %d (%v), want %d", got.GrossCentimes, err, without)
	}
	inheritRemote := seniorStoreEmployee("EMP-A06", "")
	inheritRemote.CIN = "BE998844"
	if err := db.ApplyRemoteEmployee(ctx, inheritRemote, "kid-x"); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetEmployee(ctx, "EMP-A06"); got.GrossCentimes != without {
		t.Fatalf("remote apply, inherit: gross %d, want %d", got.GrossCentimes, without)
	}
	// Same in a month (SavePeriodEmployee).
	if _, err := db.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-09"}); err != nil {
		t.Fatal(err)
	}
	row, _ := db.GetPeriodEmployee(ctx, "2026-09", "EMP-A01")
	row.SeniorityOff = true
	if err := db.SavePeriodEmployee(ctx, "2026-09", row); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetEmployee(ctx, "EMP-A01"); got.GrossCentimes != withBonus.Employee.GrossCentimes {
		t.Fatalf("month save, mode on: gross %d, want %d", got.GrossCentimes, withBonus.Employee.GrossCentimes)
	}
}
