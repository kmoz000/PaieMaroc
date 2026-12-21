package payroll

import (
	"fmt"
	"testing"
)

// IR hand-computed from the published texts (LF 50.25 for 2026, LF 60.26
// barèmes 2027-2031), independently of the rules files: the tax is summed
// bracket by bracket (no « somme à déduire »), frais professionnels 35 %/25 %
// over 78 000 (2026) or 45 % (2027+) capped at 35 000 MAD/yr, family relief
// 600 MAD (2026, cap 3 600) or 700 MAD (2027+, cap 4 200) per dependant.
// Gross amounts sit one MAD under and over each bracket bound (annual net
// taxable), at the frais pro edges, with 0 to 7 dependants (7 tests the cap).
func TestIncomeTaxHandComputed2026To2031(t *testing.T) {
	cases := []struct {
		year                           int
		gross                          int64
		dependants                     int
		cnss, amo, profExp, netTax, ir int64
	}{
		{2026, 572100, 0, 25630, 12929, 200235, 333306, 0},         // under 40000
		{2026, 572200, 1, 25635, 12932, 200270, 333363, 0},         // over 40000
		{2026, 724300, 2, 26880, 16369, 181075, 499976, 6664},      // under 60000
		{2026, 724400, 3, 26880, 16371, 181100, 500049, 1677},      // over 60000
		{2026, 953400, 4, 26880, 21547, 238350, 666623, 29991},     // under 80000
		{2026, 953500, 5, 26880, 21549, 238375, 666696, 25009},     // over 80000
		{2026, 1178500, 6, 26880, 26634, 291667, 833319, 69996},    // under 100000
		{2026, 1178600, 7, 26880, 26636, 291667, 833417, 70028},    // over 100000
		{2026, 1860500, 0, 26880, 42047, 291667, 1499906, 326635},  // under 180000
		{2026, 1860600, 1, 26880, 42050, 291667, 1500003, 321668},  // over 180000
		{2026, 650000, 2, 26880, 14690, 227500, 380930, 0},         // fp 35% seuil 78 000
		{2026, 650100, 3, 26880, 14692, 162525, 446003, 0},         // fp 25% au-dela de 78 000
		{2026, 1166600, 4, 26880, 26365, 291650, 821705, 76512},    // fp sous plafond
		{2026, 1166700, 5, 26880, 26367, 291667, 821786, 71536},    // fp plafond 35 000
		{2027, 837400, 0, 26880, 18925, 291667, 499928, 0},         // under 60000
		{2027, 837500, 1, 26880, 18928, 291667, 500025, 0},         // over 60000
		{2027, 1007900, 2, 26880, 22779, 291667, 666574, 4991},     // under 80000
		{2027, 1008000, 3, 26880, 22781, 291667, 666672, 0},        // over 80000
		{2027, 1178500, 4, 26880, 26634, 291667, 833319, 26664},    // under 100000
		{2027, 1178600, 5, 26880, 26636, 291667, 833417, 20862},    // over 100000
		{2027, 1860500, 6, 26880, 42047, 291667, 1499906, 241635},  // under 180000
		{2027, 1860600, 7, 26880, 42050, 291667, 1500003, 241668},  // over 180000
		{2027, 648100, 0, 26880, 14647, 291645, 314928, 0},         // fp sous plafond 35 000
		{2027, 648200, 1, 26880, 14649, 291667, 315004, 0},         // fp plafond 35 000
		{2028, 837400, 0, 26880, 18925, 291667, 499928, 0},         // under 60000
		{2028, 837500, 1, 26880, 18928, 291667, 500025, 0},         // over 60000
		{2028, 1178500, 2, 26880, 26634, 291667, 833319, 21665},    // under 100000
		{2028, 1178600, 3, 26880, 26636, 291667, 833417, 15854},    // over 100000
		{2028, 2031100, 4, 26880, 45903, 291667, 1666650, 218329},  // under 200000
		{2028, 2031200, 5, 26880, 45905, 291667, 1666748, 212530},  // over 200000
		{2028, 648100, 6, 26880, 14647, 291645, 314928, 0},         // fp sous plafond 35 000
		{2028, 648200, 7, 26880, 14649, 291667, 315004, 0},         // fp plafond 35 000
		{2028, 898200, 0, 26880, 20299, 291667, 559354, 5935},      // high
		{2028, 1148200, 1, 26880, 25949, 291667, 803704, 24537},    // high
		{2029, 837400, 0, 26880, 18925, 291667, 499928, 0},         // under 60000
		{2029, 837500, 1, 26880, 18928, 291667, 500025, 0},         // over 60000
		{2029, 1434200, 2, 26880, 32413, 291667, 1083240, 46657},   // under 130000
		{2029, 1434300, 3, 26880, 32415, 291667, 1083338, 40834},   // over 130000
		{2029, 2031100, 4, 26880, 45903, 291667, 1666650, 151663},  // under 200000
		{2029, 2031200, 5, 26880, 45905, 291667, 1666748, 145862},  // over 200000
		{2029, 648100, 6, 26880, 14647, 291645, 314928, 0},         // fp sous plafond 35 000
		{2029, 648200, 7, 26880, 14649, 291667, 315004, 0},         // fp plafond 35 000
		{2029, 898200, 0, 26880, 20299, 291667, 559354, 5935},      // high
		{2029, 1148200, 1, 26880, 25949, 291667, 803704, 24537},    // high
		{2030, 837400, 0, 26880, 18925, 291667, 499928, 0},         // under 60000
		{2030, 837500, 1, 26880, 18928, 291667, 500025, 0},         // over 60000
		{2030, 1604800, 2, 26880, 36268, 291667, 1249985, 63332},   // under 150000
		{2030, 1604900, 3, 26880, 36271, 291667, 1250082, 57516},   // over 150000
		{2030, 2031100, 4, 26880, 45903, 291667, 1666650, 134997},  // under 200000
		{2030, 2031200, 5, 26880, 45905, 291667, 1666748, 129191},  // over 200000
		{2030, 648100, 6, 26880, 14647, 291645, 314928, 0},         // fp sous plafond 35 000
		{2030, 648200, 7, 26880, 14649, 291667, 315004, 0},         // fp plafond 35 000
		{2030, 898200, 0, 26880, 20299, 291667, 559354, 5935},      // high
		{2030, 1148200, 1, 26880, 25949, 291667, 803704, 24537},    // high
		{2031, 837400, 0, 26880, 18925, 291667, 499928, 0},         // under 60000
		{2031, 837500, 1, 26880, 18928, 291667, 500025, 0},         // over 60000
		{2031, 1604800, 2, 26880, 36268, 291667, 1249985, 63332},   // under 150000
		{2031, 1604900, 3, 26880, 36271, 291667, 1250082, 57516},   // over 150000
		{2031, 4588900, 4, 26880, 103709, 291667, 4166644, 634996}, // under 500000
		{2031, 4589000, 5, 26880, 103711, 291667, 4166742, 629189}, // over 500000
		{2031, 648100, 6, 26880, 14647, 291645, 314928, 0},         // fp sous plafond 35 000
		{2031, 648200, 7, 26880, 14649, 291667, 315004, 0},         // fp plafond 35 000
		{2031, 898200, 0, 26880, 20299, 291667, 559354, 5935},      // high
		{2031, 1148200, 1, 26880, 25949, 291667, 803704, 24537},    // high
	}
	perYear := map[int]int{}
	for _, tc := range cases {
		perYear[tc.year]++
		employee := Employee{
			ID: fmt.Sprintf("H%d-%d", tc.year, tc.gross), FirstName: "Main", LastName: "Calcul",
			DaysWorked: 26, Dependants: tc.dependants, GrossCentimes: tc.gross,
			Period: fmt.Sprintf("%d-06", tc.year),
		}
		got, err := Calculate(employee)
		if err != nil {
			t.Fatalf("%s: %v", employee.ID, err)
		}
		if got.RulesID != fmt.Sprintf("MA-%d-01-01", tc.year) || got.RulesWarning != "" {
			t.Errorf("%s: rules %s %q", employee.ID, got.RulesID, got.RulesWarning)
		}
		if got.EmployeeCNSS != tc.cnss || got.EmployeeAMO != tc.amo || got.ProfessionalExpense != tc.profExp ||
			got.NetTaxable != tc.netTax || got.IncomeTax != tc.ir {
			t.Errorf("%s (%d dependants): got cnss %d amo %d fp %d net imposable %d IR %d, hand %d %d %d %d %d",
				employee.ID, tc.dependants, got.EmployeeCNSS, got.EmployeeAMO, got.ProfessionalExpense, got.NetTaxable, got.IncomeTax,
				tc.cnss, tc.amo, tc.profExp, tc.netTax, tc.ir)
		}
		if want := tc.gross - tc.cnss - tc.amo - tc.ir; got.NetPay != want {
			t.Errorf("%s: net %d, want %d", employee.ID, got.NetPay, want)
		}
	}
	for year := 2026; year <= 2031; year++ {
		if perYear[year] < 10 {
			t.Errorf("%d: only %d hand cases", year, perYear[year])
		}
	}
}

// The rules follow the PERIOD, never the day the payroll is computed: a
// December 2026 payslip computed in January 2027 (or later) keeps the 2026
// barème, and a January 2027 payslip computed in December 2026 gets 2027's.
func TestRulesFollowPeriodNotCalculationDate(t *testing.T) {
	base := Employee{ID: "P", FirstName: "A", LastName: "B", DaysWorked: 26, GrossCentimes: 1_000_000, Dependants: 2}
	dec, jan := base, base
	dec.Period, jan.Period = "2026-12", "2027-01"
	gotDec, err := Calculate(dec)
	if err != nil {
		t.Fatal(err)
	}
	gotJan, err := Calculate(jan)
	if err != nil {
		t.Fatal(err)
	}
	if gotDec.RulesID != "MA-2026-01-01" || gotJan.RulesID != "MA-2027-01-01" {
		t.Fatalf("rules %s / %s", gotDec.RulesID, gotJan.RulesID)
	}
	if gotDec.ProfessionalExpense == gotJan.ProfessionalExpense || gotDec.IncomeTax == gotJan.IncomeTax {
		t.Fatalf("2026 and 2027 computed alike: %+v / %+v", gotDec.IncomeTax, gotJan.IncomeTax)
	}
	// The reference date and the rules both key on the period, whatever today is.
	if got := dec.PeriodReferenceDate().Format("2006-01-02"); got != "2026-12-31" {
		t.Fatalf("reference date %s", got)
	}
	if start := periodStart(" 2026-12 "); start.Year() != 2026 || start.Month() != 12 {
		t.Fatalf("period start %s", start)
	}
	batch, issues := CalculateBatch([]Employee{dec})
	if len(issues) != 0 || len(batch.RulesIDs) != 1 || batch.RulesIDs[0] != "MA-2026-01-01" {
		t.Fatalf("batch %v %v", batch.RulesIDs, issues)
	}
}
