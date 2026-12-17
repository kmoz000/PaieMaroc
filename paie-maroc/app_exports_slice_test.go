package main

import (
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// The App path of the part-month bank transfer: PreviewExport honours the day
// slice for SIMT / ISO 20022 and refuses it for every non-transfer format.
func TestPreviewExportDaySlice(t *testing.T) {
	if testing.Short() {
		t.Skip("simulation annuelle: test long")
	}
	app := newTestApp(t)
	if state, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin Paie", Password: "phrase secrète robuste"}); err != nil || !state.Authenticated {
		t.Fatalf("CreateInitialAdmin() = %+v, %v", state, err)
	}
	result, err := app.store.LoadYearSimulation(app.ctx, 2026)
	if err != nil || len(result.Months) == 0 {
		t.Fatalf("LoadYearSimulation: %v", err)
	}
	settings, err := app.store.GetCompanySettings(app.ctx)
	if err != nil {
		t.Fatal(err)
	}
	company := exporter.Company{Name: settings.Name, AffiliateCNSS: settings.AffiliateCNSS, RIB: settings.RIB, Participant: settings.Participant}
	period := result.Months[len(result.Months)-1].Period
	var employees []payroll.Employee
	if err := app.store.WalkPeriodEmployees(app.ctx, period, func(e payroll.Employee) error {
		employees = append(employees, e)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	input := func(format exporter.Format, start, end int) ExportInput {
		return ExportInput{Format: format, Company: company, Employees: employees, Period: period,
			ExecutionDate: period + "-28", BatchNumber: 1, StartDay: start, EndDay: end}
	}

	for _, format := range []exporter.Format{exporter.FormatSIMT500, exporter.FormatISO20022} {
		whole, err := app.PreviewExport(input(format, 0, 0))
		if err != nil {
			t.Fatalf("%s mois entier: %v", format, err)
		}
		half, err := app.PreviewExport(input(format, 1, 15))
		if err != nil {
			t.Fatalf("%s 1-15: %v", format, err)
		}
		if half.TotalCentimes <= 0 || half.TotalCentimes >= whole.TotalCentimes {
			t.Fatalf("%s: total 1-15 = %d, mois entier = %d", format, half.TotalCentimes, whole.TotalCentimes)
		}
		if half.Name == whole.Name {
			t.Fatalf("%s: a partial file must not reuse the whole-month name %q", format, whole.Name)
		}
		// An explicit 1..last day is the whole month: identical file.
		full, err := app.PreviewExport(input(format, 1, lastDayOf(period)))
		if err != nil || full.ContentBase64 != whole.ContentBase64 {
			t.Fatalf("%s: 1..fin du mois differs from the whole month (%v)", format, err)
		}
	}

	for _, format := range []exporter.Format{exporter.FormatCSV, exporter.FormatCNSSControl, exporter.FormatSage100, exporter.FormatLivrePaie} {
		if _, err := app.PreviewExport(input(format, 1, 15)); err == nil {
			t.Fatalf("%s accepted a day slice", format)
		}
		if _, err := app.PreviewExport(input(format, 0, 0)); err != nil {
			t.Fatalf("%s mois entier: %v", format, err)
		}
	}

	for _, bad := range [][2]int{{16, 15}, {0, 15}, {1, 32}} {
		_, err := app.PreviewExport(input(exporter.FormatSIMT500, bad[0], bad[1]))
		if err == nil || !(strings.HasPrefix(err.Error(), "startDay:") || strings.HasPrefix(err.Error(), "endDay:")) {
			t.Fatalf("slice %v: err = %v", bad, err)
		}
	}
}

func lastDayOf(period string) int {
	year, month := 0, 0
	for i, part := range strings.SplitN(period, "-", 2) {
		n := 0
		for _, c := range part {
			n = n*10 + int(c-'0')
		}
		if i == 0 {
			year = n
		} else {
			month = n
		}
	}
	days := []int{31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}[month-1]
	if month == 2 && (year%4 == 0 && (year%100 != 0 || year%400 == 0)) {
		days = 29
	}
	return days
}
