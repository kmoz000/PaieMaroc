package hrdocs

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

func TestPlanPayslipSheetsPairsInOrder(t *testing.T) {
	T, B, F := slotTop, slotBottom, slotFull
	for _, tc := range []struct {
		name string
		fits []bool
		want []int
	}{
		{"single", []bool{true}, []int{T}},
		{"even", []bool{true, true, true, true}, []int{T, B, T, B}},
		{"odd", []bool{true, true, true}, []int{T, B, T}},
		{"oversized alone", []bool{false}, []int{F}},
		{"oversized first", []bool{false, true, true}, []int{F, T, B}},
		{"oversized middle", []bool{true, false, true}, []int{T, F, T}},
		{"oversized after a pair", []bool{true, true, false, true, true}, []int{T, B, F, T, B}},
		{"oversized last", []bool{true, true, true, false}, []int{T, B, T, F}},
		{"two oversized", []bool{false, false}, []int{F, F}},
	} {
		if got := planPayslipSheets(tc.fits); !slices.Equal(got, tc.want) {
			t.Errorf("%s: slots = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// slipWithItems is a bulletin with n extra gain rubrics (display only).
func slipWithItems(t *testing.T, name string, n int) Payslip {
	t.Helper()
	row := mustCalc(t)
	row.Employee.LastName, row.Employee.ID = name, "0"+name[:3]
	for i := range n {
		row.Employee.Items = append(row.Employee.Items, payroll.PayItem{Code: strconv.Itoa(4000 + i), Label: fmt.Sprintf("Prime n° %d", i+1), Kind: "gain", AmountCentimes: 10_000 + int64(i), Taxable: true})
	}
	return Payslip{Period: "2026-11", Row: row}
}

func TestPayslipsPDFSheets(t *testing.T) {
	a, b, c, d := slipWithItems(t, "Alami", 0), slipWithItems(t, "Bennani", 2), slipWithItems(t, "Chraibi", 0), slipWithItems(t, "Doukkali", 1)
	big := slipWithItems(t, "Zerouali", 30) // one full page
	huge := slipWithItems(t, "Yacoubi", 70) // continued on a second page
	for _, tc := range []struct {
		name  string
		slips []Payslip
		pages int
	}{
		{"single", []Payslip{a}, 1},
		{"even", []Payslip{a, b, c, d}, 2},
		{"odd", []Payslip{a, b, c}, 2},
		{"oversized middle", []Payslip{a, big, b}, 3},
		{"oversized after a pair", []Payslip{a, b, big, c, d}, 3},
		{"taller than a page", []Payslip{huge}, 2},
	} {
		var clipped []string
		cellClipped = func(text string) { clipped = append(clipped, text) }
		out, err := RenderPayslipsPDF(testCompany(), Letterhead{}, tc.slips)
		cellClipped = nil
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		checkPDF(t, out.Data, tc.pages)
		if len(clipped) > 0 {
			t.Errorf("%s: cells cut: %q", tc.name, clipped)
		}
	}
	text := uncompressed(t, func() (PDF, error) { return RenderPayslipsPDF(testCompany(), Letterhead{}, []Payslip{huge}) })
	for _, want := range []string{"(suite)", "Prime n\xb0 1", "Prime n\xb0 70", "NET \xc0 PAYER"} {
		if !strings.Contains(text, want) {
			t.Errorf("long bulletin misses %q", want)
		}
	}
	// The cut line is drawn on half sheets, not on a full-page bulletin.
	const cut = "[4.54 3.40] 0.00 d" // 1.6 mm dash, 1.2 mm gap
	if !strings.Contains(uncompressed(t, func() (PDF, error) { return RenderPayslipsPDF(testCompany(), Letterhead{}, []Payslip{a}) }), cut) {
		t.Error("no dashed cut line on a payslip sheet")
	}
	if strings.Contains(text, cut) {
		t.Error("cut line drawn on a full-page bulletin")
	}
}

// A usual bulletin fits a half, even with long identity values.
func TestUsualPayslipFitsAHalf(t *testing.T) {
	slip := slipWithItems(t, "El Idrissi Benjelloun", 4)
	e := &slip.Row.Employee
	e.FirstName, e.BankName, e.JobTitle, e.Department = "Mohammed-Amine", "Attijariwafa bank Casablanca Anfa", "Responsable réception et réservations", "Hébergement"
	e.ContractType, e.MutuelleNumber, e.CIMRNumber, e.Dependants, e.ChildrenCount = "Saisonnier", "MU-2048123", "CI-778123", 3, 3
	company := testCompany()
	company.Address = "Résidence Les Jardins d'Anfa, immeuble B, 3e étage, bureau 12, boulevard d'Anfa"
	m := &payslipMeasurer{page: PageSetup{MarginLeft: 10, MarginRight: 10, MarginTop: halfTopMM, MarginBottom: halfBottomMM}, company: company}
	if h := m.height(slip, company); h > halfAvailMM {
		t.Errorf("usual bulletin is %.1f mm, a half holds %.1f mm", h, halfAvailMM)
	}
}

// Every font on a payslip sheet is at least 7 pt.
func TestPayslipTextAtLeast7pt(t *testing.T) {
	text := uncompressed(t, func() (PDF, error) {
		return RenderPayslipsPDF(testCompany(), Letterhead{}, []Payslip{slipWithItems(t, "Alami", 3), slipWithItems(t, "Bennani", 70)})
	})
	sizes := regexp.MustCompile(`/F\w+ ([\d.]+) Tf`).FindAllStringSubmatch(text, -1)
	if len(sizes) == 0 {
		t.Fatal("no font found")
	}
	for _, m := range sizes {
		if v, _ := strconv.ParseFloat(m[1], 64); v < payslipMinPt {
			t.Fatalf("font of %s pt on a payslip", m[1])
		}
	}
}

// The built-in payslip prints no letterhead (logo, tagline, footer line),
// whatever the letterhead settings; template documents keep it.
func TestLetterheadOnTemplatesNotOnBuiltinPayslip(t *testing.T) {
	letterhead := Letterhead{OnPayslips: true, LogoPNG: testLogo(t), Tagline: "Hôtellerie & restauration", LegalForm: "SARL", Capital: "100000", FooterLine: "Pied de page maison"}
	slip := slipWithItems(t, "Alami", 0)
	slip.Letterhead = &letterhead
	payslip := uncompressed(t, func() (PDF, error) { return RenderPayslipsPDF(testCompany(), letterhead, []Payslip{slip}) })
	for _, banned := range []string{"restauration", "Pied de page maison", "au capital de", "/Subtype /Image"} {
		if strings.Contains(payslip, banned) {
			t.Errorf("payslip prints letterhead %q", banned)
		}
	}
	for _, want := range []string{testCompany().Name, "Casablanca", "N\xb0 CNSS : 6389408", "ICE : 002345678000091"} {
		if !strings.Contains(payslip, want) {
			t.Errorf("payslip misses employer identity %q", want)
		}
	}
	doc := uncompressed(t, func() (PDF, error) {
		return RenderPDF(Request{Kind: KindAttestationTravail, Company: testCompany(), Letterhead: letterhead, Employee: testEmployee(), IssueDate: "2026-12-12"})
	})
	for _, want := range []string{"restauration", "Pied de page maison", "/Subtype /Image"} {
		if !strings.Contains(doc, want) {
			t.Errorf("template document misses letterhead %q", want)
		}
	}
}

// A sample month for the visual check (PAIEMAROC_PDF_DUMP): two companies on
// one sheet, long identity values, a part-month bulletin, an odd count and an
// oversized bulletin.
func TestPayslipSampleMonth(t *testing.T) {
	other := testCompany()
	other.Name, other.ICE, other.Address = "SEVEN WAVES TRANSPORT TOURISTIQUE SARL AU", "003359195000033", "Lot Al Massira, n° 128, zone industrielle Sidi Ghanem"
	long := slipWithItems(t, "El Idrissi Benjelloun", 4)
	e := &long.Row.Employee
	e.FirstName, e.BankName, e.JobTitle, e.Department = "Mohammed-Amine", "Attijariwafa bank Casablanca Anfa", "Responsable réception et réservations", "Hébergement"
	e.ContractType, e.MutuelleNumber, e.CIMRNumber, e.Dependants, e.ChildrenCount, e.RIB = "Saisonnier", "MU-2048123", "CI-778123", 3, 3, "011780000012345678901296"
	long.Company = &other
	part := slipWithItems(t, "Chraibi", 1)
	part.Slice = &PayslipSlice{StartDay: 1, EndDay: 15, Share: exporter.DayShare{Before: 0, Through: 15, Total: 30}}
	e.Gender, e.PaymentMethod, e.CIN, e.BirthDate, e.MaritalStatus = "M", "Virement", "BK123456", "1990-04-12", "Marié(e)"
	cash := slipWithItems(t, "Faraj", 2) // no sex, paid in cash: name only, no account
	cash.Row.Employee.FirstName, cash.Row.Employee.Gender, cash.Row.Employee.PaymentMethod, cash.Row.Employee.BankName = "Latifa", "", "Espèces", "CIH Bank"
	slips := []Payslip{cash, long, part, slipWithItems(t, "Zerouali", 30), slipWithItems(t, "Doukkali", 0)}
	out, err := RenderPayslipsPDF(testCompany(), Letterhead{OnPayslips: true, LogoPNG: testLogo(t), Tagline: "Hôtellerie"}, slips)
	if err != nil {
		t.Fatal(err)
	}
	checkPDF(t, out.Data, 4) // pair, part-month alone, oversized page, last alone
	dump(t, "payslips-sample-month.pdf", out.Data)
}
