package exporter_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/demo"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// sliceRequest is validRequest (October 2026, 31 days) with EMP-001 hired on
// the 10th and EMP-002 leaving on the 20th.
func sliceRequest(format exporter.Format, start, end int) exporter.Request {
	request := validRequest(format)
	request.Payroll.Rows[0].Employee.HireDate = "2026-10-10"
	request.Payroll.Rows[1].Employee.ExitDate = "2026-10-20"
	request.StartDay, request.EndDay = start, end
	return request
}

// The SHA-256 of the files generated before the day slice existed: the whole
// month (0/0, or an explicit 1–31) must stay byte-for-byte identical.
func TestDaySliceWholeMonthIsByteIdentical(t *testing.T) {
	t.Parallel()
	golden := map[exporter.Format]struct{ name, sum string }{
		exporter.FormatSIMT500:  {"PAIE_SIMT500_2026-10.txt", "a96ce7b382b45ee77f5cecac7bdb7c128099b422b19d8eccdef42959b14dfc04"},
		exporter.FormatISO20022: {"PAIE_ISO20022_2026-10.xml", "5cfb8cba6e370b6ed846c0bb666090f4d6f8a769be17842c18dcecb6f68b06fb"},
	}
	for format, want := range golden {
		for _, days := range [][2]int{{0, 0}, {1, 31}} {
			file, err := exporter.Generate(sliceRequest(format, days[0], days[1]))
			if err != nil {
				t.Fatalf("%s %v: %v", format, days, err)
			}
			sum := sha256.Sum256(file.Content)
			if file.Name != want.name || hex.EncodeToString(sum[:]) != want.sum {
				t.Fatalf("%s %v: whole-month file changed (name %s)", format, days, file.Name)
			}
		}
	}
}

func TestSliceAmountProration(t *testing.T) {
	t.Parallel()
	october := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name       string
		hire, exit string
		net        int64
		start, end int
		want       int64
		included   bool
	}{
		{"full employment, 1-15 of 31", "", "", 310_000, 1, 15, 150_000, true},
		{"rounds half up", "", "", 100, 1, 15, 48, true},                          // 48.387
		{"0.5 rounds up", "2026-10-30", "", 1, 30, 30, 1, true},                   // 1 × 1/2
		{"cumulative second half", "2026-10-30", "", 3, 31, 31, 1, true},          // 3 − round(3 × 1/2 = 1.5 → 2)
		{"exact amount", "", "", 31, 1, 15, 15, true},                             // 31 × 15/31
		{"hired the 10th, 1-15", "2026-10-10", "", 220_000, 1, 15, 60_000, true},  // 6/22
		{"hired the 10th, 1-9", "2026-10-10", "", 220_000, 1, 9, 0, false},        // before hire
		{"exit the 20th, 16-31", "", "2026-10-20", 200_000, 16, 31, 50_000, true}, // 5/20
		{"exit the 20th, 21-31", "", "2026-10-20", 200_000, 21, 31, 0, false},
		{"hired before the month", "2020-01-01", "", 310_000, 16, 31, 160_000, true},
		// Dates leaving no employment day in the month: the calendar month (the whole-month file pays them).
		{"exit before the month", "", "2026-09-30", 100_000, 1, 31, 100_000, true},
		{"hired after the month", "2026-11-02", "", 310_000, 1, 15, 150_000, true},
		{"unreadable dates ignored", "10/10/2026", "bad", 310_000, 1, 15, 150_000, true},
	}
	for _, c := range cases {
		employee := payroll.Employee{HireDate: c.hire, ExitDate: c.exit}
		got, included := exporter.SliceAmount(c.net, employee, october, c.start, c.end)
		if got != c.want || included != c.included {
			t.Errorf("%s: got %d/%v, want %d/%v", c.name, got, included, c.want, c.included)
		}
	}
	// 100 × 15/31 = 48.387 → 48; 16-31 = 100 − 48 = 52: the halves add up to the month.
	if got, _ := exporter.SliceAmount(100, payroll.Employee{}, october, 16, 31); got != 52 {
		t.Errorf("16-31: got %d, want 52", got)
	}
}

// SlicePresets are the partitions offered by the slice control: quinzaines
// (1–15, 16–end), weeks (1–7, 8–14, 15–21, 22–end), « 7 jours » spans typed
// one after the other (22–28 then 29–end) and free days (any contiguous cut).
func slicePresets(last int) [][][2]int {
	partitions := [][][2]int{
		{{1, 15}, {16, last}},
		{{1, 7}, {8, 14}, {15, 21}, {22, last}},
		{{1, 4}, {5, 19}, {20, 20}, {21, last}},
	}
	if last > 28 {
		partitions = append(partitions, [][2]int{{1, 7}, {8, 14}, {15, 21}, {22, 28}, {29, last}})
	}
	return partitions
}

// Every preset partition sums exactly to the monthly net, for odd nets,
// mid-month hires and exits, and 28/30/31-day months; the transfer file
// (Generate) follows the same rule.
func TestDaySlicePartitionsSumToMonthlyNet(t *testing.T) {
	t.Parallel()
	nets := []int64{1, 3, 7, 99, 100, 101, 12_345, 310_001, 599_999, 1_234_567, -250}
	dates := [][2]string{{"", ""}, {"%s-03", ""}, {"%s-16", ""}, {"", "%s-08"}, {"", "%s-22"}, {"%s-05", "%s-19"}, {"%s-15", "%s-15"}}
	for _, period := range []string{"2026-02", "2028-02", "2026-11", "2026-12"} {
		month, _ := time.Parse("2006-01", period)
		last := time.Date(month.Year(), month.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
		for _, d := range dates {
			employee := payroll.Employee{}
			if d[0] != "" {
				employee.HireDate = fmt.Sprintf(d[0], period)
			}
			if d[1] != "" {
				employee.ExitDate = fmt.Sprintf(d[1], period)
			}
			for _, net := range nets {
				whole, _ := exporter.SliceAmount(net, employee, month, 1, last)
				if whole != net {
					t.Fatalf("%s %+v: whole month %d, want %d", period, d, whole, net)
				}
				for _, partition := range slicePresets(last) {
					var sum int64
					for _, slice := range partition {
						amount, _ := exporter.SliceAmount(net, employee, month, slice[0], slice[1])
						sum += amount
					}
					if sum != net {
						t.Errorf("%s hire/exit %v net %d partition %v: sum %d", period, d, net, partition, sum)
					}
				}
			}
		}
	}
	// The transfer files: the weeks of October add up to the whole-month total.
	whole, err := exporter.Generate(sliceRequest(exporter.FormatSIMT500, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	for _, partition := range slicePresets(31) {
		var total int64
		for _, slice := range partition {
			file, err := exporter.Generate(sliceRequest(exporter.FormatSIMT500, slice[0], slice[1]))
			if err != nil && !strings.HasPrefix(err.Error(), "startDay:") {
				t.Fatal(err)
			}
			total += file.TotalCentimes
		}
		if total != whole.TotalCentimes {
			t.Errorf("partition %v: files total %d, whole month %d", partition, total, whole.TotalCentimes)
		}
	}
}

func TestDaySlicePartialFile(t *testing.T) {
	t.Parallel()
	// 1-15: EMP-001 (hired the 10th) 621500×6/22 = 169500; EMP-002 590000×15/20 = 442500.
	file, err := exporter.Generate(sliceRequest(exporter.FormatSIMT500, 1, 15))
	if err != nil {
		t.Fatal(err)
	}
	if file.RecordCount != 2 || file.TotalCentimes != 612_000 {
		t.Fatalf("records=%d total=%d, want 2 / 612000", file.RecordCount, file.TotalCentimes)
	}
	if file.Name != "PAIE_SIMT500_2026-10-J01A15.txt" {
		t.Fatalf("name %s", file.Name)
	}
	lines := strings.Split(strings.TrimRight(string(file.Content), "\r\n"), "\r\n")
	for _, line := range lines {
		if len(line) != 500 {
			t.Fatalf("SIMT line of %d characters", len(line))
		}
	}
	detail := lines[1]
	if !strings.Contains(detail, "0000000000169500") ||
		!strings.Contains(detail, "PAIE 2026-10 DU 01 AU 15") ||
		!strings.Contains(detail, "SALAIRE 2026-10 DU 01 AU 15") ||
		!strings.Contains(detail, "2026-10-J01A15-0001") {
		t.Fatalf("detail line misses the slice amount or label: %q", detail)
	}

	// 21-31: EMP-002 left on the 20th and is left out.
	file, err = exporter.Generate(sliceRequest(exporter.FormatISO20022, 21, 31))
	if err != nil {
		t.Fatal(err)
	}
	if file.RecordCount != 1 || file.TotalCentimes != 310_750 { // 621500 × 11/22
		t.Fatalf("records=%d total=%d, want 1 / 310750", file.RecordCount, file.TotalCentimes)
	}
	var document struct {
		MsgID    string   `xml:"CstmrCdtTrfInitn>GrpHdr>MsgId"`
		PmtInfID string   `xml:"CstmrCdtTrfInitn>PmtInf>PmtInfId"`
		E2E      []string `xml:"CstmrCdtTrfInitn>PmtInf>CdtTrfTxInf>PmtId>EndToEndId"`
		Ustrd    []string `xml:"CstmrCdtTrfInitn>PmtInf>CdtTrfTxInf>RmtInf>Ustrd"`
	}
	if err := xml.Unmarshal(file.Content, &document); err != nil {
		t.Fatal(err)
	}
	if document.MsgID != "PAIE-2026-10-J21A31-7" || document.PmtInfID != "LOT-2026-10-J21A31" ||
		document.E2E[0] != "2026-10-J21A31-0001" || document.Ustrd[0] != "SALAIRE 2026-10 du 21 au 31" {
		t.Fatalf("ISO ids/labels: %+v", document)
	}
	for _, id := range append([]string{document.MsgID, document.PmtInfID}, document.E2E...) {
		if len(id) > 35 {
			t.Fatalf("ISO id %q longer than 35", id)
		}
	}
}

func TestDaySliceNobodyEmployed(t *testing.T) {
	t.Parallel()
	request := sliceRequest(exporter.FormatSIMT500, 1, 5)
	request.Payroll.Rows[1].Employee.HireDate = "2026-10-12"
	_, err := exporter.Generate(request)
	if err == nil || !strings.Contains(err.Error(), "aucun salarié payé par virement n'a de jour d'emploi du 01 au 05") {
		t.Fatalf("err = %v", err)
	}
}

func TestDaySliceValidation(t *testing.T) {
	t.Parallel()
	cases := []struct {
		format     exporter.Format
		period     string
		start, end int
		prefix     string
	}{
		{exporter.FormatSIMT500, "2026-10", 16, 15, "startDay:"},
		{exporter.FormatSIMT500, "2026-10", 0, 15, "startDay:"},
		{exporter.FormatSIMT500, "2026-10", 1, 0, "endDay:"},
		{exporter.FormatSIMT500, "2026-10", 1, 32, "endDay:"},
		{exporter.FormatISO20022, "2026-02", 1, 29, "endDay:"}, // 28 days in February 2026
		{exporter.FormatSIMT500, "2026-13", 1, 15, "period:"},
		{exporter.FormatSIMT500, " 2026-10", 1, 15, "period:"},
	}
	for _, c := range cases {
		err := exporter.ValidateDaySlice(c.format, c.period, c.start, c.end)
		if err == nil || !strings.HasPrefix(err.Error(), c.prefix) {
			t.Errorf("%s %s %d-%d: err = %v, want prefix %q", c.format, c.period, c.start, c.end, err, c.prefix)
		}
	}
	if err := exporter.ValidateDaySlice(exporter.FormatSIMT500, "2026-02", 1, 28); err != nil {
		t.Errorf("1-28 February: %v", err)
	}
	// Generate enforces it too.
	if _, err := exporter.Generate(sliceRequest(exporter.FormatSIMT500, 20, 10)); err == nil {
		t.Error("Generate accepted start > end")
	}
}

// Only bank transfers take a slice: CSV, CNSS, Sage and the livre de paie stay monthly.
func TestDaySliceRefusedForNonTransferFormats(t *testing.T) {
	t.Parallel()
	for _, format := range []exporter.Format{exporter.FormatCSV, exporter.FormatCNSSControl, exporter.FormatSage100, exporter.FormatLivrePaie} {
		_, err := exporter.Generate(sliceRequest(format, 1, 15))
		if err == nil || !strings.HasPrefix(err.Error(), "startDay:") {
			t.Errorf("%s: err = %v, want the slice refused", format, err)
		}
		if err := exporter.ValidateDaySlice(format, "2026-10", 0, 0); err != nil {
			t.Errorf("%s whole month: %v", format, err)
		}
	}
}

// The demo company (120 employees, hires and exits included) for several pay
// months: for every employee and every preset partition, the slice nets add up
// exactly to the monthly net, and so do the SIMT transfer files.
func TestDaySliceDemoMonthPartitions(t *testing.T) {
	t.Parallel()
	for _, period := range []string{"2026-02", "2026-10", "2026-11", "2026-12"} {
		month, _ := time.Parse("2006-01", period)
		last := time.Date(month.Year(), month.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
		batch, issues := payroll.CalculateBatch(demo.ForPeriod(demo.Employees(120), period))
		if len(issues) != 0 {
			t.Fatalf("%s: %+v", period, issues[0])
		}
		for _, row := range batch.Rows {
			for _, partition := range slicePresets(last) {
				var sum int64
				for _, slice := range partition {
					amount, _ := exporter.SliceAmount(row.NetPay, row.Employee, month, slice[0], slice[1])
					sum += amount
				}
				if sum != row.NetPay {
					t.Errorf("%s %s %v: slices %d, month %d", period, row.Employee.ID, partition, sum, row.NetPay)
				}
			}
		}
		request := demoRequest(t, exporter.FormatSIMT500, 120)
		request.Period, request.Payroll = period, batch
		whole, err := exporter.Generate(request)
		if err != nil {
			t.Fatal(err)
		}
		for _, partition := range slicePresets(last) {
			var total int64
			for _, slice := range partition {
				sliced := request
				sliced.StartDay, sliced.EndDay = slice[0], slice[1]
				file, err := exporter.Generate(sliced)
				if err != nil {
					t.Fatalf("%s %v: %v", period, slice, err)
				}
				total += file.TotalCentimes
			}
			if total != whole.TotalCentimes {
				t.Errorf("%s %v: files %d, whole month %d", period, partition, total, whole.TotalCentimes)
			}
		}
	}
}
