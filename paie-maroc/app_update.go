package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// version is set by release builds: -ldflags "-X main.version=1.2.3".
// "dev" (wails dev, go test) disables the updater completely.
var version = "dev"

const (
	updateFirstCheckDelay = 20 * time.Second
	updateCheckInterval   = 6 * time.Hour
	updateStatusEvent     = "update:status"
)

// updates is the process-wide updater; nil until the interface is ready.
var updates struct {
	once    sync.Once
	running sync.Once // the page can reload (restore): start checks once
	service *updater.Service
}

// appDataDir mirrors startup: <config dir>/PaieMaroc or $PAIEMAROC_DATA_DIR.
func appDataDir() (string, error) {
	if override := strings.TrimSpace(os.Getenv("PAIEMAROC_DATA_DIR")); override != "" {
		return override, nil
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(configDir, "PaieMaroc"), nil
}

func updateStateDir() (string, error) {
	dir, err := appDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "updates"), nil
}

func currentLayout() updater.Layout {
	if version == updater.DevVersion {
		return updater.Layout{Mode: updater.ModeDisabled}
	}
	return resolveLayout(runningAsPackage, updater.PlatformWindows, func() updater.Layout {
		exe, err := os.Executable()
		if err != nil {
			return updater.Layout{Mode: updater.ModeDisabled, Reason: "Exécutable introuvable."}
		}
		return updater.DetectLayout(exe, goruntime.GOOS, goruntime.GOARCH)
	})
}

// applyUpdateAtLaunch runs first in main(), before anything opens the
// database: it swaps in a staged update or restores the previous version
// after repeated failed starts. True means a new process was launched and
// this one must exit.
func applyUpdateAtLaunch() bool {
	if version == updater.DevVersion {
		return false
	}
	stateDir, err := updateStateDir()
	if err != nil {
		return false
	}
	swapper := updater.Swapper{Version: version, Layout: currentLayout(), StateDir: stateDir, System: updater.OSSystem()}
	exit, err := swapper.Bootstrap()
	if err != nil {
		log.Println("mise à jour au démarrage:", err)
	}
	return exit
}

// backupBeforeUpgrade dumps the database, as the previous version left it,
// the first time a new version opens it. Opening the store would migrate the
// schema; without this copy a rollback would leave the old code on a newer
// schema with no way back. Our updater flags its own installs; installs it
// does not see (MSIX via App Installer, a manual reinstall) are detected by
// the version marker of the database (see versionUpgradeBackup).
func backupBeforeUpgrade(ctx context.Context, appDir, dsn string) error {
	return versionUpgradeBackup(ctx, appDir, version, dsn, store.BackupBeforeUpgrade, time.Now)
}

// upgradeMarkerName records the last application version that opened the
// database, in <data dir>/updates.
const (
	upgradeMarkerName = "database-version.json"
	upgradeNoticeName = "upgrade-backup-notice.json"
)

type upgradeMarker struct {
	Version string    `json:"version"`
	At      time.Time `json:"at"`
}

// UpgradeBackupNotice is shown once after a version change backed up the
// database outside our updater (e.g. an MSIX update).
type UpgradeBackupNotice struct {
	Version     string `json:"version"`
	FromVersion string `json:"fromVersion"`
	Path        string `json:"path"`
}

type backupFunc func(ctx context.Context, dsn, path string) (bool, error)

// versionUpgradeBackup takes the pre-upgrade backup once per version, before
// the store's first write. It is idempotent per version: the marker is
// written only after a successful backup, and a backup already taken by our
// updater for this version is not repeated.
func versionUpgradeBackup(ctx context.Context, appDir, current, dsn string, backup backupFunc, now func() time.Time) error {
	if current == updater.DevVersion {
		return nil
	}
	stateDir := filepath.Join(appDir, "updates")
	markerPath := filepath.Join(stateDir, upgradeMarkerName)
	var marker upgradeMarker
	if data, err := os.ReadFile(markerPath); err == nil {
		_ = json.Unmarshal(data, &marker)
	}
	takeBackup := func() (string, error) {
		dir := filepath.Join(appDir, "sauvegardes-mises-a-jour")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
		path := filepath.Join(dir, fmt.Sprintf("PaieMaroc-avant-%s-%s%s", current, now().Format("20060102-150405"), store.BackupExtension))
		written, err := backup(ctx, dsn, path)
		if err != nil {
			return "", fmt.Errorf("sauvegarde avant mise à jour impossible, base non modifiée: %w", err)
		}
		if !written {
			return "", nil
		}
		return path, nil
	}
	switch {
	case updater.PendingBackup(stateDir, current):
		// Installed by our updater: its own journal records the backup.
		path, err := takeBackup()
		if err != nil {
			return err
		}
		if err := updater.MarkBackupDone(stateDir, current, path); err != nil {
			return err
		}
	case marker.Version == current:
		return nil
	case updaterBackedUp(stateDir, current):
		// Our updater already took the backup for this version.
	default:
		path, err := takeBackup()
		if err != nil {
			return err
		}
		if path != "" {
			notice := UpgradeBackupNotice{Version: current, FromVersion: marker.Version, Path: path}
			if err := writeJSONFile(filepath.Join(stateDir, upgradeNoticeName), notice); err != nil {
				log.Println("mise à jour: avis de sauvegarde:", err)
			}
		}
	}
	return writeJSONFile(markerPath, upgradeMarker{Version: current, At: now().UTC()})
}

func updaterBackedUp(stateDir, current string) bool {
	state, err := updater.LoadState(stateDir)
	return err == nil && state.Applied != nil && state.Applied.Version == current && state.Applied.BackupDone
}

func writeJSONFile(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// GetUpgradeBackupNotice returns the one-time notice of a backup taken
// because the application version changed outside our updater (nil if none).
func (app *App) GetUpgradeBackupNotice() (*UpgradeBackupNotice, error) {
	dir, err := updateStateDir()
	if err != nil {
		return nil, nil
	}
	data, err := os.ReadFile(filepath.Join(dir, upgradeNoticeName))
	if err != nil {
		return nil, nil
	}
	var notice UpgradeBackupNotice
	if err := json.Unmarshal(data, &notice); err != nil || notice.Path == "" {
		return nil, nil
	}
	return &notice, nil
}

// DismissUpgradeBackupNotice forgets the notice once shown.
func (app *App) DismissUpgradeBackupNotice() error {
	dir, err := updateStateDir()
	if err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(dir, upgradeNoticeName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// domReady marks a freshly applied update healthy (database open and
// interface loaded), then starts background checks.
func (app *App) domReady(ctx context.Context) {
	if version == updater.DevVersion {
		return
	}
	stateDir, err := updateStateDir()
	if err != nil {
		return
	}
	if app.startupErr == nil {
		if err := updater.MarkHealthy(stateDir, version); err != nil {
			log.Println("mise à jour:", err)
		}
	}
	updates.running.Do(func() {
		service := app.updateService()
		service.OnChange(func(status updater.Status) { runtime.EventsEmit(ctx, updateStatusEvent, status) })
		go service.Run(ctx, updateFirstCheckDelay, updateCheckInterval)
	})
}

func (app *App) updateService() *updater.Service {
	updates.once.Do(func() {
		stateDir, _ := updateStateDir()
		updates.service = updater.NewService(updater.Config{
			Version:   version,
			Layout:    currentLayout(),
			StateDir:  stateDir,
			BaseURL:   updateBaseURL(),
			PublicKey: updatePublicKey(),
			System:    updater.OSSystem(),
			Policies:  updater.DefaultPolicySources(),
		})
	})
	return updates.service
}

// GetUpdateStatus returns the updater state for the interface.
func (app *App) GetUpdateStatus() updater.Status {
	return app.updateService().Status()
}

// CheckForUpdates checks now ("Rechercher maintenant").
func (app *App) CheckForUpdates() updater.Status {
	ctx := app.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return app.updateService().Check(ctx)
}

// SetSilentUpdates stores "Installer les mises à jour automatiquement":
// a ready update is installed at the next start without the banner prompt.
// Refused when an IT policy (registry or PAIEMAROC_SILENT_UPDATES) forces it.
func (app *App) SetSilentUpdates(enabled bool) (updater.Status, error) {
	return app.updateService().SetSilentUpdates(enabled)
}

// DismissUpdateNotice hides the automatic-rollback notice permanently.
func (app *App) DismissUpdateNotice() error {
	return app.updateService().DismissRollback()
}

// RestartToUpdate installs the staged update and restarts the application.
func (app *App) RestartToUpdate() error {
	if err := app.updateService().RestartNow(); err != nil {
		return err
	}
	if app.ctx != nil {
		runtime.Quit(app.ctx)
	}
	return nil
}
