package main

import (
	"errors"
	"fmt"
	"os"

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
	}
	return app.store.SaveNavetteBulk(app.ctx, siteID, month, entries)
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
	return app.store.FillNavetteDefaults(app.ctx, siteID, month, employeeID)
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
	return app.store.ApplyNavetteToPeriod(app.ctx, siteID, month)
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
	return app.store.ImportNavetteCSV(app.ctx, siteID, month, content)
}

// SaveNavetteCSVFile asks for a destination and writes the navette CSV there.
func (app *App) SaveNavetteCSVFile(siteID, month string) (string, error) {
	content, err := app.ExportNavetteCSV(siteID, month)
	if err != nil {
		return "", err
	}
	path, err := runtime.SaveFileDialog(app.ctx, runtime.SaveDialogOptions{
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
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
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
	path, err := runtime.OpenFileDialog(app.ctx, runtime.OpenDialogOptions{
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
	content, err := os.ReadFile(path)
	if err != nil {
		return store.NavetteImportResult{}, fmt.Errorf("ouverture CSV: %w", err)
	}
	return app.store.ImportNavetteCSV(app.ctx, siteID, month, string(content))
}
