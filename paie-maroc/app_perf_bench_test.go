package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// BenchmarkUserOperations times the backend side of the operations a user
// waits on, through the Wails-bound App methods, on a demo company of
// PERF_EMPLOYEES employees (default 2000) × 12 months (all but the last
// closed). The JSON size of each result (what crosses the Wails bridge) is
// reported as "bytes/op-json". Run:
//
//	PAIEMAROC_PG_BIN=… go test -p 1 -run '^$' -bench BenchmarkUserOperations -benchtime 10x .
func BenchmarkUserOperations(b *testing.B) {
	count := 2000
	if raw := os.Getenv("PERF_EMPLOYEES"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			count = n
		}
	}
	// PERF_DB_DSN reuses a database seeded by an earlier run (kept, never
	// dropped) so plans can be inspected; never point it at real data.
	dsn, reuse := os.Getenv("PERF_DB_DSN"), true
	if dsn == "" {
		dsn, reuse = pgtest.DSN(b), false
	} else if parsed, err := url.Parse(dsn); err != nil || !strings.HasPrefix(strings.TrimPrefix(parsed.Path, "/"), "perf") ||
		(parsed.Hostname() != "127.0.0.1" && parsed.Hostname() != "localhost" && parsed.Hostname() != "::1") {
		b.Fatal("PERF_DB_DSN: only a loopback database whose name starts with « perf » (it is written to)")
	}
	database, err := store.Open(dsn)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = database.Close() })
	app := &App{appCore: &appCore{ctx: b.Context(), store: database}}
	months := make([]string, 12)
	for i := range months {
		months[i] = fmt.Sprintf("2026-%02d", i+1)
	}
	seeded := false
	if reuse {
		hasData, err := database.HasData(app.ctx)
		if err != nil {
			b.Fatal(err)
		}
		seeded = hasData
	}
	credentials := auth.CreateInput{Username: "admin.perf", DisplayName: "Admin", Password: "phrase secrète robuste"}
	if seeded {
		if _, err := app.Login(credentials.Username, credentials.Password); err != nil {
			b.Fatal(err)
		}
	} else {
		if _, err := app.CreateInitialAdmin(credentials); err != nil {
			b.Fatal(err)
		}
		if _, err := database.LoadDemoData(app.ctx, count, months); err != nil {
			b.Fatal(err)
		}
	}
	draft := months[len(months)-1]
	closed := months[len(months)-2]
	for _, m := range months[:len(months)-1] {
		if p, err := database.GetPeriod(app.ctx, m); err == nil && p.Status != "closed" {
			if err := database.ClosePeriod(app.ctx, m); err != nil {
				b.Fatal(err)
			}
		}
	}
	roster := func(period string) []payroll.Employee {
		var all []payroll.Employee
		cursor := ""
		for {
			page, err := app.ListPeriodEmployees(period, cursor, "", 200)
			if err != nil {
				b.Fatal(err)
			}
			all = append(all, page.Items...)
			if page.NextCursor == "" {
				return all
			}
			cursor = page.NextCursor
		}
	}
	draftRoster := roster(draft)
	settings, err := database.GetCompanySettings(app.ctx)
	if err != nil {
		b.Fatal(err)
	}
	company := exporter.Company{Name: settings.Name, AffiliateCNSS: settings.AffiliateCNSS, RIB: settings.RIB, Participant: settings.Participant}
	edited := draftRoster[len(draftRoster)/2]
	firstID := draftRoster[0].ID

	run := func(name string, op func() (any, error)) {
		b.Run(name, func(b *testing.B) {
			var size int
			for b.Loop() {
				out, err := op()
				if err != nil {
					b.Fatal(err)
				}
				if out != nil {
					encoded, _ := json.Marshal(out)
					size = len(encoded)
				}
			}
			b.ReportMetric(float64(size), "bytes/op-json")
		})
	}
	run("StoreOpen", func() (any, error) {
		s, err := store.Open(dsn)
		if err == nil {
			_ = s.Close()
		}
		return nil, err
	})
	run("ListPeriods", func() (any, error) { return app.ListPeriods() })
	run("GetDashboard12", func() (any, error) { return app.GetDashboard(12) })
	run("ListEmployeesPage", func() (any, error) { return app.ListEmployees("", "", 200) })
	prefix := firstID[:len(firstID)-2] // matricule prefix matching a handful of employees
	run("ListEmployeesPrefix", func() (any, error) { return app.ListEmployees("", prefix, 200) })
	run("SearchEmployees", func() (any, error) { return app.SearchEmployees("ala", "", "", 50) })
	run("OpenMonthFirstPage", func() (any, error) { return app.ListPeriodEmployees(draft, "", "", 200) })
	run("OpenMonthFullRoster", func() (any, error) { return roster(draft), nil })
	run("CalculatePeriodDraft", func() (any, error) { return app.CalculatePeriod(draft, "ALL") })
	run("CalculatePeriodClosed", func() (any, error) { return app.CalculatePeriod(closed, "ALL") })
	run("CalculatePayrollRoster", func() (any, error) { return app.CalculatePayroll(draftRoster) })
	run("SavePeriodEmployee", func() (any, error) {
		edited.OvertimeHours25 = float64((int(edited.OvertimeHours25) + 1) % 5)
		return app.SavePeriodEmployee(draft, edited)
	})
	run("CloseReopenPeriod", func() (any, error) {
		if err := app.ClosePeriod(draft); err != nil {
			return nil, err
		}
		return nil, database.ReopenPeriod(app.ctx, draft)
	})
	// The safety snapshot ClosePeriod / ReopenPeriod take first in the app
	// (no snapshot runtime in tests, so CloseReopenPeriod leaves it out).
	snapshots := store.NewSnapshots(b.TempDir(), database)
	run("SafetySnapshot", func() (any, error) {
		_, _, err := snapshots.TakeBefore(app.ctx, "cloture", "bench")
		return nil, err
	})
	run("ExportSIMT500", func() (any, error) {
		return app.PreviewExport(ExportInput{Format: exporter.FormatSIMT500, Company: company, Employees: draftRoster,
			Period: draft, ExecutionDate: draft + "-28", BatchNumber: 1})
	})
	run("HRDocumentPDF", func() (any, error) {
		return app.RenderHRDocumentPDF(HRDocumentInput{Kind: "attestation_travail", EmployeeID: firstID})
	})
}
