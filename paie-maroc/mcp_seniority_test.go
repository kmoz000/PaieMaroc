package main

import (
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Pay items saved by this version always carry « soumis ancienneté »: MCP
// (through App.SavePeriodEmployee) sends items without the flag, the month
// stores the item-type default and pays the prime in the seniority base.
func TestMCPSavePeriodEmployeeWritesSeniorityDefault(t *testing.T) {
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.mcp", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	employee := payroll.Employee{ID: "EMP-001", FirstName: "Amine", LastName: "Alaoui", CIN: "AB123456", CNSS: "168764720",
		RIB: "011780000012345678901296", DaysWorked: 26, BaseSalaryCentimes: 500_000, HireDate: "2016-01-01"}
	if err := app.store.Upsert(app.ctx, employee); err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.CreatePeriod(app.ctx, store.CreatePeriodInput{Period: "2026-11"}); err != nil {
		t.Fatal(err)
	}
	port := freeTestPort(t)
	if status, err := app.SetMCPServer(true, port); err != nil || !status.Running {
		t.Fatalf("SetMCPServer: %+v %v", status, err)
	}
	t.Cleanup(app.stopMCP)
	key, err := app.CreateMCPKey(store.MCPKeyInput{Name: "complet", Scopes: []string{store.MCPScopeFull}})
	if err != nil {
		t.Fatal(err)
	}
	session, err := connectMCP(t, port, key.Secret, "")
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	month := map[string]any{"id": "EMP-001", "firstName": "Amine", "lastName": "Alaoui", "cin": "AB123456", "cnss": "168764720",
		"rib": "011780000012345678901296", "daysWorked": 26, "dependants": 0, "grossCentimes": 0, "exemptCentimes": 0,
		"advanceCentimes": 0, "baseSalaryCentimes": 500_000, "hireDate": "2016-01-01",
		"items": []map[string]any{
			{"code": "3010", "label": "Prime de rendement", "kind": "gain", "amountCentimes": 60_000, "taxable": true},
			{"code": "3040", "label": "Gratification", "kind": "gain", "amountCentimes": 40_000, "taxable": true},
		}}
	if text, isErr := callText(t, session, mcpToolName("SavePeriodEmployee"), map[string]any{"period": "2026-11", "employee": month}); isErr {
		t.Fatalf("save_period_employee: %s", text)
	}
	saved, err := app.store.GetPeriodEmployee(app.ctx, "2026-11", "EMP-001")
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Items) != 2 || saved.Items[0].Seniority == nil || !*saved.Items[0].Seniority ||
		saved.Items[1].Seniority == nil || *saved.Items[1].Seniority {
		t.Fatalf("stored items %+v", saved.Items)
	}
	result, err := payroll.Calculate(saved)
	if err != nil || result.SeniorityBonus != 56_000 {
		t.Fatalf("bonus %d (%v), want 56 000 (prime in, gratification out)", result.SeniorityBonus, err)
	}
	// A CSV import of the month (days, gross, advances) leaves the items and
	// their flags as they are: it never adds an unflagged item.
	csv := strings.Join([]string{
		"matricule;prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad;exonere_mad;avance_mad",
		"EMP-001;Amine;Alaoui;AB123456;168764720;011780000012345678901296;24;0;6000;0;300",
	}, "\n")
	stats, err := app.store.ImportCSVForPeriod(app.ctx, "2026-11", strings.NewReader(csv))
	if err != nil {
		t.Fatal(err)
	}
	if stats.Imported != 1 {
		t.Fatalf("import %+v", stats)
	}
	imported, err := app.store.GetPeriodEmployee(app.ctx, "2026-11", "EMP-001")
	if err != nil {
		t.Fatal(err)
	}
	if imported.DaysWorked != 24 || len(imported.Items) != 2 || imported.Items[0].Seniority == nil || !*imported.Items[0].Seniority {
		t.Fatalf("after CSV import: days %d items %+v", imported.DaysWorked, imported.Items)
	}
}
