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
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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
	layout := resolveLayout(runningAsPackage, updater.PlatformWindows, func() updater.Layout {
		exe, err := os.Executable()
		if err != nil {
			return updater.Layout{Mode: updater.ModeDisabled, Reason: "Exécutable introuvable."}
		}
		return updater.DetectLayout(exe, goruntime.GOOS, goruntime.GOARCH)
	})
	if layout.Mode == updater.ModeManaged && isStorePackage(packageFamilyName()) {
		return updater.StoreLayout(updater.PlatformWindows)
	}
	return layout
}

// updaterSystem is the real OS for the updater (process checks included).
func updaterSystem() updater.System {
	system := updater.OSSystem()
	system.Alive = processAlive
	return system
}

// parentExitWait bounds the wait for the version that launched this one.
const parentExitWait = 30 * time.Second

// waitForUpdateParent: a process launched by the updater (swap or rollback)
// first waits for its parent to exit. Two instances side by side would share
// the WebView2 profile (the second window may fail to open) and both start
// the database.
func waitForUpdateParent(alive func(int) bool, limit time.Duration) {
	raw := strings.TrimSpace(os.Getenv(updater.ParentPidEnv))
	if raw == "" {
		return
	}
	_ = os.Unsetenv(updater.ParentPidEnv)
	pid, err := strconv.Atoi(raw)
	if err != nil || pid <= 0 || pid == os.Getpid() {
		return
	}
	for deadline := time.Now().Add(limit); alive(pid) && time.Now().Before(deadline); {
		time.Sleep(200 * time.Millisecond)
	}
}

// Launch health: the store opened (healthy), a start that failed for a
// reason attributable to the new version, or neither (inconclusive).
var launchHealth struct {
	opened    atomic.Bool
	failed    atomic.Bool
	concluded sync.Once
}

// markUpdateHealthy: the database is open, this version works.
func markUpdateHealthy() {
	launchHealth.opened.Store(true)
	if version == updater.DevVersion || selfcheckMode {
		return
	}
	if stateDir, err := updateStateDir(); err == nil {
		if err := updater.MarkHealthy(stateDir, version); err != nil {
			log.Println("mise à jour:", err)
		}
	}
}

// noteUpdateInconclusive: this start ends without the database for a reason
// unrelated to the update (PostgreSQL not starting, window closed during a
// slow first start). Counted once per launch.
func noteUpdateInconclusive(reason string) {
	if version == updater.DevVersion || selfcheckMode || launchHealth.opened.Load() || launchHealth.failed.Load() {
		return
	}
	launchHealth.concluded.Do(func() {
		if stateDir, err := updateStateDir(); err == nil {
			if err := updater.MarkInconclusive(stateDir, version, reason); err != nil {
				log.Println("mise à jour:", err)
			}
		}
	})
}

// noteUpdateStartFailed: the database server runs but this version could not
// open it (pre-update backup, schema migration): counted against the update.
func noteUpdateStartFailed(reason string) {
	if version == updater.DevVersion || selfcheckMode || launchHealth.opened.Load() {
		return
	}
	launchHealth.failed.Store(true)
	if stateDir, err := updateStateDir(); err == nil {
		if err := updater.MarkStartFailed(stateDir, version, reason); err != nil {
			log.Println("mise à jour:", err)
		}
	}
}

// noteExitBeforeHealthy runs when the window closes: a clean exit before the
// database opened (the user gave up on a slow start) is not a failed start.
func noteExitBeforeHealthy() {
	noteUpdateInconclusive("fenêtre fermée avant l'ouverture de la base")
}

// applyUpdateAtLaunch runs first in main(), before anything opens the
// database: it swaps in a staged update or restores the previous version
// after repeated failed starts. True means a new process was launched and
// this one must exit.
func applyUpdateAtLaunch() bool {
	if version == updater.DevVersion {
		return false
	}
	waitForUpdateParent(processAlive, parentExitWait)
	stateDir, err := updateStateDir()
	if err != nil {
		return false
	}
	swapper := updater.Swapper{Version: version, Layout: currentLayout(), StateDir: stateDir, System: updaterSystem()}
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

// backupBeforeUpgrade also saves the configuration files (app_config_files.go).
func (app *App) backupBeforeUpgrade(ctx context.Context, appDir, dsn string) error {
	withConfig := func(ctx context.Context, dsn, path string) (bool, error) {
		return store.BackupBeforeUpgradeWithConfig(ctx, dsn, path, app.collectConfigFiles)
	}
	return versionUpgradeBackup(ctx, appDir, version, dsn, withConfig, time.Now)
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
		path := filepath.Join(dir, fmt.Sprintf("RadexPaieRH-avant-%s-%s%s", current, now().Format("20060102-150405"), store.BackupExtension))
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

// domReady starts background update checks. A fresh update is marked
// healthy when the database opens (openDatabase), not here: Wails runs
// OnStartup in a goroutine, so the page is often ready long before the
// database (first start on Windows, move into the profile).
func (app *App) domReady(ctx context.Context) {
	if version == updater.DevVersion {
		return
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
			System:    updaterSystem(),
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
// Refused when an IT policy (registry or RADEXPAIERH_SILENT_UPDATES) forces it.
func (app *App) SetSilentUpdates(enabled bool) (updater.Status, error) {
	return app.updateService().SetSilentUpdates(enabled)
}

// GetUpdateJournal returns the last update events, newest first
// (« Journal des mises à jour » in Paramètres, for support).
func (app *App) GetUpdateJournal() []updater.JournalEntry {
	dir, err := updateStateDir()
	if err != nil {
		return []updater.JournalEntry{}
	}
	return updater.LoadJournal(dir)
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
