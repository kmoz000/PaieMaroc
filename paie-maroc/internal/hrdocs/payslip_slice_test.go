package hrdocs

import (
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// A part-month bulletin prints the monthly amounts prorated by the same rule as
// the part-month transfer: per partition (quinzaines, weeks) every line, cumul
// and the net add up to the monthly bulletin, and the net equals the transfer.
func TestPayslipSliceViewPartitions(t *testing.T) {
	e := testEmployee()
	e.Period, e.HireDate = "2026-11", "2026-11-04"
	e.OvertimeHours25 = 7.5
	row, err := payroll.Calculate(e)
	if err != nil {
		t.Fatal(err)
	}
	month := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	whole := ViewOf(Payslip{Period: "2026-11", Row: row})
	if whole.Partial || whole.From != "01/11/26" || whole.To != "30/11/26" || whole.Cumuls[0].Label != "Période" || whole.Cumuls[1].Label != "Année" || whole.Note != "" {
		t.Fatalf("whole-month view changed: %+v", whole)
	}
	// Quinzaines, presets weeks, « 7 jours » spans (the fifth cut at the month
	// end) and free days.
	for _, partition := range [][][2]int{{{1, 15}, {16, 30}}, {{1, 7}, {8, 14}, {15, 21}, {22, 30}}, {{1, 7}, {8, 14}, {15, 21}, {22, 28}, {29, 30}}, {{1, 5}, {6, 19}, {20, 30}}} {
		var net, gains, deductions, employer, days int64
		for _, slice := range partition {
			share, ok := exporter.EmploymentShare(row.Employee, month, slice[0], slice[1])
			if !ok {
				t.Fatalf("%v: no employment day", slice)
			}
			slip := Payslip{Period: "2026-11", Row: row, Slice: &PayslipSlice{StartDay: slice[0], EndDay: slice[1], Share: share}}
			view := ViewOf(slip)
			transfer, _ := exporter.SliceAmount(row.NetPay, row.Employee, month, slice[0], slice[1])
			if view.NetPay != transfer {
				t.Fatalf("%v: bulletin net %d, transfer %d", slice, view.NetPay, transfer)
			}
			if !view.Partial || view.Cumuls[1].Label != "Mois entier" || !strings.HasPrefix(view.Cumuls[0].Label, "Du ") ||
				!strings.Contains(view.Note, "non enregistré comme payé") {
				t.Fatalf("%v: view %+v", slice, view)
			}
			net += view.NetPay
			days += int64(view.Cumuls[0].Days*100 + 0.5)
			for _, line := range view.Lines {
				if line.Total {
					continue
				}
				gains += line.Gain
				deductions += line.Deduction
				employer += line.Employer
			}
		}
		var wantGains, wantDeductions, wantEmployer int64
		for _, line := range whole.Lines {
			if !line.Total {
				wantGains, wantDeductions, wantEmployer = wantGains+line.Gain, wantDeductions+line.Deduction, wantEmployer+line.Employer
			}
		}
		if net != row.NetPay || gains != wantGains || deductions != wantDeductions || employer != wantEmployer || days != int64(row.Employee.DaysWorked)*100 {
			t.Errorf("partition %v: net %d/%d gains %d/%d deductions %d/%d employer %d/%d days %d/%d", partition,
				net, row.NetPay, gains, wantGains, deductions, wantDeductions, employer, wantEmployer, days, row.Employee.DaysWorked*100)
		}
	}

	share, _ := exporter.EmploymentShare(row.Employee, month, 1, 15)
	slip := Payslip{Period: "2026-11", Row: row, Slice: &PayslipSlice{StartDay: 1, EndDay: 15, Share: share}}
	if got := slip.FileName(); !strings.HasPrefix(got, "Bulletin_2026-11-J01A15_") {
		t.Errorf("file name %q", got)
	}
	text := uncompressed(t, func() (PDF, error) { return RenderPayslipsPDF(testCompany(), Letterhead{}, []Payslip{slip}) })
	for _, want := range []string{"du 01/11/26 au 15/11/26", "Mois entier", "Du 01 au 15", "Bulletin partiel"} {
		if !strings.Contains(text, want) {
			t.Errorf("part-month PDF misses %q", want)
		}
	}
	if !strings.Contains(uncompressed(t, func() (PDF, error) {
		return RenderPayslipsPDF(testCompany(), Letterhead{}, []Payslip{{Period: "2026-11", Row: row}})
	}), "Année") {
		t.Fatal("the whole-month PDF must print the year row (else the check below is vacuous)")
	}
	if strings.Contains(text, "Année") {
		t.Error("part-month PDF must not print a year-to-date row")
	}
}

// A slice prints days worked in half days: 26 days, days 1 to 18 of 31 is
// 15,00 (26 × 18 / 31 = 15,10 before), and the parts still add up to 26.
func TestPayslipSliceDaysInHalfDays(t *testing.T) {
	e := testEmployee()
	e.Period, e.HireDate, e.DaysWorked = "2026-12", "2025-09-01", 26
	row, err := payroll.Calculate(e)
	if err != nil {
		t.Fatal(err)
	}
	month := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	var halves int
	for i, slice := range [][2]int{{1, 18}, {19, 31}} {
		share, _ := exporter.EmploymentShare(row.Employee, month, slice[0], slice[1])
		view := ViewOf(Payslip{Period: "2026-12", Row: row, Slice: &PayslipSlice{StartDay: slice[0], EndDay: slice[1], Share: share}})
		days := view.Cumuls[0].Days
		if days*2 != float64(int(days*2)) {
			t.Fatalf("%v: %v days is not a whole number of half days", slice, days)
		}
		if i == 0 && (view.Lines[0].Code != "30" || view.Lines[0].Number != "15,00" || days != 15) {
			t.Fatalf("1-18: line %+v, cumul %v days", view.Lines[0], days)
		}
		halves += int(days * 2)
	}
	if halves != 52 {
		t.Fatalf("slices add up to %v days, want 26", float64(halves)/2)
	}
}
