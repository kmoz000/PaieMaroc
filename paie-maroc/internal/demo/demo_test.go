package demo_test

import (
	"regexp"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/demo"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/mavalid"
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
		if e.CNSS != "" && !validCNSSKey(e.CNSS) {
			t.Errorf("%s: CNSS %s has a wrong check digit (e-BDS would reject the entrant)", e.ID, e.CNSS)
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

// validCNSSKey mirrors internal/cnss validCheckNumber for 9-digit numbers.
func validCNSSKey(value string) bool {
	sum := 0
	for i := 0; i < 8; i++ {
		sum += int(value[i]-'0') * (1 + i%2)
	}
	return int(value[8]-'0') == (10-sum%10)%10
}

// The store refuses duplicate CNSS numbers: LoadDemoData accepts up to 5000 employees.
func TestDemoCNSSNumbersAreUniqueAndKeyed(t *testing.T) {
	t.Parallel()
	seen := map[string]string{}
	for _, e := range demo.Employees(5000) {
		if e.CNSS == "" {
			continue
		}
		if !validCNSSKey(e.CNSS) {
			t.Fatalf("%s: CNSS %s has a wrong check digit", e.ID, e.CNSS)
		}
		if other, ok := seen[e.CNSS]; ok {
			t.Fatalf("CNSS %s used by %s and %s", e.CNSS, other, e.ID)
		}
		seen[e.CNSS] = e.ID
	}
}

// The pre-established e-BDS file is refused when the affiliate key is wrong
// (internal/cnss A01 check): the demo company must carry a keyed number.
func TestDemoCompanyAffiliateHasValidKey(t *testing.T) {
	t.Parallel()
	affiliate := demo.Company().AffiliateCNSS
	if len(affiliate) != 7 || !payroll.ValidCheckNumber(affiliate) {
		t.Fatalf("demo affiliate %q has a wrong CNSS key", affiliate)
	}
}

// Payroll refuses a hire date after the paid month: no demo employee may be
// hired after the first seeded month, whatever the dataset size.
func TestDemoHireDatesNeverFollowTheFirstSeededMonth(t *testing.T) {
	t.Parallel()
	employees := demo.Employees(5000)
	for _, e := range employees {
		if e.HireDate > demo.FirstSeededMonth+"-01" {
			t.Fatalf("%s hired %s, after %s", e.ID, e.HireDate, demo.FirstSeededMonth)
		}
	}
	if _, issues := payroll.CalculateBatch(demo.ForPeriod(employees, demo.FirstSeededMonth)); len(issues) != 0 {
		t.Fatalf("first seeded month refused: %+v", issues[0])
	}
	earlier := demo.HiredBy(demo.Employees(200), "2019-03")
	for _, e := range earlier {
		if e.HireDate > "2019-03-01" {
			t.Fatalf("HiredBy kept %s for %s", e.HireDate, e.ID)
		}
	}
	if _, issues := payroll.CalculateBatch(demo.ForPeriod(earlier, "2019-03")); len(issues) != 0 {
		t.Fatalf("2019-03 refused: %+v", issues[0])
	}
}

// Every generated identity must pass the save-time rules of the
// moroccan-data-formats skill (seeding goes through store.Upsert, which only
// runs payroll.Validate).
func TestDemoDataPassesMoroccanFormats(t *testing.T) {
	t.Parallel()
	for _, company := range []demo.CompanyInfo{demo.Company(), demo.YearCompany()} {
		for label, check := range map[string]struct {
			value    string
			validate func(string) (string, error)
		}{
			"ice": {company.ICE, mavalid.ICE}, "if": {company.IF, mavalid.IF}, "rc": {company.RC, mavalid.RC},
			"patente": {company.Patente, mavalid.TaxePro}, "cnss": {company.AffiliateCNSS, mavalid.CNSSAffiliate},
			"rib": {company.RIB, mavalid.RIB},
		} {
			if got, err := check.validate(check.value); err != nil || got != check.value {
				t.Errorf("%s %s = %q: %v", company.Name, label, check.value, err)
			}
		}
	}
	employees := demo.Employees(2000)
	plan := demo.NewYearPlan(2025)
	for m := 1; m <= 12; m++ {
		employees = append(employees, plan.Hires(m)...)
	}
	for _, employee := range employees {
		// Advisory warnings (e.g. a new entrant with no CNSS yet) are fine; the
		// generated data must only be free of blocking (error-severity) issues.
		if blocking := payroll.BlockingIssues(payroll.ValidateForSave(employee)); len(blocking) > 0 {
			t.Fatalf("%s (%s): %s: %s", employee.ID, employee.CIN, blocking[0].Field, blocking[0].Message)
		}
	}
}
