package hrdocs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// The reference bulletin from another package: 26 days, brut 3 431,27,
// CNSS 153,72 / 308,13, AMO 77,55 / 77,55, net imposable 1 999,06, IR 0,
// net 3 200,00, employer total 385,68.
func referenceRow(t *testing.T) payroll.Result {
	t.Helper()
	row, err := payroll.Calculate(payroll.Employee{ID: "00007", FirstName: "Sara", LastName: "Alami", CIN: "AB123456",
		Period: "2026-11", HireDate: "2025-06-01", DaysWorked: 26, BaseSalaryCentimes: 343_127})
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func lineByCode(lines []PayslipLine, code string) (PayslipLine, bool) {
	for _, l := range lines {
		if l.Code == code {
			return l, true
		}
	}
	return PayslipLine{}, false
}

func TestPayslipReferenceFigures(t *testing.T) {
	row := referenceRow(t)
	lines := PayslipLines(row)
	cnss, _ := lineByCode(lines, "7010")
	amo, _ := lineByCode(lines, "7020")
	if row.Employee.GrossCentimes != 343_127 || cnss.Deduction != 15_372 || cnss.Employer != 30_813 || amo.Deduction != 7_755 ||
		row.NetTaxable != 199_906 || row.IncomeTax != 0 || row.NetPay != 320_000 {
		t.Fatalf("reference figures: gross %d cnss %d/%d amo %d nt %d ir %d net %d", row.Employee.GrossCentimes, cnss.Deduction, cnss.Employer,
			amo.Deduction, row.NetTaxable, row.IncomeTax, row.NetPay)
	}
	// Employer AMO printed at 2,26 % (display only); the engine keeps 4,11 %.
	if amo.Employer != 7_755 || amo.EmployerRate != "2,260" {
		t.Fatalf("employer AMO printed %d at %s, want 7755 at 2,260", amo.Employer, amo.EmployerRate)
	}
	if row.EmployerAMO == amo.Employer {
		t.Fatalf("engine EmployerAMO must stay at 4,11 %% (%d)", row.EmployerAMO)
	}
	var total PayslipLine
	for _, l := range lines {
		if l.Label == "Total Cotisations" {
			total = l
		}
	}
	if total.Deduction != 23_127 || total.Employer != 38_568 {
		t.Fatalf("Total Cotisations %d / %d, want 23127 / 38568", total.Deduction, total.Employer)
	}
	if got := base3FR(cnss.Base); got != "3\u00a0431,270" {
		t.Fatalf("base printed %q", got)
	}
}

func TestPayslipHidesZeroLines(t *testing.T) {
	lines := PayslipLines(referenceRow(t))
	for _, code := range []string{"8010", "7030", "7040", "100", "110", "120", "130", "200", "9000"} {
		if _, ok := lineByCode(lines, code); ok {
			t.Fatalf("zero line %s printed: %+v", code, lines)
		}
	}
	for _, l := range lines {
		if !l.Total && l.Gain == 0 && l.Deduction == 0 && l.Employer == 0 && l.Code != "7950" {
			t.Fatalf("zero line printed: %+v", l)
		}
	}
	// A taxed employee keeps the IGR line.
	row, err := payroll.Calculate(payroll.Employee{ID: "1", FirstName: "A", LastName: "B", CIN: "AB123456", Period: "2026-11", DaysWorked: 26, BaseSalaryCentimes: 1_200_000})
	if err != nil {
		t.Fatal(err)
	}
	if l, ok := lineByCode(PayslipLines(row), "8010"); !ok || l.Deduction != row.IncomeTax {
		t.Fatalf("IGR line missing for IR %d", row.IncomeTax)
	}
}

func TestPayslipEmployerLinesAreCNSSAndAMOOnly(t *testing.T) {
	// Fixture employee: CIMR, mutuelle, allocations familiales and TFP all non-zero.
	e := payroll.Employee{ID: "2", FirstName: "A", LastName: "B", CIN: "AB123456", Period: "2026-11", DaysWorked: 26, BaseSalaryCentimes: 1_200_000,
		CIMRRateBP: 600, MutuelleEmployeeCentimes: 15_000, MutuelleEmployerCentimes: 15_000}
	row, err := payroll.Calculate(e)
	if err != nil {
		t.Fatal(err)
	}
	employer := int64(0)
	for _, l := range PayslipLines(row) {
		if l.Total {
			if l.Label == "Total Cotisations" && l.Employer != employer {
				t.Fatalf("employer total %d, printed lines sum %d", l.Employer, employer)
			}
			continue
		}
		if l.Employer != 0 || l.EmployerRate != "" {
			if l.Code != "7010" && l.Code != "7020" {
				t.Fatalf("employer amount printed on %s %s", l.Code, l.Label)
			}
			employer += l.Employer
		}
		if l.Code == "7050" || l.Code == "7060" {
			t.Fatalf("%s printed", l.Label)
		}
	}
	if employer != row.EmployerCNSS+EmployerAMOShare(row.TaxableGross) {
		t.Fatalf("employer lines %d", employer)
	}
	// Calculation unchanged: the employer cost still carries every charge.
	if row.FamilyAllowance == 0 || row.TrainingTax == 0 || row.EmployerCost-row.Employee.GrossCentimes <= employer {
		t.Fatalf("engine charges changed: %+v", row)
	}
}

func TestPayslipCumulsPeriodAndYear(t *testing.T) {
	row := referenceRow(t)
	month := PeriodCumuls(row)
	want := PayslipCumuls{Gross: 343_127, NetTaxable: 199_906, EmployeeSocial: 23_127, CNSSBase: 343_127, IncomeTax: 0, FamilyRelief: row.FamilyRelief, DaysWorked: 26, NetPay: 320_000}
	if month != want {
		t.Fatalf("période %+v, want %+v", month, want)
	}
	// Year to date: October and November of the same year (store.EmployeeCumuls sums them).
	year := PayslipCumuls{Gross: 2 * month.Gross, NetTaxable: 2 * month.NetTaxable, EmployeeSocial: 2 * month.EmployeeSocial, CNSSBase: 2 * month.CNSSBase,
		DaysWorked: 52, NetPay: 2 * month.NetPay}
	view := ViewOf(Payslip{Period: "2026-11", Row: row, Cumuls: &year})
	if len(view.Cumuls) != 2 || view.Cumuls[0].Label != "Période" || view.Cumuls[0].Cumuls != month || view.Cumuls[0].Days != 26 ||
		view.Cumuls[1].Label != "Année" || view.Cumuls[1].Cumuls != year || view.Cumuls[1].Days != 52 || view.NetPay != 320_000 {
		t.Fatalf("cumuls %+v", view.Cumuls)
	}
	// Without year data (first month), the year row repeats the month.
	if v := ViewOf(Payslip{Period: "2026-01", Row: row}); v.Cumuls[1].Cumuls != month {
		t.Fatalf("first month year row %+v", v.Cumuls[1])
	}
}

// Every cell of a fully filled bulletin fits its column: nothing is cut.
func TestPayslipPDFCellsFit(t *testing.T) {
	row := referenceRow(t)
	e := &row.Employee
	e.CNSS, e.BirthDate, e.HireDate, e.CIN, e.RIB, e.BankName = "123456789", "1990-04-12", "2025-06-01", "BK123456", "011780000012345678901234", "Attijariwafa bank"
	e.PaymentMethod, e.ContractType, e.MutuelleNumber, e.CIMRNumber, e.Gender, e.MaritalStatus = "Virement", "CDD", "MU-20481", "CI-77812", "F", "M"
	e.JobTitle, e.Department, e.Dependants, e.ChildrenCount = "Réceptionniste", "Hébergement", 2, 2
	year := PeriodCumuls(row)
	year = PayslipCumuls{Gross: 11 * year.Gross, NetTaxable: 11 * year.NetTaxable, EmployeeSocial: 11 * year.EmployeeSocial, CNSSBase: 11 * year.CNSSBase,
		IncomeTax: 11 * year.IncomeTax, FamilyRelief: 11 * year.FamilyRelief, DaysWorked: 11 * year.DaysWorked, NetPay: 11 * year.NetPay}
	var clipped []string
	cellClipped = func(text string) { clipped = append(clipped, text) }
	defer func() { cellClipped = nil }()
	out, err := RenderPayslipsPDF(testCompany(), Letterhead{OnPayslips: true, LogoPNG: testLogo(t)}, []Payslip{{Period: "2026-11", Row: row, Cumuls: &year}})
	if err != nil {
		t.Fatal(err)
	}
	if len(clipped) > 0 {
		t.Fatalf("cells cut on the bulletin: %q", clipped)
	}
	if dir := os.Getenv("PAIEMAROC_PDF_DUMP"); dir != "" {
		_ = os.WriteFile(filepath.Join(dir, "bulletin-reference.pdf"), out.Data, 0o600)
	}
}
