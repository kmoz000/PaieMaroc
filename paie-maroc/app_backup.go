package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// BackupDatabase saves a consistent copy of the payroll database where the user chooses.
func (app *App) BackupDatabase() (string, error) {
	if _, err := app.requireAdmin(); err != nil {
		return "", err
	}
	path, err := app.saveFileDialog(runtime.SaveDialogOptions{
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
	// Group is set when this poste is in a sync group or waiting to join
	// one: the restore is refused until the poste leaves it.
	Group *RestoreGroupView `json:"group,omitempty"`
}

// RestoreGroupView names the sync group that blocks a restore.
type RestoreGroupView struct {
	Room        string `json:"room"`
	Label       string `json:"label"`
	JoinPending bool   `json:"joinPending"`
}

// ChooseBackupToRestore lets the user pick a backup and returns its summary for confirmation.
func (app *App) ChooseBackupToRestore() (BackupCandidate, error) {
	if _, err := app.requireAdmin(); err != nil {
		return BackupCandidate{}, err
	}
	path, err := app.openFileDialog(runtime.OpenDialogOptions{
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
	return app.inspectBackupCandidate(path)
}

func (app *App) inspectBackupCandidate(path string) (BackupCandidate, error) {
	info, err := store.InspectBackup(app.ctx, path)
	if err != nil {
		return BackupCandidate{}, err
	}
	return BackupCandidate{Path: path, Info: info, Group: app.restoreGroup()}, nil
}

// restoreGroup reports the sync group this poste belongs to or is joining
// (nil: none). Without a relay runtime (start-up rescue, the database did
// not open) the identity and join plan are read from the data folder.
func (app *App) restoreGroup() *RestoreGroupView {
	dir := app.dbAppDir
	if app.relay != nil {
		dir = app.relay.dataDir
	}
	var view *RestoreGroupView
	if engine := app.relayEngine(); engine != nil {
		status := engine.Status(app.ctx)
		view = &RestoreGroupView{Room: status.Room, Label: status.RoomLabel}
	} else if dir != "" {
		// An identity on disk whose engine is not running still resumes later.
		if cfg, err := relaysync.LoadConfig(relaysync.ConfigPath(dir)); err == nil && cfg != nil && cfg.Room != "" {
			view = &RestoreGroupView{Room: cfg.Room, Label: cfg.RoomLabel}
		}
	}
	var plan *relayJoinPlan
	if app.relay != nil {
		state := app.joinState()
		state.mu.Lock()
		plan = state.plan
		state.mu.Unlock()
	} else if dir != "" {
		if raw, err := os.ReadFile(joinPlanPath(dir)); err == nil {
			plan = &relayJoinPlan{Phase: "invalid"}
			_ = json.Unmarshal(raw, plan) // unreadable: counted as pending
		}
	}
	if plan != nil && plan.Phase != joinDone && plan.Phase != "abandoned" {
		if view == nil {
			view = &RestoreGroupView{Room: plan.Room}
		}
		view.JoinPending = true
	}
	return view
}

// errRestoreInGroup is the refusal of a restore (backup or snapshot) while
// this poste is in a sync group or waiting to join one: the resumed sync
// would replay the group's chain over the restored data and silently put the
// group's records back.
func errRestoreInGroup(group *RestoreGroupView) error {
	return fmt.Errorf("restauration refusée : ce poste est dans le groupe de synchronisation « %s », dont les données "+
		"remplaceraient les données restaurées. Quittez d'abord le groupe (Paramètres › Synchronisation › Quitter / réinitialiser "+
		"la synchronisation), restaurez, puis rejoignez-le avec « Migrer mes données vers le groupe » pour publier les données restaurées", groupName(group))
}

// groupName names a sync group in messages.
func groupName(group *RestoreGroupView) string {
	name := group.Label
	if name == "" {
		name = group.Room
	}
	if group.JoinPending {
		name += " (adhésion en attente)"
	}
	return name
}

// RestoreDatabase replaces the whole database by a checked backup (new dump or
// SQLite-era .db). A safety backup of the current data is written next to the
// chosen file first; the session must log in again afterwards.
//
// Refused while this poste is in a sync group or waiting to join one: the
// resumed sync would replay the group's chain from the backup's cursor (or
// from the start) over the restored data and silently put the group's
// records back. The poste leaves the group first, restores, then joins again
// with « Migrer mes données vers le groupe » to publish the restored data.
// Outside a group the backup's own sync position is dropped (see
// store.RestoreDetached).
func (app *App) RestoreDatabase(path string) (string, error) {
	if _, err := app.requireAdmin(); err != nil {
		return "", err
	}
	if group := app.restoreGroup(); group != nil {
		return "", errRestoreInGroup(group)
	}
	return app.restoreDatabase(path, true)
}

// restoreDatabase restores a backup; detached drops the backup's sync
// position (poste outside any group). A group backup restored from the
// relay keeps it: the engine pauses and reloads the restored cursor, and
// the record clocks are emptied with the restore, so every later change of
// the chain (employees, sites, settings, navette as well as months and
// accounts) applies again and the poste converges on the group.
func (app *App) restoreDatabase(path string, detached bool) (string, error) {
	if _, err := store.InspectBackup(app.ctx, path); err != nil {
		return "", err
	}
	if err := app.snapshotBefore("restauration", "Avant restauration d'une sauvegarde"); err != nil {
		return "", err
	}
	resume := app.pauseRelay()
	restore := app.store.Restore
	if detached {
		restore = app.store.RestoreDetached
	}
	safety, err := restore(app.ctx, path)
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
