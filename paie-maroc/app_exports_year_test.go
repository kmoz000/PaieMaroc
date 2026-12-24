package main

import (
	"bytes"
	"encoding/base64"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// Every « Contrôler et exporter » format, for every closed month of the
// one-year simulation (3 sites), for all sites and for each site: the files
// generate, their control totals equal the closed month, and the PDFs render.
func TestYearExportsEveryFormatEveryMonth(t *testing.T) {
	if testing.Short() {
		t.Skip("simulation annuelle: test long")
	}
	app := newTestApp(t)
	if state, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin Paie", Password: "phrase secrète robuste"}); err != nil || !state.Authenticated {
		t.Fatalf("CreateInitialAdmin() = %+v, %v", state, err)
	}
	result, err := app.store.LoadYearSimulation(app.ctx, 2026)
	if err != nil {
		t.Fatalf("LoadYearSimulation: %v", err)
	}
	settings, err := app.store.GetCompanySettings(app.ctx)
	if err != nil {
		t.Fatal(err)
	}
	sites, err := app.store.ListSites(app.ctx)
	if err != nil || len(sites) < 3 {
		t.Fatalf("sites = %d, %v", len(sites), err)
	}
	company := exporter.Company{Name: settings.Name, AffiliateCNSS: settings.AffiliateCNSS, RIB: settings.RIB, Participant: settings.Participant}
	formats := []exporter.Format{exporter.FormatSIMT500, exporter.FormatCSV, exporter.FormatISO20022, exporter.FormatCNSSControl, exporter.FormatSage100, exporter.FormatLivrePaie}
	for _, facts := range result.Months {
		period := facts.Period
		all := []payroll.Employee{}
		if err := app.store.WalkPeriodEmployees(app.ctx, period, func(e payroll.Employee) error {
			all = append(all, e)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if len(all) != facts.Headcount {
			t.Fatalf("%s: %d salariés, attendu %d", period, len(all), facts.Headcount)
		}
		scopes := map[string][]payroll.Employee{"ALL": all}
		for _, site := range sites {
			for _, e := range all {
				if e.SiteID == site.ID {
					scopes[site.ID] = append(scopes[site.ID], e)
				}
			}
		}
		for scope, employees := range scopes {
			if len(employees) == 0 {
				continue
			}
			var net, gross int64
			for _, e := range employees {
				row, err := payroll.Calculate(e)
				if err != nil {
					t.Fatal(err)
				}
				net += row.NetPay
				gross += row.Employee.GrossCentimes
			}
			if scope == "ALL" && net != facts.NetCentimes {
				t.Errorf("%s: net recalculé %d ≠ net clôturé %d", period, net, facts.NetCentimes)
			}
			// « Export massif » of the same scope (site selector of the payroll page).
			execution, _ := time.Parse("2006-01-02", period+"-28")
			var streamed bytes.Buffer
			stream, err := exporter.Stream(app.ctx, exporter.StreamRequest{Format: exporter.FormatCSV, Company: company, Period: period,
				ExecutionAt: execution, BatchNumber: 1}, app.exportWalker(period, scope, nil), &streamed)
			if err != nil || stream.RecordCount != int64(len(employees)) || stream.TotalCentimes != net {
				t.Errorf("%s %s export massif: %d lignes, total %d (attendu %d / %d), %v", period, scope, stream.RecordCount, stream.TotalCentimes, len(employees), net, err)
			}
			for _, format := range formats {
				preview, err := app.PreviewExport(ExportInput{Format: format, Company: company, Employees: employees, Period: period,
					ExecutionDate: period + "-28", BatchNumber: 1})
				if err != nil {
					t.Errorf("%s %s %s: %v", period, scope, format, err)
					continue
				}
				content, _ := base64.StdEncoding.DecodeString(preview.ContentBase64)
				if len(content) == 0 {
					t.Errorf("%s %s %s: fichier vide", period, scope, format)
				}
				want := net // bank files and CSV: net to pay; Livre: gross
				if format == exporter.FormatLivrePaie {
					want = gross
				}
				if format != exporter.FormatSage100 && format != exporter.FormatCNSSControl && preview.TotalCentimes != want {
					t.Errorf("%s %s %s: total %d ≠ %d", period, scope, format, preview.TotalCentimes, want)
				}
				if format == exporter.FormatSIMT500 {
					for i, line := range strings.Split(strings.TrimSuffix(string(content), "\r\n"), "\r\n") {
						if len(line) != 500 {
							t.Errorf("%s %s SIMT500 ligne %d: %d caractères", period, scope, i+1, len(line))
							break
						}
					}
				}
				if format == exporter.FormatSage100 {
					var debit, credit int64
					for _, line := range strings.Split(string(content), "\r\n") {
						cols := strings.Split(line, ";")
						if len(cols) < 11 || (cols[0] != settings.Sage.JournalCode && cols[0] != "OD") {
							continue
						}
						debit += centimes(cols[9])
						credit += centimes(cols[10])
					}
					if debit == 0 || debit != credit {
						t.Errorf("%s %s Sage déséquilibré: %d / %d", period, scope, debit, credit)
					}
				}
			}
		}
		livre, err := app.RenderLivrePDF(period)
		if err != nil {
			t.Errorf("%s livre PDF: %v", period, err)
		} else if data, _ := base64.StdEncoding.DecodeString(livre.PDFBase64); !bytes.HasPrefix(data, []byte("%PDF-")) {
			t.Errorf("%s livre PDF invalide", period)
		}
		slips, err := app.RenderPayslipsPDF(PayslipExportRequest{Period: period})
		if err != nil {
			t.Errorf("%s bulletins PDF: %v", period, err)
		} else if slips.Pages < (facts.Headcount+1)/2 { // two payslips per A4 sheet
			t.Errorf("%s bulletins: %d pages pour %d salariés", period, slips.Pages, facts.Headcount)
		}
	}
	annual, err := app.GetAnnualSummary("2026")
	if err != nil || len(annual) == 0 {
		t.Fatalf("état annuel: %d lignes, %v", len(annual), err)
	}
	var annualNet, monthsNet int64
	for _, row := range annual {
		annualNet += row.NetPay
	}
	for _, facts := range result.Months {
		monthsNet += facts.NetCentimes
	}
	if annualNet != monthsNet {
		t.Errorf("état annuel net %d ≠ somme des mois %d", annualNet, monthsNet)
	}
}

func centimes(value string) int64 {
	value = strings.TrimSpace(strings.ReplaceAll(value, ",", "."))
	if value == "" {
		return 0
	}
	f, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0
	}
	if f < 0 {
		return int64(f*100 - 0.5)
	}
	return int64(f*100 + 0.5)
}
