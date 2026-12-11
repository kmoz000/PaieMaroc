package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func (app *App) databasePath() string {
	return filepath.Join(filepath.Dir(app.printingConfigPath), "paie-maroc.db")
}

// BackupDatabase saves a consistent copy of the payroll database where the user chooses.
func (app *App) BackupDatabase() (string, error) {
	if _, err := app.requireAdmin(); err != nil {
		return "", err
	}
	path, err := runtime.SaveFileDialog(app.ctx, runtime.SaveDialogOptions{
		Title:           "Sauvegarder la base de paie",
		DefaultFilename: "PaieMaroc-sauvegarde-" + time.Now().Format("2006-01-02") + ".db",
		Filters:         []runtime.FileFilter{{DisplayName: "Sauvegarde PaieMaroc (*.db)", Pattern: "*.db"}},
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
	path, err := runtime.OpenFileDialog(app.ctx, runtime.OpenDialogOptions{
		Title:   "Choisir une sauvegarde PaieMaroc",
		Filters: []runtime.FileFilter{{DisplayName: "Sauvegarde PaieMaroc (*.db)", Pattern: "*.db"}},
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

// RestoreDatabase replaces the live database by a checked backup. A safety copy of the
// current base is kept next to it; the session must log in again afterwards.
func (app *App) RestoreDatabase(path string) (string, error) {
	if _, err := app.requireAdmin(); err != nil {
		return "", err
	}
	if _, err := store.InspectBackup(app.ctx, path); err != nil {
		return "", err
	}
	live := app.databasePath()
	if err := app.store.Close(); err != nil {
		return "", fmt.Errorf("fermeture de la base: %w", err)
	}
	safety, restoreErr := store.RestoreFile(app.ctx, path, live)
	reopened, openErr := store.Open(live)
	if openErr != nil {
		app.startupErr = openErr
		return safety, fmt.Errorf("réouverture de la base: %w", openErr)
	}
	app.store = reopened
	app.setSession(0) // the restored base has its own users
	if restoreErr != nil {
		return safety, restoreErr
	}
	return safety, nil
}
