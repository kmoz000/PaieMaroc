package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/telemetry"
)

// Premium encrypted backups through the relay (Synchronisation tab) and the
// owner-only admission policy.

// relayAutoBackupKeep is how many automatic backups are kept on the relay
// (manual ones are never deleted automatically).
const relayAutoBackupKeep = 7

const relayAutoBackupPrefix = "auto-"

// RelayBackupItem is a backup stored on the relay.
type RelayBackupItem struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	CreatedAt int64  `json:"createdAt"`
	CreatedBy string `json:"createdBy"`
	Automatic bool   `json:"automatic"`
}

// RelayBackupListView is the backup list with the group quota.
type RelayBackupListView struct {
	Backups    []RelayBackupItem `json:"backups"`
	UsedBytes  int64             `json:"usedBytes"`
	QuotaBytes int64             `json:"quotaBytes"`
	CanManage  bool              `json:"canManage"`
}

// RelayRestoreResult reports a restore from the relay.
type RelayRestoreResult struct {
	Path       string `json:"path"`
	SafetyPath string `json:"safetyPath"`
}

func (app *App) requireRelayEngine() (*relaysync.Engine, error) {
	if _, err := app.requireAdmin(); err != nil {
		return nil, err
	}
	engine := app.relayEngine()
	if engine == nil {
		return nil, errors.New("aucun groupe de synchronisation")
	}
	return engine, nil
}

// RelaySetOwnerOnlyAdmit sets "Seul le propriétaire peut admettre de
// nouvelles instances" (group owner only; signed, enforced by the relay).
func (app *App) RelaySetOwnerOnlyAdmit(on bool) (RelayStatusView, error) {
	engine, err := app.requireRelayEngine()
	if err != nil {
		return RelayStatusView{}, err
	}
	ctx, cancel := context.WithTimeout(app.ctx, 30*time.Second)
	defer cancel()
	if err := engine.SetOwnerOnlyAdmit(ctx, on); err != nil {
		return RelayStatusView{}, err
	}
	return app.relayStatus(), nil
}

// RelayBackupList lists the group's encrypted backups.
func (app *App) RelayBackupList() (RelayBackupListView, error) {
	engine, err := app.requireRelayEngine()
	if err != nil {
		return RelayBackupListView{}, err
	}
	ctx, cancel := context.WithTimeout(app.ctx, time.Minute)
	defer cancel()
	list, err := engine.ListBackups(ctx)
	if err != nil {
		return RelayBackupListView{}, err
	}
	status := engine.Status(ctx)
	view := RelayBackupListView{UsedBytes: list.UsedBytes, QuotaBytes: list.QuotaBytes, Backups: []RelayBackupItem{},
		CanManage: relaysync.CanManageBackups(status.Role, status.Sites)}
	for _, backup := range list.Backups {
		view.Backups = append(view.Backups, RelayBackupItem{Name: backup.Name, Size: backup.Size, CreatedAt: backup.CreatedAt,
			CreatedBy: backup.CreatedBy, Automatic: strings.HasPrefix(backup.Name, relayAutoBackupPrefix)})
	}
	return view, nil
}

// RelayBackupUpload uploads a full encrypted backup of the database now.
func (app *App) RelayBackupUpload() (RelayBackupItem, error) {
	engine, err := app.requireRelayEngine()
	if err != nil {
		return RelayBackupItem{}, err
	}
	ctx, cancel := context.WithTimeout(app.ctx, 20*time.Minute)
	defer cancel()
	return app.relayUploadBackup(ctx, engine, "")
}

// relayUploadBackup writes a logical backup (.paiebak), encrypts it with the
// group key and uploads it. prefix marks automatic uploads.
func (app *App) relayUploadBackup(ctx context.Context, engine *relaysync.Engine, prefix string) (RelayBackupItem, error) {
	dir := filepath.Join(app.relay.dataDir, "relay", "tmp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return RelayBackupItem{}, err
	}
	status := engine.Status(ctx)
	name := fmt.Sprintf("%sRadexPaieRH-%s-%s%s", prefix, time.Now().UTC().Format("20060102-150405"), shortKid(status.Kid), store.BackupExtension)
	path := filepath.Join(dir, name)
	defer os.Remove(path)
	if err := app.store.Backup(ctx, path); err != nil {
		return RelayBackupItem{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return RelayBackupItem{}, err
	}
	if info.Size() > relaysync.MaxBackupBytes-1024 {
		return RelayBackupItem{}, fmt.Errorf("sauvegarde trop volumineuse pour le service (%d Mo, maximum 32 Mo)", info.Size()>>20)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return RelayBackupItem{}, err
	}
	if err := engine.UploadBackup(ctx, name, data); err != nil {
		return RelayBackupItem{}, err
	}
	return RelayBackupItem{Name: name, Size: int64(len(data)), CreatedAt: time.Now().UnixMilli(), CreatedBy: status.Kid,
		Automatic: prefix != ""}, nil
}

func shortKid(kid string) string {
	if len(kid) > 8 {
		return kid[:8]
	}
	return kid
}

// RelayBackupRestore downloads, decrypts and restores a backup through the
// usual restore path (safety copy of the current data first).
func (app *App) RelayBackupRestore(name string) (RelayRestoreResult, error) {
	engine, err := app.requireRelayEngine()
	if err != nil {
		return RelayRestoreResult{}, err
	}
	ctx, cancel := context.WithTimeout(app.ctx, 20*time.Minute)
	defer cancel()
	data, err := engine.DownloadBackup(ctx, strings.TrimSpace(name))
	if err != nil {
		return RelayRestoreResult{}, err
	}
	// Kept in the data folder: the safety copy of the current data is written
	// next to it by the restore.
	dir := filepath.Join(app.relay.dataDir, "sauvegardes-relais")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return RelayRestoreResult{}, err
	}
	base := strings.TrimSuffix(filepath.Base(name), store.BackupExtension)
	path := filepath.Join(dir, base+store.BackupExtension)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return RelayRestoreResult{}, err
	}
	if _, err := store.InspectBackup(ctx, path); err != nil {
		return RelayRestoreResult{Path: path}, err
	}
	// A backup of this group, restored on a member: its cursor rewinds with
	// the data and the group's later changes apply again (restoreDatabase).
	if _, err := app.requireAdmin(); err != nil {
		return RelayRestoreResult{Path: path}, err
	}
	safety, err := app.restoreDatabase(path, false)
	return RelayRestoreResult{Path: path, SafetyPath: safety}, err
}

// RelayBackupDelete deletes a backup from the relay (owner / all-sites admin).
func (app *App) RelayBackupDelete(name string) error {
	engine, err := app.requireRelayEngine()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(app.ctx, time.Minute)
	defer cancel()
	return engine.DeleteBackup(ctx, strings.TrimSpace(name))
}

// RelaySetDailyBackup turns the automatic daily upload on or off on this PC.
func (app *App) RelaySetDailyBackup(on bool) (RelayStatusView, error) {
	engine, err := app.requireRelayEngine()
	if err != nil {
		return RelayStatusView{}, err
	}
	if on {
		status := engine.Status(app.ctx)
		if !relaysync.CanManageBackups(status.Role, status.Sites) {
			return RelayStatusView{}, errors.New("réservé au propriétaire et aux administrateurs de tous les sites")
		}
		if !status.BackupReady {
			return RelayStatusView{}, relaysync.ErrBackupDisabled
		}
	}
	if err := engine.SetDailyBackup(on); err != nil {
		return RelayStatusView{}, err
	}
	return app.relayStatus(), nil
}

// startRelayBackupSchedule checks hourly whether the daily upload is due.
func (app *App) startRelayBackupSchedule(ctx context.Context) {
	telemetry.Go("relay_backup", func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Minute):
			case <-ticker.C:
			}
			app.runDailyRelayBackup(ctx)
		}
	})
}

func (app *App) runDailyRelayBackup(ctx context.Context) {
	engine := app.relayEngine()
	if engine == nil || app.store == nil || !engine.DailyBackupDue() {
		return
	}
	uploadCtx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	if _, err := app.relayUploadBackup(uploadCtx, engine, relayAutoBackupPrefix); err != nil {
		log.Printf("relais: sauvegarde automatique: %v", err)
		return
	}
	app.pruneAutoBackups(uploadCtx, engine)
}

// pruneAutoBackups keeps the newest relayAutoBackupKeep automatic backups.
func (app *App) pruneAutoBackups(ctx context.Context, engine *relaysync.Engine) {
	list, err := engine.ListBackups(ctx)
	if err != nil {
		return
	}
	var auto []relaysync.BackupInfo
	for _, backup := range list.Backups {
		if strings.HasPrefix(backup.Name, relayAutoBackupPrefix) {
			auto = append(auto, backup)
		}
	}
	sort.SliceStable(auto, func(i, j int) bool { return auto[i].CreatedAt > auto[j].CreatedAt })
	for i := relayAutoBackupKeep; i < len(auto); i++ {
		if err := engine.DeleteBackup(ctx, auto[i].Name); err != nil {
			log.Printf("relais: suppression de l'ancienne sauvegarde %s: %v", auto[i].Name, err)
		}
	}
}
