package demo_test

import (
	"regexp"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/demo"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

func TestDemoDatasetIsValidAndDeterministic(t *testing.T) {
	t.Parallel()
	employees := demo.ForPeriod(demo.Employees(40), "2026-10")
	again := demo.Employees(40)
	if employees[7].LastName != again[7].LastName || employees[7].RIB != again[7].RIB {
		t.Fatal("dataset must be deterministic")
	}
	batch, issues := payroll.CalculateBatch(employees)
	if len(issues) != 0 {
		t.Fatalf("demo data must validate: %+v", issues[0])
	}
	if len(batch.Rows) != 40 {
		t.Fatalf("rows = %d", len(batch.Rows))
	}
	cnss := regexp.MustCompile(`^([0-9]{9})?$`)
	modes := map[string]int{}
	for _, row := range batch.Rows {
		e := row.Employee
		if !exporter.ValidRIB(e.RIB) {
			t.Errorf("%s: invalid RIB key %s", e.ID, e.RIB)
		}
		if !cnss.MatchString(e.CNSS) {
			t.Errorf("%s: bad CNSS %q", e.ID, e.CNSS)
		}
		switch {
		case e.TargetNetCentimes > 0:
			modes["net"]++
		case e.BaseSalaryCentimes > 0:
			modes["base"]++
		default:
			modes["gross"]++
		}
	}
	if modes["net"] == 0 || modes["base"] == 0 || modes["gross"] == 0 {
		t.Fatalf("dataset must cover every pay mode: %v", modes)
	}
	if !exporter.ValidRIB(demo.Company().RIB) {
		t.Fatal("company RIB key invalid")
	}
}
