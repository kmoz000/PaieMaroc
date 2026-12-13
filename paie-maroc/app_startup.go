package main

// Start of the database, observable by the UI: the window shows a progress
// screen (extraction, initialisation, démarrage, migration with a percentage)
// instead of a blank page, and every failure comes with « Réessayer »,
// « Réparer la base » and « Copier le diagnostic » — never a dead window.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/telemetry"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/usererr"
	"github.com/wailsapp/wails/v2/pkg/options"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Startup phases (StartupStatus.Phase) beyond pgserver's.
const (
	PhaseStartupMigrating = "migration"
	PhaseStartupReady     = "pret"
	PhaseStartupError     = "erreur"
	PhaseStartupRetrying  = "nouvel-essai"
)

// StartupStatus is what the progress screen shows.
type StartupStatus struct {
	Phase   string `json:"phase"`
	Percent int    `json:"percent"`
	Message string `json:"message"`
	// Error is the French explanation when Phase is "erreur"; Code its
	// stable code (PG_DISK_FULL…).
	Error string `json:"error,omitempty"`
	Code  string `json:"code,omitempty"`
	// Attempt counts the automatic attempts of this start.
	Attempt int `json:"attempt"`
}

// startupTracker is shared by the start goroutine and the bound methods.
type startupTracker struct {
	mu      sync.Mutex
	status  StartupStatus
	running bool
	appDir  string
	root    string
	journal []string
}

var startup = &startupTracker{status: StartupStatus{Phase: pgserver.PhasePreparing, Message: "Démarrage de Radex Paie & RH…"}}

func (tracker *startupTracker) set(fn func(*StartupStatus)) {
	tracker.mu.Lock()
	fn(&tracker.status)
	tracker.mu.Unlock()
}

func (tracker *startupTracker) get() StartupStatus {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	return tracker.status
}

func (tracker *startupTracker) progress(step pgserver.Progress) {
	tracker.set(func(status *StartupStatus) {
		status.Phase, status.Message = step.Phase, step.Message
		if step.Percent > status.Percent {
			status.Percent = step.Percent
		}
	})
}

// recordRecovery keeps the recoveries of this run for the diagnostic and
// writes them to the update/diagnostic journal (Paramètres).
func (tracker *startupTracker) recordRecovery(message string) {
	tracker.mu.Lock()
	tracker.journal = append(tracker.journal, time.Now().Format("15:04:05")+" "+message)
	if len(tracker.journal) > 30 {
		tracker.journal = tracker.journal[len(tracker.journal)-30:]
	}
	tracker.mu.Unlock()
	if dir, err := updateStateDir(); err == nil {
		updater.AppendJournal(dir, updater.JournalEntry{Level: updater.LevelInfo, Event: "reparation-base", Version: version, Message: message})
	}
}

// GetStartupStatus is polled by the progress screen until "pret".
func (app *App) GetStartupStatus() StartupStatus { return startup.get() }

// RetryStartup starts the database again after a failure (« Réessayer »).
func (app *App) RetryStartup() StartupStatus {
	app.launchDatabaseStart(false)
	return startup.get()
}

// RepairDatabase runs the recovery steps (« Réparer la base »): stale
// postmaster.pid, hung or orphan PostgreSQL processes, damaged binaries
// (re-extracted), interrupted repair of pg_hba.conf, lost credentials. At
// start-up it replaces the failed start; while the app runs (watchdog given
// up) it restarts the cluster and resumes the watchdog. Data is never deleted.
func (app *App) RepairDatabase() (StartupStatus, error) {
	if app.databaseOpen() && app.pgServer != nil {
		ctx := app.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		startup.recordRecovery("« Réparer la base » demandé.")
		_, err := app.ensureServer(ctx)
		if app.pgWatchdog != nil {
			app.pgWatchdog.Resume()
		}
		if err != nil {
			return startup.get(), fmt.Errorf("réparation de la base: %w", err)
		}
		return startup.get(), nil
	}
	startup.recordRecovery("« Réparer la base » demandé au démarrage.")
	app.launchDatabaseStart(true)
	return startup.get(), nil
}

// GetStartupDiagnostic is the text « Copier le diagnostic » puts on the
// clipboard for support (no payroll data: paths, versions, errors, logs).
func (app *App) GetStartupDiagnostic() string {
	status := startup.get()
	startup.mu.Lock()
	root, appDir, recoveries := startup.root, startup.appDir, append([]string(nil), startup.journal...)
	startup.mu.Unlock()
	var b strings.Builder
	fmt.Fprintf(&b, "Radex Paie & RH %s — %s/%s — %s\n", version, goruntime.GOOS, goruntime.GOARCH, time.Now().Format(time.RFC3339))
	fmt.Fprintf(&b, "Étape : %s (%d %%) %s\n", status.Phase, status.Percent, status.Message)
	if status.Error != "" {
		fmt.Fprintf(&b, "Erreur [%s] : %s\n", status.Code, status.Error)
	}
	fmt.Fprintf(&b, "Données : %s\nPostgreSQL : %s\n", appDir, root)
	if app.pgWatchdog != nil {
		health := app.pgWatchdog.Health()
		fmt.Fprintf(&b, "Surveillance : %s — %s %s\n", health.State, health.Message, health.LastError)
	}
	if len(recoveries) > 0 {
		b.WriteString("Réparations :\n  " + strings.Join(recoveries, "\n  ") + "\n")
	}
	if root != "" {
		for _, name := range []string{"postgres.log", "pg-credentials.json"} {
			info, err := os.Stat(filepath.Join(root, name))
			if err != nil {
				fmt.Fprintf(&b, "%s : absent\n", name)
				continue
			}
			fmt.Fprintf(&b, "%s : %d octets\n", name, info.Size())
		}
		if raw, err := os.ReadFile(filepath.Join(root, "postgres.log")); err == nil {
			text := string(raw)
			if len(text) > 1500 {
				text = "…" + text[len(text)-1500:]
			}
			b.WriteString("--- postgres.log\n" + text + "\n")
		}
		if matches, _ := filepath.Glob(filepath.Join(root, "pgdata", "log", "postgresql-*.log")); len(matches) > 0 {
			newest, newestTime := "", time.Time{}
			for _, path := range matches {
				if info, err := os.Stat(path); err == nil && info.ModTime().After(newestTime) {
					newest, newestTime = path, info.ModTime()
				}
			}
			if raw, err := os.ReadFile(newest); err == nil {
				text := string(raw)
				if len(text) > 2500 {
					text = "…" + text[len(text)-2500:]
				}
				b.WriteString("--- " + filepath.Base(newest) + "\n" + text + "\n")
			}
		}
	}
	return b.String()
}

func (app *App) databaseOpen() bool {
	app.dbMu.RLock()
	defer app.dbMu.RUnlock()
	return app.store != nil
}

// launchDatabaseStart starts the database in the background unless a start
// is already running.
func (app *App) launchDatabaseStart(repair bool) {
	startup.mu.Lock()
	if startup.running || app.databaseOpen() {
		startup.mu.Unlock()
		return
	}
	startup.running = true
	startup.status = StartupStatus{Phase: pgserver.PhasePreparing, Percent: 1, Message: "Préparation de la base de données…"}
	if repair {
		startup.status = StartupStatus{Phase: pgserver.PhaseRepairing, Percent: 1, Message: "Réparation de la base de données…"}
	}
	startup.mu.Unlock()
	go app.runDatabaseStart()
}

// automaticAttempts: a start is retried twice by itself before showing the
// error (an antivirus scan, a postmaster of a closed session still exiting).
var automaticAttempts = 3

func (app *App) runDatabaseStart() {
	defer func() {
		startup.mu.Lock()
		startup.running = false
		startup.mu.Unlock()
	}()
	ctx := app.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	var err error
	for attempt := 1; attempt <= automaticAttempts; attempt++ {
		startup.set(func(status *StartupStatus) { status.Attempt = attempt })
		dbStart := time.Now()
		var database *store.Store
		database, err = app.openDatabaseOnce(ctx)
		if err == nil {
			app.dbMu.Lock()
			app.store, app.startupErr = database, nil
			app.dbMu.Unlock()
		}
		app.telemetryDatabaseOpened(dbStart, err)
		if err == nil {
			// --selfcheck only opens the database (no collector, no relay).
			if !selfcheckMode {
				telemetryStartupDone()
				app.afterDatabaseOpened(ctx)
			}
			startup.set(func(status *StartupStatus) {
				status.Phase, status.Percent, status.Message, status.Error, status.Code = PhaseStartupReady, 100, "Prêt.", "", ""
			})
			return
		}
		if !retryable(err) || attempt == automaticAttempts || ctx.Err() != nil {
			break
		}
		pause := time.Duration(attempt*attempt) * 3 * time.Second
		startup.set(func(status *StartupStatus) {
			status.Phase = PhaseStartupRetrying
			status.Message = fmt.Sprintf("La base de données n'a pas démarré (%s). Nouvel essai dans %d s…", usererr.Message(err), int(pause/time.Second))
		})
		select {
		case <-ctx.Done():
		case <-time.After(pause):
		}
	}
	app.dbMu.Lock()
	app.startupErr = err
	app.dbMu.Unlock()
	startup.set(func(status *StartupStatus) {
		status.Phase, status.Error, status.Code = PhaseStartupError, usererr.Message(err), telemetry.CodeOf(err)
		status.Message = "La base de données n'a pas pu démarrer."
	})
}

// retryable: errors the user must act on are shown at once.
func retryable(err error) bool {
	switch telemetry.CodeOf(err) {
	case telemetry.CodePGDiskFull, telemetry.CodePGDataReadOnly, telemetry.CodePGNoBinaries, telemetry.CodePGBinariesBlocked:
		return false
	}
	return !errors.Is(err, pgserver.ErrNoBinaries)
}

// onSecondInstance: another launch of the application by the same Windows
// account shows this window (the second process exits by itself).
func (app *App) onSecondInstance(options.SecondInstanceData) {
	if app.ctx == nil {
		return
	}
	wruntime.WindowUnminimise(app.ctx)
	wruntime.WindowShow(app.ctx)
	wruntime.EventsEmit(app.ctx, "second-instance")
}

// singleInstanceID is one lock per data folder: per Windows account in
// production, per sandbox (RADEXPAIERH_DATA_DIR, e2e) in tests, so two test
// instances with their own data still run side by side.
func singleInstanceID() string {
	id := "ma.radex.paierh"
	if resolved, _, err := resolveDataDir(false); err == nil {
		sum := sha256.Sum256([]byte(strings.ToLower(resolved.Dir)))
		id += "-" + hex.EncodeToString(sum[:6])
	}
	return id
}
