package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/atomicfile"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// SaveNavetteBulk saves many navette cells of one month in one transaction.
func (app *App) SaveNavetteBulk(siteID, month string, entries []store.NavetteEntry) (int, error) {
	user, err := app.requireModule("attendance")
	if err != nil {
		return 0, err
	}
	if err := requireSiteScope(user, siteID); err != nil {
		return 0, err
	}
	for _, entry := range entries {
		if err := app.requireEmployeeSite(user, entry.EmployeeID); err != nil {
			return 0, err
		}
		if err := app.relayAllowStoredEmployee(relaysync.KindNavetteSave, entry.EmployeeID); err != nil {
			return 0, err
		}
	}
	release, err := app.relayEdit(relaysync.KindNavetteSave, siteID)
	defer release()
	if err != nil {
		return 0, err
	}
	saved, err := app.store.SaveNavetteBulk(app.halfDayGateContext(entries), siteID, month, entries)
	if err == nil {
		app.relayEmitNavette(month, entries)
	}
	return saved, err
}

// GetEmployeeNavette returns one employee's navette month (his own site's
// cells), the pay month's status and, with the payroll module, the days and
// hours that month holds for him.
func (app *App) GetEmployeeNavette(employeeID, month string) (store.EmployeeNavette, error) {
	user, err := app.requireModule("attendance")
	if err != nil {
		return store.EmployeeNavette{}, err
	}
	if err := app.requireEmployeeSite(user, employeeID); err != nil {
		return store.EmployeeNavette{}, err
	}
	_, payrollErr := app.requireModule("payroll")
	result, err := app.store.GetEmployeeNavette(app.ctx, employeeID, month, payrollErr == nil)
	if err != nil {
		return store.EmployeeNavette{}, err
	}
	// A restricted poste never reads another site's employee (requireEmployeeSite
	// lets an unknown ID through; the store refused it above).
	if !siteAllowed(user, result.Row.SiteID) {
		return store.EmployeeNavette{}, errSiteRestricted
	}
	return result, nil
}

// FillNavetteDefaults fills empty days with REPO (rest day) or P.
func (app *App) FillNavetteDefaults(siteID, month, employeeID string) (int, error) {
	user, err := app.requireModule("attendance")
	if err != nil {
		return 0, err
	}
	if err := requireSiteScope(user, siteID); err != nil {
		return 0, err
	}
	release, err := app.relayEdit(relaysync.KindNavetteSave, siteID)
	defer release()
	if err != nil {
		return 0, err
	}
	filled, err := app.store.FillNavetteDefaults(app.ctx, siteID, month, employeeID)
	if err == nil && filled > 0 {
		app.relayEmitNavetteMonth(siteID, month, employeeID)
	}
	return filled, err
}

// ApplyNavetteToPeriod writes navette paid days into the draft payroll period.
func (app *App) ApplyNavetteToPeriod(siteID, month string) (int, error) {
	user, err := app.requireModule("attendance")
	if err != nil {
		return 0, err
	}
	if err := requireSiteScope(user, siteID); err != nil {
		return 0, err
	}
	if _, err := app.requireModule("payroll"); err != nil {
		return 0, err
	}
	if err := app.snapshotBefore("navette-paie", "Avant report de la navette dans la paie "+month); err != nil {
		return 0, err
	}
	applied, err := app.store.ApplyNavetteToPeriod(app.ctx, siteID, month)
	if err == nil && applied > 0 {
		app.relayEmitAfter("navette → paie", func(ctx context.Context, engine *relaysync.Engine) error {
			return app.relayEmitPeriodEmployees(ctx, engine, month)
		})
	}
	return applied, err
}

// ExportNavetteCSV returns the navette as CSV text (spreadsheet layout).
func (app *App) ExportNavetteCSV(siteID, month string) (string, error) {
	user, err := app.requireModule("attendance")
	if err != nil {
		return "", err
	}
	if err := requireSiteScope(user, siteID); err != nil {
		return "", err
	}
	return app.store.ExportNavetteCSV(app.ctx, siteID, month)
}

// ImportNavetteCSV imports CSV text into the month.
func (app *App) ImportNavetteCSV(siteID, month, content string) (store.NavetteImportResult, error) {
	user, err := app.requireModule("attendance")
	if err != nil {
		return store.NavetteImportResult{}, err
	}
	if err := requireSiteScope(user, siteID); err != nil {
		return store.NavetteImportResult{}, err
	}
	if err := app.snapshotBefore("import-navette", "Avant import de l'état navette "+month); err != nil {
		return store.NavetteImportResult{}, err
	}
	return app.store.ImportNavetteCSV(store.WithHalfDayRefusal(app.ctx, app.halfDayRefusal(app.ctx)), siteID, month, content)
}

// SaveNavetteCSVFile asks for a destination and writes the navette CSV there.
func (app *App) SaveNavetteCSVFile(siteID, month string) (string, error) {
	content, err := app.ExportNavetteCSV(siteID, month)
	if err != nil {
		return "", err
	}
	path, err := app.saveFileDialog(runtime.SaveDialogOptions{
		Title:           "Exporter l'état navette",
		DefaultFilename: "ETAT_NAVETTE_POINTAGE_" + month + ".csv",
		Filters: []runtime.FileFilter{
			{DisplayName: "Fichier CSV (*.csv)", Pattern: "*.csv"},
		},
	})
	if err != nil {
		return "", fmt.Errorf("ouverture du dialogue d'enregistrement: %w", err)
	}
	if path == "" {
		return "", errors.New("enregistrement annulé")
	}
	if err := atomicfile.WriteFile(path, []byte(content), 0o600); err != nil {
		return "", fmt.Errorf("écriture du fichier: %w", err)
	}
	return path, nil
}

// OpenNavetteCSVFile asks for a CSV file and imports it into the month.
func (app *App) OpenNavetteCSVFile(siteID, month string) (store.NavetteImportResult, error) {
	user, err := app.requireModule("attendance")
	if err != nil {
		return store.NavetteImportResult{}, err
	}
	if err := requireSiteScope(user, siteID); err != nil {
		return store.NavetteImportResult{}, err
	}
	path, err := app.openFileDialog(runtime.OpenDialogOptions{
		Title: "Importer l'état navette " + month,
		Filters: []runtime.FileFilter{
			{DisplayName: "Fichier CSV (*.csv)", Pattern: "*.csv"},
		},
	})
	if err != nil {
		return store.NavetteImportResult{}, fmt.Errorf("ouverture du sélecteur: %w", err)
	}
	if path == "" {
		return store.NavetteImportResult{}, errors.New("import annulé")
	}
	content, err := readImportFile(path, store.MaxNavetteCSVBytes)
	if err != nil {
		return store.NavetteImportResult{}, err
	}
	if err := app.snapshotBefore("import-navette", "Avant import de l'état navette "+month); err != nil {
		return store.NavetteImportResult{}, err
	}
	return app.store.ImportNavetteCSV(store.WithHalfDayRefusal(app.ctx, app.halfDayRefusal(app.ctx)), siteID, month, string(content))
}

// readImportFile reads a chosen import file (CSV), refusing folders and
// files over maxBytes before loading them; errors are French.
func readImportFile(path string, maxBytes int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fileOpenError(err)
	}
	if info.IsDir() {
		return nil, errors.New("ouverture du fichier impossible : c'est un dossier")
	}
	if info.Size() > maxBytes {
		return nil, fmt.Errorf("fichier trop volumineux (%d Mo maximum)", maxBytes>>20)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, fileOpenError(err)
	}
	return content, nil
}

// fileOpenError says in French why a chosen file cannot be read.
func fileOpenError(err error) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return errors.New("ouverture du fichier impossible : fichier introuvable (déplacé ou supprimé ?)")
	case errors.Is(err, fs.ErrPermission):
		return errors.New("ouverture du fichier impossible : accès refusé (vérifiez les droits du fichier)")
	}
	return fmt.Errorf("ouverture du fichier impossible : %w", err)
}

// openImportFile opens a chosen import file for streaming (large employee
// CSVs are never loaded in memory); folders are refused.
func openImportFile(path string) (*os.File, error) {
	input, err := os.Open(path)
	if err != nil {
		return nil, fileOpenError(err)
	}
	if info, err := input.Stat(); err != nil || info.IsDir() {
		_ = input.Close()
		return nil, errors.New("ouverture du fichier impossible : choisissez un fichier CSV, pas un dossier")
	}
	return input, nil
}
