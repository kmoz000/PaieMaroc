package main

import (
	"context"
	"errors"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestFormEditWritesOnlyTheFieldsChangedInTheForm(t *testing.T) {
	base := payroll.Employee{ID: "E1", LastName: "Idrissi", Phone: "0600000000", GrossCentimes: 800_000}
	form := base
	form.Phone, form.JobTitle = "", "Chef"
	current := base
	current.GrossCentimes = 950_000 // changed meanwhile elsewhere
	var merged payroll.Employee
	edited, err := formEdit(base, form, current, &merged)
	if err != nil {
		t.Fatal(err)
	}
	if len(edited) != 2 || edited[0] != "jobTitle" || edited[1] != "phone" {
		t.Fatalf("edited %v", edited)
	}
	if merged.GrossCentimes != 950_000 || merged.Phone != "" || merged.JobTitle != "Chef" || merged.LastName != "Idrissi" {
		t.Fatalf("merged %+v", merged)
	}
	if edited, _ := formEdit(base, base, current, &merged); edited == nil || len(edited) != 0 {
		t.Fatalf("unchanged form: %v", edited)
	}
}

// B loads the fiche; A changes the salary and it reaches B; B changes only
// the phone from its stale form. Both postes end with A's salary and B's
// phone, and B's change claims the phone only.
func TestStaleFormSaveKeepsTheChangeReceivedMeanwhile(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, roomA := ownerTestApp(t)
	b, roomB := ownerTestApp(t)
	employee := payroll.Employee{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", DaysWorked: 26,
		GrossCentimes: 800_000, SiteID: "SITE-01", HireDate: "2024-01-01"}
	if _, err := a.SaveEmployee(employee); err != nil {
		t.Fatal(err)
	}
	memberA := relaysync.Member{Kid: a.relayEngine().Status(ctx).Kid, Label: "A", Role: relaysync.RoleOwner, Sites: "*"}
	memberB := relaysync.Member{Kid: b.relayEngine().Status(ctx).Kid, Label: "B", Role: relaysync.RoleAdmin, Kind: relaysync.InstallClone, Sites: "*"}
	deliver := func(to *App, author relaysync.Member, changes []relaysync.Change) {
		t.Helper()
		applier := relaysync.StoreApplier{Target: to.store, Self: func() string { return to.relayEngine().Status(ctx).Kid }}
		for _, change := range changes {
			if err := applier.Apply(ctx, author, change); err != nil {
				t.Fatal(err)
			}
		}
	}
	sent := 0
	fromA := func() []relaysync.Change {
		all := outboxChanges(t, a, roomA)
		out := all[sent:]
		sent = len(all)
		return out
	}
	deliver(b, memberA, fromA())
	loaded, err := b.store.GetEmployee(ctx, "EMP-0001") // B's form opens
	if err != nil {
		t.Fatal(err)
	}
	onA, _ := a.store.GetEmployee(ctx, "EMP-0001")
	onA.GrossCentimes = 950_000
	if _, err := a.SaveEmployee(onA); err != nil {
		t.Fatal(err)
	}
	deliver(b, memberA, fromA())
	form := loaded
	form.Phone = "0612345678"
	if _, err := b.SaveEmployeeEdit(loaded, form); err != nil {
		t.Fatal(err)
	}
	fromB := outboxChanges(t, b, roomB)
	last := fromB[len(fromB)-1]
	if last.Kind != relaysync.KindEmployeeSave || len(last.Fields) != 1 || last.Fields["phone"] == 0 {
		t.Fatalf("B's change claims %v (the phone only)", last.Fields)
	}
	deliver(a, memberB, []relaysync.Change{last})
	for name, db := range map[string]*store.Store{"A": a.store, "B": b.store} {
		got, _ := db.GetEmployee(ctx, "EMP-0001")
		if got.GrossCentimes != 950_000 || got.Phone != "0612345678" {
			t.Fatalf("%s: salary %d phone %q (A's salary and B's phone must both stay)", name, got.GrossCentimes, got.Phone)
		}
	}
}

// A settings form saved stale keeps the field another poste changed.
func TestStaleSettingsFormKeepsOtherFields(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	app, room := ownerTestApp(t)
	loaded, err := app.store.GetCompanySettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	current := loaded
	current.City = "Fès" // received meanwhile
	if _, err := app.store.SaveCompanySettings(ctx, current); err != nil {
		t.Fatal(err)
	}
	form := loaded
	form.Address = "12 avenue Hassan II"
	saved, err := app.SaveCompanySettingsEdit(loaded, form)
	if err != nil || saved.City != "Fès" || saved.Address != "12 avenue Hassan II" {
		t.Fatalf("saved %q %q %v", saved.City, saved.Address, err)
	}
	changes := outboxChanges(t, app, room)
	last := changes[len(changes)-1]
	if len(last.Fields) != 1 || last.Fields["address"] == 0 {
		t.Fatalf("settings change claims %v", last.Fields)
	}
}

// A read error of the stored fiche is returned, never turned into a
// whole-record save.
func TestSaveEmployeeEditReturnsATransientReadError(t *testing.T) {
	ctx := context.Background()
	app, room := ownerTestApp(t)
	employee := payroll.Employee{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", DaysWorked: 26,
		GrossCentimes: 800_000, SiteID: "SITE-01", HireDate: "2024-01-01"}
	if _, err := app.SaveEmployee(employee); err != nil {
		t.Fatal(err)
	}
	queued := len(outboxChanges(t, app, room))
	original := employeeForEdit
	t.Cleanup(func() { employeeForEdit = original })
	employeeForEdit = func(context.Context, *store.Store, string) (payroll.Employee, error) {
		return payroll.Employee{}, errors.New("lecture salarié: connexion interrompue")
	}
	form := employee
	form.JobTitle = "Chef"
	if _, err := app.SaveEmployeeEdit(employee, form); err == nil {
		t.Fatal("transient read error turned into a save")
	}
	if got, _ := app.store.GetEmployee(ctx, "EMP-0001"); got.JobTitle != "" {
		t.Fatalf("saved anyway: %q", got.JobTitle)
	}
	if n := len(outboxChanges(t, app, room)); n != queued {
		t.Fatalf("queued %d changes after a refused save", n-queued)
	}
	// A definite not-found (new fiche) still saves.
	employeeForEdit = func(context.Context, *store.Store, string) (payroll.Employee, error) {
		return payroll.Employee{}, store.ErrEmployeeNotFound
	}
	if _, err := app.SaveEmployeeEdit(employee, form); err != nil {
		t.Fatal(err)
	}
}
