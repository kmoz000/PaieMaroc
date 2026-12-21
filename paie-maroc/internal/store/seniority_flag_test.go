package store

import (
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

const legacyItems = `{"items":[` +
	`{"code":"3010","label":"Prime de rendement","kind":"gain","amountCentimes":50000,"taxable":true},` +
	`{"code":"3040","label":"Gratification","kind":"gain","amountCentimes":20000,"taxable":true},` +
	`{"code":"5010","label":"Transport","kind":"gain","amountCentimes":30000,"taxable":false}]}`

func seniorityFlags(items []payroll.PayItem) []bool {
	out := []bool{}
	for _, item := range items {
		if item.Seniority == nil {
			return nil
		}
		out = append(out, *item.Seniority)
	}
	return out
}

// Open months: items saved without « soumis ancienneté » (before the flag, or
// by an older client, an import or MCP) stay out of the seniority base, as
// v0.5.29 computed them; a month being created writes the item-type default
// (applyVariablesJSON derive), and every flag is stored explicitly by the
// next save, so it travels with variables_json (relay, backups).
func TestSeniorityFlagMigratedFromItemType(t *testing.T) {
	t.Parallel()
	employee := payroll.Employee{ID: "E1"}
	decodePeriodEmployee(&employee, "2026-11", "", legacyItems, "")
	if got := seniorityFlags(employee.Items); len(got) != 3 || got[0] || got[1] || got[2] {
		t.Fatalf("unset flags must read false: %v", got)
	}
	created := payroll.Employee{ID: "E1"}
	applyVariablesJSON(&created, legacyItems, true)
	if got := seniorityFlags(created.Items); len(got) != 3 || !got[0] || got[1] || got[2] {
		t.Fatalf("new month flags %v", got)
	}
	encoded := encodeVariablesJSON(created)
	if strings.Count(encoded, `"seniority":true`) != 1 || strings.Count(encoded, `"seniority":false`) != 2 {
		t.Fatalf("encoded %s", encoded)
	}
	// An explicit choice survives the round trip.
	var again payroll.Employee
	again.ID = "E1"
	decodePeriodEmployee(&again, "2026-11", "", encoded, "")
	if got := seniorityFlags(again.Items); !got[0] || got[1] {
		t.Fatalf("explicit flags lost: %v", got)
	}
}

// Closed months: a payslip frozen before the flag keeps its amounts (items
// outside the seniority base); one frozen with flags keeps them.
func TestFrozenPayslipKeepsLegacySeniorityBase(t *testing.T) {
	t.Parallel()
	frozen := `{"id":"E1","firstName":"A","lastName":"B","daysWorked":26,"grossCentimes":0,"exemptCentimes":0,` +
		`"advanceCentimes":0,"dependants":0,"cin":"","cnss":"","rib":"","hireDate":"2021-01-01","baseSalaryCentimes":400000,` +
		strings.TrimPrefix(strings.TrimSuffix(legacyItems, "}"), "{") + `}`
	employee := payroll.Employee{ID: "E1"}
	decodePeriodEmployee(&employee, "2026-11", "", legacyItems, frozen)
	if got := seniorityFlags(employee.Items); len(got) != 3 || got[0] || got[1] || got[2] {
		t.Fatalf("frozen flags %v", got)
	}
	result, err := payroll.Calculate(employee)
	if err != nil {
		t.Fatal(err)
	}
	if result.SeniorityBonus != 40_000 {
		t.Fatalf("frozen payslip changed: seniority %d, want 40 000 (base only)", result.SeniorityBonus)
	}
	// Re-frozen after the upgrade: the snapshot carries the flags as they are.
	employee.Items[0].Seniority = new(bool)
	*employee.Items[0].Seniority = true
	snapshot, err := snapshotEmployeeJSON(employee)
	if err != nil {
		t.Fatal(err)
	}
	var reread payroll.Employee
	reread.ID = "E1"
	decodePeriodEmployee(&reread, "2026-11", "", "", snapshot)
	if got := seniorityFlags(reread.Items); !got[0] {
		t.Fatal("flag lost in the snapshot")
	}
}
