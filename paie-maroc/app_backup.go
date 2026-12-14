package main

import (
	"errors"
	"fmt"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// BackupDatabase saves a consistent copy of the payroll database where the user chooses.
func (app *App) BackupDatabase() (string, error) {
	if _, err := app.requireAdmin(); err != nil {
		return "", err
	}
	path, err := saveFileDialog(app.ctx, runtime.SaveDialogOptions{
		Title:           "Sauvegarder la base de paie",
		DefaultFilename: "RadexPaieRH-sauvegarde-" + time.Now().Format("2006-01-02") + store.BackupExtension,
		Filters:         []runtime.FileFilter{{DisplayName: "Sauvegarde Radex Paie & RH (*" + store.BackupExtension + ")", Pattern: "*" + store.BackupExtension}},
	})
	if err != nil {
		return "", fmt.Errorf("ouverture du dialogue: %w", err)
	}
	if path == "" {
		return "", errors.New("sauvegarde annulée")
	}
	if err := app.store.Backup(app.ctx, path); err != nil {
		return "", err
	}
	return path, nil
}

// BackupCandidate is a chosen backup file and its content summary.
type BackupCandidate struct {
	Path string           `json:"path"`
	Info store.BackupInfo `json:"info"`
}

// ChooseBackupToRestore lets the user pick a backup and returns its summary for confirmation.
func (app *App) ChooseBackupToRestore() (BackupCandidate, error) {
	if _, err := app.requireAdmin(); err != nil {
		return BackupCandidate{}, err
	}
	path, err := openFileDialog(app.ctx, runtime.OpenDialogOptions{
		Title: "Choisir une sauvegarde Radex Paie & RH",
		// New dumps and SQLite-era .db backups are both accepted.
		Filters: []runtime.FileFilter{{
			DisplayName: "Sauvegarde Radex Paie & RH (*" + store.BackupExtension + ", *.db)",
			Pattern:     "*" + store.BackupExtension + ";*.db",
		}},
	})
	if err != nil {
		return BackupCandidate{}, fmt.Errorf("ouverture du dialogue: %w", err)
	}
	if path == "" {
		return BackupCandidate{}, errors.New("restauration annulée")
	}
	info, err := store.InspectBackup(app.ctx, path)
	if err != nil {
		return BackupCandidate{}, err
	}
	return BackupCandidate{Path: path, Info: info}, nil
}

// RestoreDatabase replaces the whole database by a checked backup (new dump or
// SQLite-era .db). A safety backup of the current data is written next to the
// chosen file first; the session must log in again afterwards.
func (app *App) RestoreDatabase(path string) (string, error) {
	if _, err := app.requireAdmin(); err != nil {
		return "", err
	}
	// The relay engine pauses so it reloads the restored sync cursor and
	// re-applies the group's later changes.
	if _, err := store.InspectBackup(app.ctx, path); err != nil {
		return "", err
	}
	if err := app.snapshotBefore("restauration", "Avant restauration d'une sauvegarde"); err != nil {
		return "", err
	}
	resume := app.pauseRelay()
	safety, err := app.store.Restore(app.ctx, path)
	resume()
	if err != nil {
		return safety, err
	}
	app.setSession(0) // the restored base has its own users
	// Configuration files (signature templates, printer, time-clock network)
	// come back with the database; a backup without them leaves them as is.
	files, err := store.BackupConfigFiles(path)
	if err == nil {
		err = app.restoreConfigFiles(files)
	}
	if err != nil {
		return safety, fmt.Errorf("base restaurée ; %w", err)
	}
	return safety, nil
}
