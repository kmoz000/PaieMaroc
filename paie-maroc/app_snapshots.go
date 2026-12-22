package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/usererr"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Automatic local snapshots (internal/store/snapshot.go): a daily one at the
// first start of the day and every hour while the app runs if the day has
// none yet, and one before every risky operation. They live in
// <data dir>/snapshots (private to the user account).

const snapshotDirName = "snapshots"

// snapshotCheckEvery: the "is today's snapshot there" check (sleep/wake safe).
const snapshotCheckEvery = time.Hour

// snapshotFirstCheckDelay keeps the first daily snapshot out of start-up: it
// holds the single database connection for about half a second, so login and
// the first screen would wait behind it. Tests set it to 0.
var snapshotFirstCheckDelay = time.Minute

type snapshotRuntime struct {
	manager *store.Snapshots
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	// Found once the database is open (start-up check).
	integrity []string
	mu        sync.Mutex
	// emptyWithSnapshot: the database opened empty while a verified snapshot
	// with data exists (new cluster after a failure): offered, never automatic.
	emptyWithSnapshot *store.Snapshot
}

// One App per process (like the start-up tracker).
var snapshotState atomic.Pointer[snapshotRuntime]

func snapshotDir(appDir string) string { return filepath.Join(appDir, snapshotDirName) }

// startSnapshots attaches the snapshot manager to the open store, runs the
// start-up integrity check and starts the daily schedule (background).
func (app *App) startSnapshots(ctx context.Context, database *store.Store, appDir string) {
	if database == nil || appDir == "" {
		return
	}
	runtime := &snapshotRuntime{manager: store.NewSnapshots(snapshotDir(appDir), database)}
	runtime.integrity = database.IntegrityCheck(ctx)
	for _, problem := range runtime.integrity {
		log.Println("intégrité de la base:", problem)
	}
	if hasData, err := database.HasData(ctx); err == nil && !hasData {
		list, _ := store.ListSnapshots(runtime.manager.Dir())
		if latest := store.LatestVerifiedSnapshot(list); latest != nil && latest.Employees > 0 {
			found := *latest
			runtime.emptyWithSnapshot = &found
			log.Printf("snapshots: base vide au démarrage alors que le snapshot %s contient %d salarié(s) : restauration proposée", found.Name, found.Employees)
		}
	}
	scheduleCtx, cancel := context.WithCancel(ctx)
	runtime.cancel = cancel
	if previous := snapshotState.Swap(runtime); previous != nil && previous.cancel != nil {
		previous.cancel()
	}
	runtime.wg.Add(1)
	go func() {
		defer runtime.wg.Done()
		select {
		case <-scheduleCtx.Done():
			return
		case <-time.After(snapshotFirstCheckDelay):
		}
		ticker := time.NewTicker(snapshotCheckEvery)
		defer ticker.Stop()
		for {
			if _, err := runtime.manager.TakeDailyIfDue(scheduleCtx); err != nil && scheduleCtx.Err() == nil {
				log.Println("snapshot quotidien:", err)
			}
			select {
			case <-scheduleCtx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

// stopSnapshots stops the schedule; a snapshot being written is abandoned
// (its temporary file never replaces anything).
func stopSnapshots() {
	runtime := snapshotState.Load()
	if runtime == nil || runtime.cancel == nil {
		return
	}
	runtime.cancel()
	runtime.wg.Wait()
}

// snapshotBefore takes the safety snapshot of a risky operation. Before the
// database is open (or in tests without a data folder) there is nothing to
// snapshot.
func (app *App) snapshotBefore(code, reason string) error {
	runtime := snapshotState.Load()
	if runtime == nil {
		return nil
	}
	_, err := app.safetySnapshot(runtime, code, reason)
	return err
}

// safetySnapshot takes a pre-operation snapshot. When it fails, the user is
// warned (why, e.g. disk full) and chooses « Continuer sans sauvegarde » or
// « Annuler » (snapshot-warning dialog); the failure is written to the
// journal, and an operation run without its snapshot shows in the
// notifications. Nobody to answer (tests, no window) or no answer within
// snapshotPromptTimeout: the operation is cancelled, as before.
func (app *App) safetySnapshot(runtime *snapshotRuntime, code, reason string) (store.Snapshot, error) {
	ctx := app.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	snapshot, _, err := runtime.manager.TakeBefore(ctx, code, reason)
	if err == nil {
		return snapshot, nil
	}
	cause := usererr.Message(err)
	log.Printf("snapshot de sécurité (%s) en échec: %v", reason, err)
	warning := SnapshotWarning{Reason: reason, Error: cause, DiskFull: strings.Contains(cause, usererr.DiskFull)}
	// An MCP call has nobody to answer the prompt: cancel, as without a window.
	if app.principal != nil || !snapshotPrompt.ask(ctx, warning) {
		appendSnapshotJournal(updater.LevelError, fmt.Sprintf("Snapshot de sécurité en échec (%s) : %s. Opération annulée.", reason, cause))
		return store.Snapshot{}, fmt.Errorf("opération annulée : le snapshot de sécurité a échoué (%s). Libérez de l'espace disque puis réessayez", cause)
	}
	runtime.manager.RecordSkipped(reason, cause)
	appendSnapshotJournal(updater.LevelError, fmt.Sprintf("Snapshot de sécurité en échec (%s) : %s. Opération poursuivie sans sauvegarde à la demande de l'utilisateur.", reason, cause))
	return store.Snapshot{}, nil
}

func appendSnapshotJournal(level, message string) {
	if dir, err := updateStateDir(); err == nil {
		updater.AppendJournal(dir, updater.JournalEntry{Level: level, Event: "snapshot-securite", Version: version, Message: message})
	}
}

// SnapshotWarning is the « Continuer sans sauvegarde ? » question sent to the
// window (event snapshotWarningEvent) when a safety snapshot fails.
type SnapshotWarning struct {
	ID       string `json:"id"`
	Reason   string `json:"reason"`
	Error    string `json:"error"`
	DiskFull bool   `json:"diskFull"`
}

const snapshotWarningEvent = "snapshot-warning"

// snapshotPromptTimeout: without an answer the operation is cancelled.
var snapshotPromptTimeout = 10 * time.Minute

// snapshotPrompter asks the window and waits for AnswerSnapshotWarning. emit
// is nil until the window exists (startup); tests replace it.
type snapshotPrompter struct {
	mu      sync.Mutex
	emit    func(warning SnapshotWarning)
	pending map[string]chan bool
	seq     int
}

var snapshotPrompt = &snapshotPrompter{pending: map[string]chan bool{}}

func (prompter *snapshotPrompter) setEmitter(emit func(SnapshotWarning)) {
	prompter.mu.Lock()
	prompter.emit = emit
	prompter.mu.Unlock()
}

func (prompter *snapshotPrompter) ask(ctx context.Context, warning SnapshotWarning) bool {
	prompter.mu.Lock()
	emit := prompter.emit
	if emit == nil {
		prompter.mu.Unlock()
		return false
	}
	prompter.seq++
	warning.ID = fmt.Sprintf("snapshot-%d-%d", time.Now().UnixNano(), prompter.seq)
	answer := make(chan bool, 1)
	prompter.pending[warning.ID] = answer
	prompter.mu.Unlock()
	defer func() {
		prompter.mu.Lock()
		delete(prompter.pending, warning.ID)
		prompter.mu.Unlock()
	}()
	emit(warning)
	timer := time.NewTimer(snapshotPromptTimeout)
	defer timer.Stop()
	select {
	case proceed := <-answer:
		return proceed
	case <-timer.C:
		return false
	case <-ctx.Done():
		return false
	}
}

func (prompter *snapshotPrompter) answer(id string, proceed bool) error {
	prompter.mu.Lock()
	defer prompter.mu.Unlock()
	answer, ok := prompter.pending[id]
	if !ok {
		return errors.New("question expirée : l'opération a déjà été annulée")
	}
	delete(prompter.pending, id)
	answer <- proceed
	return nil
}

// enableSnapshotPrompt sends the questions to the window (Wails context).
func enableSnapshotPrompt(ctx context.Context) {
	snapshotPrompt.setEmitter(func(warning SnapshotWarning) { wruntime.EventsEmit(ctx, snapshotWarningEvent, warning) })
}

// AnswerSnapshotWarning is the user's choice in the dialog: proceed is
// « Continuer sans sauvegarde », false « Annuler ». Only a question that is
// still waiting can be answered (one id per question).
func (app *App) AnswerSnapshotWarning(id string, proceed bool) error {
	return snapshotPrompt.answer(id, proceed)
}

// snapshotSkippedNoticeFor: an operation run without its safety snapshot
// stays in the notifications this long.
const snapshotSkippedNoticeFor = 7 * 24 * time.Hour

// snapshotNotice is the « Snapshots automatiques » entry of the
// notifications (administrators): last snapshot failed, a risky operation
// run without its snapshot, folder over its size cap. Nothing is stored: it
// disappears once a snapshot succeeds again (the skipped operation after a
// week).
func snapshotNotice(now time.Time) (store.DataNotice, bool) {
	runtime := snapshotState.Load()
	if runtime == nil {
		return store.DataNotice{}, false
	}
	status := runtime.manager.Status()
	fields := []store.DataNoticeField{}
	if status.Failed {
		fields = append(fields, store.DataNoticeField{Field: "snapshot-failed", Label: "Dernier snapshot en échec",
			Message: status.LastError, Severity: store.NoticeTodo})
	}
	if skipped, err := time.Parse(time.RFC3339, status.LastSkippedAt); err == nil && now.Sub(skipped) < snapshotSkippedNoticeFor {
		fields = append(fields, store.DataNoticeField{Field: "snapshot-skipped", Label: "Opération faite sans snapshot",
			Message: status.LastSkippedReason + " (" + skipped.Local().Format("02/01/2006 15:04") + ") : " + status.LastSkippedError, Severity: store.NoticeTodo})
	}
	if status.OverLimit {
		fields = append(fields, store.DataNoticeField{Field: "snapshot-limit", Label: "Taille maximale des snapshots dépassée",
			Message: "le snapshot le plus récent dépasse à lui seul la taille maximale : augmentez-la dans Paramètres › Sauvegardes", Severity: store.NoticeTodo})
	}
	if len(fields) == 0 {
		return store.DataNotice{}, false
	}
	return store.DataNotice{ID: "system-snapshots", Scope: "system", EntityID: "snapshots", Label: "Snapshots automatiques",
		Severity: store.NoticeTodo, Fields: fields}, true
}

// SetSnapshotLimit changes the size cap of the snapshot folder (bytes, at
// least 500 Mo); the oldest snapshots over it are removed at once.
func (app *App) SetSnapshotLimit(limit int64) (SnapshotStatusView, error) {
	if _, err := app.requireAdmin(); err != nil {
		return SnapshotStatusView{}, err
	}
	runtime, err := requireSnapshots()
	if err != nil {
		return SnapshotStatusView{}, err
	}
	if err := runtime.manager.SetLimit(limit); err != nil {
		return SnapshotStatusView{}, err
	}
	return app.GetSnapshotStatus()
}

// SnapshotStatusView is Paramètres › Sauvegardes › Snapshots automatiques.
type SnapshotStatusView struct {
	store.SnapshotStatus
	Integrity         []string        `json:"integrity"`
	EmptyWithSnapshot *store.Snapshot `json:"emptyWithSnapshot"`
}

func requireSnapshots() (*snapshotRuntime, error) {
	runtime := snapshotState.Load()
	if runtime == nil {
		return nil, errors.New("snapshots indisponibles : la base n'est pas ouverte")
	}
	return runtime, nil
}

// GetSnapshotStatus lists the snapshots with the last success and failure.
func (app *App) GetSnapshotStatus() (SnapshotStatusView, error) {
	if _, err := app.requireAdmin(); err != nil {
		return SnapshotStatusView{}, err
	}
	runtime, err := requireSnapshots()
	if err != nil {
		return SnapshotStatusView{}, err
	}
	view := SnapshotStatusView{SnapshotStatus: runtime.manager.Status(), Integrity: runtime.integrity}
	if view.Integrity == nil {
		view.Integrity = []string{}
	}
	runtime.mu.Lock()
	view.EmptyWithSnapshot = runtime.emptyWithSnapshot
	runtime.mu.Unlock()
	return view, nil
}

// TakeSnapshotNow writes a snapshot on request (« Prendre un snapshot »).
func (app *App) TakeSnapshotNow() (store.Snapshot, error) {
	if _, err := app.requireAdmin(); err != nil {
		return store.Snapshot{}, err
	}
	runtime, err := requireSnapshots()
	if err != nil {
		return store.Snapshot{}, err
	}
	return runtime.manager.Take(app.ctx, store.SnapshotOperation, "manuel", "Snapshot manuel")
}

// RestoreSnapshot replaces the database by a verified snapshot. The snapshot
// is checked end to end first (checksum, full read); the current state is
// snapshotted before (refused if that fails); the replacement is one
// transaction. The session must log in again afterwards.
func (app *App) RestoreSnapshot(name string) (store.Snapshot, error) {
	runtime, err := requireSnapshots()
	if err != nil {
		return store.Snapshot{}, err
	}
	if _, adminErr := app.requireAdmin(); adminErr != nil {
		// Without a session, only the recovery of an empty base (no user at
		// all, first-run wizard) from the snapshot offered at start-up.
		if !app.emptyBaseRecovery(runtime, name) {
			return store.Snapshot{}, adminErr
		}
	}
	// As for a backup: refused in a sync group (the group's chain would be
	// replayed over it); outside a group the snapshot's sync position is
	// dropped. The join flow never comes through here (it merges its parked
	// copy with MergeParkedJoinData).
	if group := app.restoreGroup(); group != nil {
		return store.Snapshot{}, errRestoreInGroup(group)
	}
	snapshot, path, err := runtime.manager.Verify(app.ctx, name)
	if err != nil {
		return store.Snapshot{}, err
	}
	resume := app.pauseRelay()
	safety, err := app.safetySnapshot(runtime, "restauration", "Avant restauration d'un snapshot")
	if err != nil {
		resume()
		return store.Snapshot{}, fmt.Errorf("restauration annulée : %w", err)
	}
	err = app.store.RestoreSnapshotDetached(app.ctx, path)
	resume()
	if err != nil {
		return safety, err
	}
	runtime.mu.Lock()
	runtime.emptyWithSnapshot = nil
	runtime.mu.Unlock()
	app.setSession(0) // the restored base has its own users
	files, err := store.BackupConfigFiles(path)
	if err == nil {
		err = app.restoreConfigFiles(files)
	}
	if err != nil {
		return safety, fmt.Errorf("base restaurée depuis %s ; %w", snapshot.Name, err)
	}
	return safety, nil
}

// emptyBaseRecovery: the base has no user at all and name is the snapshot
// offered because the base opened empty.
func (app *App) emptyBaseRecovery(runtime *snapshotRuntime, name string) bool {
	runtime.mu.Lock()
	offered := runtime.emptyWithSnapshot
	runtime.mu.Unlock()
	if offered == nil || offered.Name != name || app.store == nil {
		return false
	}
	hasUsers, err := app.store.HasUsers(app.ctx)
	return err == nil && !hasUsers
}

// RestorableSnapshot is the latest verified snapshot shown without a session:
// on the start-up error screen and the first-run wizard of an empty base.
// Date and counts only.
type RestorableSnapshot struct {
	Name      string `json:"name"`
	Reason    string `json:"reason"`
	CreatedAt string `json:"createdAt"`
	Employees int    `json:"employees"`
	Periods   int    `json:"periods"`
	LastMonth string `json:"lastMonth"`
	Dir       string `json:"dir"`
	// EmptyDatabase: the database is open and empty (restore offered).
	EmptyDatabase bool `json:"emptyDatabase"`
}

// GetRestorableSnapshot returns the latest verified snapshot when the
// database could not start, or opened empty although a snapshot holds data;
// nil otherwise.
func (app *App) GetRestorableSnapshot() (*RestorableSnapshot, error) {
	if runtime := snapshotState.Load(); runtime != nil {
		runtime.mu.Lock()
		empty := runtime.emptyWithSnapshot
		runtime.mu.Unlock()
		if empty == nil {
			return nil, nil
		}
		return &RestorableSnapshot{Name: empty.Name, Reason: empty.Reason, CreatedAt: empty.CreatedAt,
			Employees: empty.Employees, Periods: empty.Periods, LastMonth: empty.LastMonth,
			Dir: runtime.manager.Dir(), EmptyDatabase: true}, nil
	}
	if app.databaseOpen() || app.dbAppDir == "" {
		return nil, nil
	}
	dir := snapshotDir(app.dbAppDir)
	list, err := store.ListSnapshots(dir)
	if err != nil {
		return nil, err
	}
	latest := store.LatestVerifiedSnapshot(list)
	if latest == nil {
		return nil, nil
	}
	return &RestorableSnapshot{Name: latest.Name, Reason: latest.Reason, CreatedAt: latest.CreatedAt,
		Employees: latest.Employees, Periods: latest.Periods, LastMonth: latest.LastMonth, Dir: dir}, nil
}
