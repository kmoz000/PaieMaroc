package main

import (
	"context"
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
// the first time a freshly updated version starts. Opening the store would
// migrate the schema; without this copy a rollback would leave the old code
// on a newer schema with no way back.
func backupBeforeUpgrade(ctx context.Context, appDir, dsn string) error {
	stateDir := filepath.Join(appDir, "updates")
	if !updater.PendingBackup(stateDir, version) {
		return nil
	}
	dir := filepath.Join(appDir, "sauvegardes-mises-a-jour")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, fmt.Sprintf("PaieMaroc-avant-%s-%s%s", version, time.Now().Format("20060102-150405"), store.BackupExtension))
	written, err := store.BackupBeforeUpgrade(ctx, dsn, path)
	if err != nil {
		return fmt.Errorf("sauvegarde avant mise à jour impossible, base non modifiée: %w", err)
	}
	if !written {
		path = ""
	}
	return updater.MarkBackupDone(stateDir, version, path)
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
			BaseURL:   updater.DefaultBaseURL,
			PublicKey: updater.PublicKey,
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
