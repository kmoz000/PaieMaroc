package cnss_test

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/cnss"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// Two préétabli employees (A02) and their A03 totals.
func twoEmployeePreEstablished() string {
	a00 := "A00" + "00000000000001" + "A0" + strings.Repeat(" ", 241)
	a01 := "A01" + "1773341" + "202610" + fixed("ATLAS CONSEIL", 40) + fixed("SERVICES", 40) +
		fixed("1 RUE ATLAS", 120) + fixed("CASABLANCA", 20) + fixed("20000", 6) + "01" + "20261001" + "20261110"
	a02 := func(number, name, children, afPay, afNet string) string {
		return "A02" + "1773341" + "202610" + number + fixed(name, 60) + children + afPay + "000000" + afNet + strings.Repeat(" ", 155)
	}
	a03 := "A03" + "1773341" + "202610" + "000002" + "000003" + "000000045000" + "000000000000" +
		"000000045000" + fmt.Sprintf("%015d", 168764720+170000001) + strings.Repeat(" ", 181)
	return strings.Join([]string{a00, a01,
		a02("168764720", "AMINE ALAOUI", "02", "030000", "030000"),
		a02("170000001", "SARA IDRISSI", "01", "015000", "015000"),
		a03}, "\n") + "\n"
}

// One faulty employee in each section: the file is still produced, valid
// (checked back record by record), and every left-out line is a warning.
func TestGenerateWithOneBadEmployeeStillValid(t *testing.T) {
	t.Parallel()
	source := memorySource{
		existing: map[string]cnss.Declaration{
			"168764720": {Days: 26, GrossCentimes: 800_000, CappedGrossCentimes: 600_000},
			// Normal situation with 0 day: refused by the e-BDS rules.
			"170000001": {EmployeeID: "EMP-002", FullName: "Sara Idrissi", Days: 0, GrossCentimes: 0, CappedGrossCentimes: 0},
		},
		entrants: []cnss.Declaration{
			{CNSS: "000000000", FullName: "NADIA BENNANI", CIN: "BE123456", Days: 20, GrossCentimes: 500_000, CappedGrossCentimes: 500_000},
			{CNSS: "12AB", EmployeeID: "EMP-009", FullName: "KARIM", CIN: "BK1", Days: 10, GrossCentimes: 100_000, CappedGrossCentimes: 100_000},
			// Accents are written without them; another script cannot be written.
			{CNSS: "000000000", EmployeeID: "EMP-010", FullName: "Saïd Lahlou", CIN: "BE654321", Days: 26, GrossCentimes: 300_000, CappedGrossCentimes: 300_000},
			{CNSS: "000000000", EmployeeID: "EMP-011", FullName: "سعيد", CIN: "BE111111", Days: 26, GrossCentimes: 300_000, CappedGrossCentimes: 300_000},
		},
	}
	var output bytes.Buffer
	totals, err := cnss.Generate(strings.NewReader(twoEmployeePreEstablished()), &output, source)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if totals.ExistingCount != 1 || totals.EntrantCount != 2 || totals.Excluded != 3 || len(totals.Warnings) != 3 {
		t.Fatalf("totals = %+v", totals)
	}
	if w := totals.Warnings[2]; w.EmployeeID != "EMP-011" || w.Field != "lastName" || !strings.Contains(w.Message, "lettres latines") {
		t.Fatalf("non-Latin name warning = %+v", w)
	}
	if !strings.Contains(output.String(), "SAID LAHLOU") {
		t.Fatalf("accented entrant not declared as SAID LAHLOU")
	}
	if w := totals.Warnings[0]; w.EmployeeID != "EMP-002" || w.Field != "daysWorked" || w.Action != cnss.ActionExcludedB02 || !strings.Contains(w.Message, "situation normale") {
		t.Fatalf("B02 warning = %+v", w)
	}
	if w := totals.Warnings[1]; w.EmployeeID != "EMP-009" || w.Action != cnss.ActionExcludedB04 || !strings.Contains(w.Message, "numéro CNSS entrant invalide") {
		t.Fatalf("B04 warning = %+v", w)
	}
	records := checkBDS(t, output.String())
	b03 := records["B03"][0]
	// A03 said 2 employees, 3 children, 450,00 AF: B03 keeps only AMINE's.
	if b03[16:22] != "000001" || b03[22:28] != "000002" || b03[28:40] != "000000030000" || b03[64:79] != fmt.Sprintf("%015d", 168764720) {
		t.Fatalf("B03 = %q", b03[:79])
	}
	if got := totals.GrossCentimes; got != 1_600_000 {
		t.Fatalf("gross = %d", got)
	}
}

// Through the payroll source: a CNSS number shared by two employees (one in
// the préétabli, two entrants) and a payroll that cannot be calculated leave
// those lines out; the rest is declared.
func TestPayrollSourceLeavesOutDuplicatesAndKeepsTheRest(t *testing.T) {
	t.Parallel()
	employees := []payroll.Employee{
		{ID: "EMP-001", FirstName: "Amine", LastName: "Alaoui", CIN: "AB123456", CNSS: "168764720", DaysWorked: 26, GrossCentimes: 800_000, Period: "2026-10"},
		{ID: "EMP-002", FirstName: "Sara", LastName: "Idrissi", CIN: "BE123456", CNSS: "170000001", DaysWorked: 26, GrossCentimes: 400_000, Period: "2026-10"},
		{ID: "EMP-003", FirstName: "Omar", LastName: "Tazi", CIN: "BK123456", CNSS: "170000001", DaysWorked: 26, GrossCentimes: 400_000, Period: "2026-10"},
		{ID: "EMP-004", FirstName: "Nadia", LastName: "Bennani", CIN: "BJ123456", CNSS: "180000002", DaysWorked: 20, GrossCentimes: 300_000, Period: "2026-10"},
		{ID: "EMP-005", FirstName: "Hind", LastName: "Saadi", CIN: "BH123456", CNSS: "180000002", DaysWorked: 20, GrossCentimes: 300_000, Period: "2026-10"},
		{ID: "EMP-006", FirstName: "Youssef", LastName: "Amrani", CIN: "BE654321", DaysWorked: 20, GrossCentimes: 500_000, Period: "2026-10"},
	}
	walker := func(yield func(payroll.Employee) error) error {
		for _, employee := range employees {
			if err := yield(employee); err != nil {
				return err
			}
		}
		return nil
	}
	source, _, err := cnss.OpenPayrollSource(context.Background(), t.TempDir()+"/cnss.db", walker)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	var output bytes.Buffer
	totals, err := cnss.Generate(strings.NewReader(twoEmployeePreEstablished()), &output, source)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if totals.ExistingCount != 1 || totals.EntrantCount != 1 || totals.Excluded != 3 || len(totals.Warnings) != 3 {
		t.Fatalf("totals = %+v", totals)
	}
	joined := fmt.Sprint(totals.Warnings)
	for _, want := range []string{"EMP-002, EMP-003", "EMP-004", "EMP-005", "plusieurs salariés"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings %s: missing %q", joined, want)
		}
	}
	records := checkBDS(t, output.String())
	if len(records["B04"]) != 1 || !strings.Contains(records["B04"][0], "YOUSSEF AMRANI") {
		t.Fatalf("B04 = %q", records["B04"])
	}
}

// checkBDS reads a B00–B06 file back independently of the generator: record
// lengths, order, every B02/B04 control sum, and the B03/B05/B06 totals
// re-summed from the detail lines.
func checkBDS(t *testing.T, content string) map[string][]string {
	t.Helper()
	if !strings.HasSuffix(content, "\n") {
		t.Fatal("BDS must end with LF")
	}
	records := map[string][]string{}
	order := ""
	for index, line := range strings.Split(strings.TrimSuffix(content, "\n"), "\n") {
		if len(line) != 260 {
			t.Fatalf("line %d: length %d", index+1, len(line))
		}
		kind := line[:3]
		records[kind] = append(records[kind], line)
		if !strings.HasSuffix(order, kind) {
			order += kind
		}
	}
	if order != "B00B01B02B03B04B05B06" && order != "B00B01B03B04B05B06" {
		t.Fatalf("record order %s", order)
	}
	number := func(value string) int64 {
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			t.Fatalf("non numeric %q", value)
		}
		return n
	}
	ranks := map[string]int64{"  ": 0, "SO": 1, "DE": 2, "IT": 3, "IL": 4, "AT": 5, "CS": 6, "MS": 7, "MP": 8}
	type sums struct{ count, cnss, children, afPay, afDeduct, afNet, afReverse, days, gross, capped, checksum int64 }
	var existing, entrants sums
	for _, b02 := range records["B02"] {
		row := sums{1, number(b02[16:25]), number(b02[85:87]), number(b02[87:93]), number(b02[93:99]), number(b02[99:105]),
			number(b02[105:111]), number(b02[111:113]), number(b02[113:126]), number(b02[126:135]), number(b02[137:156])}
		if want := row.cnss + row.afReverse + row.days + row.gross + row.capped + ranks[b02[135:137]]; row.checksum != want {
			t.Fatalf("B02 %s checksum %d, want %d", b02[16:25], row.checksum, want)
		}
		existing = sums{existing.count + 1, existing.cnss + row.cnss, existing.children + row.children, existing.afPay + row.afPay,
			existing.afDeduct + row.afDeduct, existing.afNet + row.afNet, existing.afReverse + row.afReverse, existing.days + row.days,
			existing.gross + row.gross, existing.capped + row.capped, existing.checksum + row.checksum}
	}
	if len(records["B03"]) != 1 {
		t.Fatalf("B03 count %d", len(records["B03"]))
	}
	b03 := records["B03"][0]
	got03 := sums{number(b03[16:22]), number(b03[64:79]), number(b03[22:28]), number(b03[28:40]), number(b03[40:52]), number(b03[52:64]),
		number(b03[79:91]), number(b03[91:97]), number(b03[97:112]), number(b03[112:125]), number(b03[125:144])}
	if got03 != existing {
		t.Fatalf("B03 %+v, B02 lines sum to %+v", got03, existing)
	}
	placeholder := 0
	for _, b04 := range records["B04"] {
		if strings.TrimSpace(b04[16:93]) == "" {
			placeholder++
			continue
		}
		row := sums{count: 1, cnss: number(b04[16:25]), days: number(b04[93:95]), gross: number(b04[95:108]), capped: number(b04[108:117]), checksum: number(b04[117:136])}
		if want := row.cnss + row.days + row.gross + row.capped; row.checksum != want {
			t.Fatalf("B04 checksum %d, want %d", row.checksum, want)
		}
		entrants.count++
		entrants.cnss += row.cnss
		entrants.days += row.days
		entrants.gross += row.gross
		entrants.capped += row.capped
		entrants.checksum += row.checksum
	}
	if len(records["B04"]) == 0 || (placeholder > 0 && (placeholder != 1 || entrants.count != 0)) {
		t.Fatalf("B04 lines %d, placeholder %d", len(records["B04"]), placeholder)
	}
	summary := func(record string) sums {
		return sums{count: number(record[16:22]), cnss: number(record[22:37]), days: number(record[37:43]),
			gross: number(record[43:58]), capped: number(record[58:71]), checksum: number(record[71:90])}
	}
	if got := summary(records["B05"][0]); got != entrants {
		t.Fatalf("B05 %+v, B04 lines sum to %+v", got, entrants)
	}
	global := sums{count: existing.count + entrants.count, cnss: existing.cnss + entrants.cnss, days: existing.days + entrants.days,
		gross: existing.gross + entrants.gross, capped: existing.capped + entrants.capped, checksum: existing.checksum + entrants.checksum}
	if got := summary(records["B06"][0]); got != global {
		t.Fatalf("B06 %+v, want %+v", got, global)
	}
	return records
}
