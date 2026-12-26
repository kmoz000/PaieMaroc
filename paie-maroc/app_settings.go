package main

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/atomicfile"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// GetCompanySettings returns the employer identity and Sage accounting mapping.
func (app *App) GetCompanySettings() (store.CompanySettings, error) {
	if _, err := app.requireAnyModule(modulesCompany...); err != nil {
		return store.CompanySettings{}, err
	}
	return app.store.GetCompanySettings(app.ctx)
}

// SaveCompanySettings persists the employer identity and Sage mapping (administrators only).
func (app *App) SaveCompanySettings(settings store.CompanySettings) (store.CompanySettings, error) {
	return app.saveCompanySettings(settings, nil)
}

// SaveCompanySettingsEdit saves the settings edited in a form: only the
// fields changed in the form (versus base, as loaded) go over the current
// settings, so a change received meanwhile on another field is kept.
func (app *App) SaveCompanySettingsEdit(base, settings store.CompanySettings) (store.CompanySettings, error) {
	current, err := app.store.GetCompanySettings(app.ctx)
	if err != nil {
		return store.CompanySettings{}, err
	}
	var merged store.CompanySettings
	edited, err := formEdit(base, settings, current, &merged)
	if err != nil {
		return store.CompanySettings{}, err
	}
	return app.saveCompanySettings(merged, edited)
}

func (app *App) saveCompanySettings(settings store.CompanySettings, edited []string) (store.CompanySettings, error) {
	if _, err := app.requireAdmin(); err != nil {
		return store.CompanySettings{}, err
	}
	if err := app.refuseSeniorityDefaultOff(app.ctx, settings); err != nil {
		return store.CompanySettings{}, err
	}
	release, err := app.relayEdit(relaysync.KindSettingsSave, "ALL")
	defer release()
	if err != nil {
		return store.CompanySettings{}, err
	}
	saved, err := app.store.SaveCompanySettings(app.ctx, settings)
	if err == nil {
		app.relayEmitEdited(relaysync.KindSettingsSave, "ALL", saved, edited)
	}
	return saved, err
}

// DefaultSageConfig returns the standard CGNC payroll accounts.
func (app *App) DefaultSageConfig() exporter.SageConfig {
	return exporter.DefaultSageConfig()
}

// SaveSageConfigKit saves the Sage 100 i7 configuration kit (ZIP): the chart
// of the payroll accounts built from config (the mapping shown in the settings
// form, saved or not) and the guide to create the format paramétrable.
func (app *App) SaveSageConfigKit(config exporter.SageConfig) (SavedFile, error) {
	if _, err := app.requireAnyModule(modulesCompany...); err != nil {
		return SavedFile{}, err
	}
	return app.saveBytes("Enregistrer le kit de configuration Sage 100", exporter.SageKitZipName, "Archive ZIP", "*.zip", func() ([]byte, error) {
		return exporter.SageConfigKit(config, time.Now())
	})
}

// GetDashboard returns workforce distributions and payroll trends for the last months.
func (app *App) GetDashboard(months int) (store.Dashboard, error) {
	if _, err := app.requireAnyModuleAllSites(modulesDashboard...); err != nil {
		return store.Dashboard{}, err
	}
	return app.store.Dashboard(app.ctx, months)
}

// GetEmployeeCumuls returns year-to-date payroll totals for a payslip.
func (app *App) GetEmployeeCumuls(period, employeeID string) (store.Cumuls, error) {
	user, err := app.requireAnyModule(modulesEmployeeData...)
	if err != nil {
		return store.Cumuls{}, err
	}
	if err := app.requireEmployeeSite(user, employeeID); err != nil {
		return store.Cumuls{}, err
	}
	return app.store.EmployeeCumuls(app.ctx, period, employeeID)
}

func (app *App) sageConfig() exporter.SageConfig {
	if app.store == nil {
		return exporter.DefaultSageConfig()
	}
	settings, err := app.store.GetCompanySettings(app.ctx)
	if err != nil {
		return exporter.DefaultSageConfig()
	}
	return settings.Sage
}

// GetAnnualSummary returns the yearly per-employee totals (basis of the état 9421).
func (app *App) GetAnnualSummary(year string) ([]store.AnnualRow, error) {
	if _, err := app.requireAnyModuleAllSites(modulesEmployeeData...); err != nil {
		return nil, err
	}
	return app.store.AnnualSummary(app.ctx, year)
}

// SaveAnnualSummary writes the yearly statement as an Excel-friendly CSV chosen by the user.
func (app *App) SaveAnnualSummary(year string) (string, error) {
	rows, err := app.GetAnnualSummary(year)
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", errors.New("aucune paie enregistrée pour cette année")
	}
	content, err := buildAnnualSummaryCSV(rows)
	if err != nil {
		return "", err
	}
	path, err := app.saveFileDialog(runtime.SaveDialogOptions{
		Title:           "Enregistrer l'état annuel des salaires",
		DefaultFilename: "ETAT_ANNUEL_SALAIRES_" + year + ".csv",
	})
	if err != nil {
		return "", fmt.Errorf("ouverture du dialogue d'enregistrement: %w", err)
	}
	if path == "" {
		return "", errors.New("enregistrement annulé")
	}
	if err := atomicfile.WriteFile(path, content, 0o600); err != nil {
		return "", fmt.Errorf("écriture de l'état annuel: %w", err)
	}
	return path, nil
}

// LoadDemoData seeds an empty database with a realistic demo company (administrators only).
func (app *App) LoadDemoData(employeeCount int) (store.DemoSeedResult, error) {
	if _, err := app.requireAdmin(); err != nil {
		return store.DemoSeedResult{}, err
	}
	if err := app.snapshotBefore("demo", "Avant chargement des données de démonstration"); err != nil {
		return store.DemoSeedResult{}, err
	}
	return app.store.LoadDemoData(app.ctx, employeeCount, nil)
}

// buildAnnualSummaryCSV renders the annual statement for Excel (BOM, ";"); free
// text cells are neutralised against spreadsheet formulas.
// daysFR prints days to the half day with a French decimal comma (25,5).
func daysFR(days float64) string {
	return strings.Replace(strconv.FormatFloat(days, 'f', -1, 64), ".", ",", 1)
}

func buildAnnualSummaryCSV(rows []store.AnnualRow) ([]byte, error) {
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	writer := csv.NewWriter(&buf)
	writer.Comma = ';'
	writer.UseCRLF = true
	amount := func(c int64) string { return strings.Replace(fmt.Sprintf("%.2f", float64(c)/100), ".", ",", 1) }
	_ = writer.Write([]string{"Matricule", "Nom", "Prénom", "CIN", "N° CNSS", "Adresse", "Mois", "Jours",
		"Salaire brut", "Éléments exonérés", "Base CNSS", "Cotisations salariales", "Frais professionnels",
		"Net imposable", "Réduction charges de famille", "IR retenu", "Net payé", "Charges patronales"})
	for _, r := range rows {
		_ = writer.Write([]string{safeAttendanceSpreadsheetCell(r.EmployeeID), safeAttendanceSpreadsheetCell(r.LastName),
			safeAttendanceSpreadsheetCell(r.FirstName), safeAttendanceSpreadsheetCell(r.CIN),
			safeAttendanceSpreadsheetCell(r.CNSS), safeAttendanceSpreadsheetCell(r.Address),
			fmt.Sprint(r.Months), daysFR(r.DaysWorked), amount(r.Gross), amount(r.Exempt), amount(r.CNSSBase),
			amount(r.EmployeeSocial), amount(r.ProfessionalExpense), amount(r.NetTaxable), amount(r.FamilyRelief),
			amount(r.IncomeTax), amount(r.NetPay), amount(r.EmployerCharges)})
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
