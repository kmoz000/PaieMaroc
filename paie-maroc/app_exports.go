package main

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/atomicfile"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/osperm"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// MultiPeriodExportInput selects several pay months for a single bank export.
// Each period becomes its own file inside the ZIP (see SaveMultiPeriodExport).
type MultiPeriodExportInput struct {
	Format      exporter.Format  `json:"format"`
	Company     exporter.Company `json:"company"`
	Periods     []string         `json:"periods"`
	BatchNumber int              `json:"batchNumber"`
	// SiteID limits every period to one site ("" or "ALL" = every site), like
	// the site selector of the payroll pages.
	SiteID string `json:"siteId"`
}

// MultiPeriodExportResult is the outcome of a multi-period bank export.
type MultiPeriodExportResult struct {
	Path          string                 `json:"path"`
	RecordCount   int                    `json:"recordCount"`
	TotalCentimes int64                  `json:"totalCentimes"`
	FileCount     int                    `json:"fileCount"`
	Contract      string                 `json:"contract"`
	Entries       []exporter.BundleEntry `json:"entries"`
	Warnings      []exporter.Warning     `json:"warnings"`
}

// AnalyticsExportInput selects the pay months (and optional site) of a payroll
// analytics summary.
type AnalyticsExportInput struct {
	Periods []string `json:"periods"`
	SiteID  string   `json:"siteId"`
}

// AnalyticsExportResult is the outcome of an analytics summary export.
type AnalyticsExportResult struct {
	Path        string             `json:"path"`
	RowCount    int                `json:"rowCount"`
	PeriodCount int                `json:"periodCount"`
	Warnings    []exporter.Warning `json:"warnings"`
}

// employeeSite is the site of an employee as the payroll pages show it (a
// blank site is the main site, "SITE-01").
func employeeSite(e payroll.Employee) string {
	if site := strings.TrimSpace(e.SiteID); site != "" {
		return site
	}
	return "SITE-01"
}

// exportWalker yields the calculated payroll rows of the streaming export:
// one period (or the master file when period is blank), limited to one site
// unless site is blank or "ALL". In a period, an employee that cannot be
// calculated is reported to skipped (may be nil) and left out instead of
// aborting the whole file.
func (app *App) exportWalker(period, site string, skipped func(exporter.Warning)) func(context.Context, func(payroll.Result) error) error {
	walker := app.store.WalkPayroll
	if period = strings.TrimSpace(period); period != "" {
		walker = func(ctx context.Context, yield func(payroll.Result) error) error {
			return app.store.WalkPeriodEmployees(ctx, period, func(emp payroll.Employee) error {
				res, calcErr := payroll.Calculate(emp)
				if calcErr != nil {
					if skipped != nil {
						skipped(exporter.Warning{EmployeeID: emp.ID, Employee: strings.TrimSpace(emp.LastName + " " + emp.FirstName),
							Field: "grossCentimes", Message: calcErr.Error(), Action: exporter.ActionExcluded})
					}
					return nil
				}
				return yield(res)
			})
		}
	}
	if site = strings.TrimSpace(site); site == "" || site == "ALL" {
		return walker
	}
	return func(ctx context.Context, yield func(payroll.Result) error) error {
		return walker(ctx, func(row payroll.Result) error {
			if employeeSite(row.Employee) != site {
				return nil
			}
			return yield(row)
		})
	}
}

// normalizeExportPeriods validates, de-duplicates and sorts the periods a
// multi-period / analytics export was asked for. The period strings reach a
// zip entry name and a filename, so they are checked against the store (they
// may come from MCP). Periods are "AAAA-MM", so a lexical sort is chronological.
func (app *App) normalizeExportPeriods(periods []string) ([]string, error) {
	seen := map[string]bool{}
	cleaned := make([]string, 0, len(periods))
	for _, period := range periods {
		period = strings.TrimSpace(period)
		if period == "" || seen[period] {
			continue
		}
		if err := app.store.RequirePeriod(app.ctx, period); err != nil {
			return nil, fmt.Errorf("période %s : %w", period, err)
		}
		seen[period] = true
		cleaned = append(cleaned, period)
	}
	if len(cleaned) == 0 {
		return nil, errors.New("sélectionnez au moins une période")
	}
	if len(cleaned) > 60 {
		return nil, errors.New("sélectionnez au plus 60 périodes à la fois")
	}
	sort.Strings(cleaned)
	return cleaned, nil
}

// collectPeriodEmployees reads one saved pay month, limited to one site ("" or
// "ALL" = every site), into memory. Read-only; the period must already exist
// (normalizeExportPeriods checks it).
func (app *App) collectPeriodEmployees(period, siteID string) ([]payroll.Employee, error) {
	site := strings.TrimSpace(siteID)
	all := site == "" || site == "ALL"
	employees := []payroll.Employee{}
	err := app.store.WalkPeriodEmployees(app.ctx, period, func(employee payroll.Employee) error {
		if !all && employeeSite(employee) != site {
			return nil
		}
		if len(employees) >= 10_000 {
			return fmt.Errorf("plus de 10 000 salariés dans la période %s : utilisez l'export massif sur disque", period)
		}
		employees = append(employees, employee)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return employees, nil
}

// periodBatch computes a saved pay month (optionally one site) into a
// BatchResult, exactly like a single-period export: employees that cannot be
// calculated are left out and returned as warnings. Read-only.
func (app *App) periodBatch(period, siteID string) (payroll.BatchResult, []exporter.Warning, error) {
	employees, err := app.collectPeriodEmployees(period, siteID)
	if err != nil {
		return payroll.BatchResult{}, nil, err
	}
	batch, warnings := exporter.BuildBatch(employees)
	return batch, warnings, nil
}

// periodWarnings prefixes warnings with their pay period (multi-period exports).
func periodWarnings(period string, warnings []exporter.Warning) []exporter.Warning {
	out := make([]exporter.Warning, 0, len(warnings))
	for _, warning := range warnings {
		warning.Message = period + " · " + warning.Message
		out = append(out, warning)
	}
	return out
}

// SaveMultiPeriodExport generates one bank transfer file per selected pay period
// (SIMT 500, ISO 20022 or CSV) and writes them to a single ZIP the user chooses.
// Each period keeps its own execution date (the 28th) and lot number; periods
// are never merged into one file because a SIMT header carries a single date,
// lot and control total. Transfer files only include employees paid by transfer.
func (app *App) SaveMultiPeriodExport(input MultiPeriodExportInput) (MultiPeriodExportResult, error) {
	if _, err := app.requireAnyModuleAllSites(modulesExports...); err != nil {
		return MultiPeriodExportResult{}, err
	}
	switch input.Format {
	case exporter.FormatSIMT500, exporter.FormatISO20022, exporter.FormatCSV:
	default:
		return MultiPeriodExportResult{}, errors.New("l'export multi-périodes n'est disponible que pour SIMT 500, ISO 20022 et CSV")
	}
	periods, err := app.normalizeExportPeriods(input.Periods)
	if err != nil {
		return MultiPeriodExportResult{}, err
	}
	generationStart := time.Now()
	requests := make([]exporter.Request, 0, len(periods))
	warnings := []exporter.Warning{}
	for index, period := range periods {
		batch, batchWarnings, batchErr := app.periodBatch(period, input.SiteID)
		if batchErr != nil {
			return MultiPeriodExportResult{}, fmt.Errorf("période %s : %w", period, batchErr)
		}
		warnings = exporter.AppendWarnings(warnings, periodWarnings(period, batchWarnings)...)
		executionAt, parseErr := time.Parse("2006-01-02", period+"-28")
		if parseErr != nil {
			return MultiPeriodExportResult{}, fmt.Errorf("période %s : date d'exécution invalide", period)
		}
		batchNumber := input.BatchNumber + index
		if batchNumber < 0 || batchNumber > 9999 {
			return MultiPeriodExportResult{}, errors.New("le numéro de lot dépasse 9999 pour cette sélection : réduisez le numéro de départ ou le nombre de périodes")
		}
		requests = append(requests, exporter.Request{
			Format:      input.Format,
			Company:     input.Company,
			Payroll:     batch,
			Period:      period,
			ExecutionAt: executionAt,
			BatchNumber: batchNumber,
			Sage:        app.sageConfig(),
		})
	}
	// Build the whole ZIP before the save dialog: rows that would make a file
	// invalid (missing RIB, bad key…) are left out with a warning; only a
	// selection with nothing to write at all is refused, without asking for a path.
	bundle, err := exporter.GenerateBundle(requests)
	if err != nil {
		return MultiPeriodExportResult{}, err
	}
	warnings = exporter.AppendWarnings(warnings, bundle.Warnings...)
	telemetrySince("export", generationStart) // generation only, before the save dialog
	path, err := app.saveFileDialog(runtime.SaveDialogOptions{
		Title:           "Enregistrer l'export multi-périodes",
		DefaultFilename: bundle.Name,
	})
	if err != nil {
		return MultiPeriodExportResult{}, fmt.Errorf("ouverture du dialogue d'enregistrement: %w", err)
	}
	if path == "" {
		return MultiPeriodExportResult{}, errors.New("enregistrement annulé")
	}
	if err := writeExportFile(path, bundle.Content); err != nil {
		return MultiPeriodExportResult{}, err
	}
	return MultiPeriodExportResult{
		Path:          path,
		RecordCount:   bundle.RecordCount,
		TotalCentimes: bundle.TotalCentimes,
		FileCount:     len(bundle.Entries),
		Contract:      bundle.Contract,
		Entries:       bundle.Entries,
		Warnings:      warnings,
	}, nil
}

// SaveAnalyticsExport writes a payroll analytics summary (one line per site and
// per selected period: effectif, brut, retenues, net — avec la ventilation
// virement / espèces — et charges patronales) as an Excel-friendly CSV. It runs
// alongside the raw virement file and never replaces it.
func (app *App) SaveAnalyticsExport(input AnalyticsExportInput) (AnalyticsExportResult, error) {
	if _, err := app.requireAnyModuleAllSites(modulesExports...); err != nil {
		return AnalyticsExportResult{}, err
	}
	periods, err := app.normalizeExportPeriods(input.Periods)
	if err != nil {
		return AnalyticsExportResult{}, err
	}
	generationStart := time.Now()
	rows := []exporter.AnalyticsRow{}
	warnings := []exporter.Warning{}
	for _, period := range periods {
		employees, collectErr := app.collectPeriodEmployees(period, input.SiteID)
		if collectErr != nil {
			return AnalyticsExportResult{}, fmt.Errorf("période %s : %w", period, collectErr)
		}
		bySite := map[string][]payroll.Employee{}
		order := []string{}
		for _, employee := range employees {
			site := employeeSite(employee)
			if _, ok := bySite[site]; !ok {
				order = append(order, site)
			}
			bySite[site] = append(bySite[site], employee)
		}
		sort.Strings(order)
		for _, site := range order {
			batch, batchWarnings := exporter.BuildBatch(bySite[site])
			// One rules warning per period, not one per site.
			warnings = exporter.AppendNewWarnings(warnings, periodWarnings(period, batchWarnings)...)
			var transfer, cash int64
			for _, row := range batch.Rows {
				if row.Employee.PaidByTransfer() {
					transfer += row.NetPay
				} else {
					cash += row.NetPay
				}
			}
			rows = append(rows, exporter.AnalyticsRow{
				Period:          period,
				Site:            site,
				Headcount:       len(batch.Rows),
				Gross:           batch.GrossTotalCentimes,
				EmployeeSocial:  batch.EmployeeSocialTotal,
				IncomeTax:       batch.IncomeTaxTotal,
				Deductions:      batch.GrossTotalCentimes - batch.NetTotalCentimes,
				Net:             batch.NetTotalCentimes,
				TransferNet:     transfer,
				CashNet:         cash,
				EmployerCharges: batch.EmployerChargesTotal,
				EmployerCost:    batch.EmployerCostCentimes,
			})
		}
	}
	companyName := ""
	if settings, settingsErr := app.store.GetCompanySettings(app.ctx); settingsErr == nil {
		companyName = settings.Name
	}
	file, err := exporter.GenerateAnalytics(companyName, rows)
	if err != nil {
		return AnalyticsExportResult{}, err
	}
	telemetrySince("export", generationStart) // generation only, before the save dialog
	path, err := app.saveFileDialog(runtime.SaveDialogOptions{
		Title:           "Enregistrer la synthèse analytique de paie",
		DefaultFilename: file.Name,
	})
	if err != nil {
		return AnalyticsExportResult{}, fmt.Errorf("ouverture du dialogue d'enregistrement: %w", err)
	}
	if path == "" {
		return AnalyticsExportResult{}, errors.New("enregistrement annulé")
	}
	if err := writeExportFile(path, file.Content); err != nil {
		return AnalyticsExportResult{}, err
	}
	return AnalyticsExportResult{Path: path, RowCount: len(rows), PeriodCount: len(periods), Warnings: warnings}, nil
}

// writeExportFile writes a generated export where the user chose, with a
// message that says what to do when the system refuses the folder.
func writeExportFile(path string, content []byte) error {
	if err := atomicfile.WriteFile(path, content, 0o600); err != nil {
		if osperm.IsPermissionError(err) {
			return errors.New("écriture refusée par le système dans ce dossier : autorisez l'accès aux fichiers dans Paramètres › Autorisations système, ou choisissez un autre dossier")
		}
		return fmt.Errorf("écriture du fichier: %w", err)
	}
	return nil
}
