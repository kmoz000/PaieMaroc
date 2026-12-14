package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/brand"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/telemetry"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/usererr"
)

const (
	legacyDatabaseName = "paie-maroc.db"
	migrationInfoName  = "postgres-migration.json"
)

// SQLiteMigration records the one-time import of the SQLite-era database.
type SQLiteMigration struct {
	MigratedAt string           `json:"migratedAt"`
	Source     string           `json:"source"`
	Backup     string           `json:"backup"`
	Rows       int64            `json:"rows"`
	Tables     map[string]int64 `json:"tables"`
}

// DatabaseStatus is the read-only summary shown in the settings screen.
type DatabaseStatus struct {
	Engine     string           `json:"engine"`
	Supervisor string           `json:"supervisor"`
	Port       int              `json:"port"`
	DataDir    string           `json:"dataDir"`
	Migration  *SQLiteMigration `json:"migration"`
	// LegacyServices: Windows services of an earlier version still
	// registered (RadexPaieRHDB, PaieMarocDB); an administrator may remove
	// them once with « Retirer l'ancien service Windows ».
	LegacyServices []string `json:"legacyServices"`
	// Notice explains where this account's database comes from (moved into
	// the profile, belongs to another Windows account…), until dismissed.
	Notice *pgserver.Notice `json:"notice"`
	// Health is the watchdog's state (nil before the database started).
	Health *pgserver.Health `json:"health"`
	// LegacyFile is a SQLite database still waiting next to the data (not imported
	// because PostgreSQL already held data).
	LegacyFile string `json:"legacyFile"`
}

// clusterPlace is where the bundled cluster lives and which OS service
// supervises it.
type clusterPlace struct {
	Root    string
	Service string // "" = current name (macOS launchd agent)
	// InPlace: a machine-wide Windows cluster of an earlier version used where
	// it is; its ACL is left alone (it may be shared with the old service).
	InPlace  bool
	Notice   *pgserver.Notice
	Services []string
	Fallback *clusterPlace
	finalize func() error
}

// postgresPlace locates the cluster. Every OS account has its own private
// cluster in its profile: <config>/RadexPaieRH/postgres on macOS and Linux,
// %LOCALAPPDATA%\RadexPaieRH\postgres on Windows (moved there from the
// machine-wide %ProgramData% folder of earlier versions, see
// pgserver.PlacePerUser). A sandbox data dir keeps everything inside it.
func postgresPlace(ctx context.Context, appDir string, dataDirOverride bool) clusterPlace {
	legacy := legacyDataDir() && !dataDirOverride
	if goruntime.GOOS != "windows" || dataDirOverride {
		place := clusterPlace{Root: filepath.Join(appDir, "postgres")}
		if legacy {
			place.Service = pgserver.LegacyLaunchAgentLabel
		}
		return place
	}
	localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if localAppData == "" {
		localAppData, _ = os.UserCacheDir()
	}
	programData := strings.TrimSpace(os.Getenv("ProgramData"))
	if programData == "" {
		programData = `C:\ProgramData`
	}
	// pgserver.ProcessAlive counts another session's postmaster as alive.
	return windowsClusterPlace(ctx, localAppData, programData, version == updater.DevVersion, runCommand, pgserver.ProcessAlive)
}

// windowsClusterPlace: this Windows account's private cluster, never through
// a service and never with a UAC prompt.
func windowsClusterPlace(ctx context.Context, localAppData, programData string, noMove bool,
	run func(ctx context.Context, name string, args ...string) (string, error), alive func(int) bool) clusterPlace {
	found := pgserver.PlacePerUser(ctx, pgserver.PerUserOptions{
		NewRoot: filepath.Join(localAppData, brand.DataDirName, "postgres"),
		Legacy: []pgserver.LegacyRoot{
			{Root: filepath.Join(programData, brand.DataDirName, "postgres"), Service: pgserver.ServiceName},
			{Root: filepath.Join(programData, brand.LegacyDataDirName, "postgres"), Service: pgserver.LegacyServiceName},
		},
		NoMove: noMove,
		Run:    run,
		Alive:  alive,
		Log:    func(line string) { log.Println("postgres:", line) },
	})
	return fromPerUser(found)
}

func fromPerUser(found pgserver.PerUserPlace) clusterPlace {
	place := clusterPlace{Root: found.Root, InPlace: found.InPlace, Notice: found.Notice, Services: found.Services,
		finalize: func() error {
			// The copy is the user's database from now on; only then is the
			// machine-wide source retired.
			if err := found.MarkOpened(); err != nil {
				return err
			}
			return found.Finalize(time.Now())
		}}
	if found.Fallback != nil {
		fallback := fromPerUser(*found.Fallback)
		fallback.Notice = &pgserver.Notice{
			Kind:  pgserver.NoticeFailed,
			Title: "Base de données pas encore déplacée dans votre profil",
			Message: "La copie de votre base dans votre profil Windows n'a pas démarré : la base est utilisée à son emplacement actuel (" +
				found.Fallback.Root + "). Un nouvel essai a lieu au prochain démarrage. Aucune donnée n'a été modifiée.",
			Source: found.Fallback.Root,
		}
		place.Fallback = &fallback
	}
	return place
}

// databasePlace remembers, for Paramètres, the legacy services and the data
// folder of the running session.
var databasePlace struct {
	sync.Mutex
	appDir   string
	services []string
}

const (
	databaseNoticeName          = "database-notice.json"
	databaseNoticeDismissedName = "database-notice-dismissed.json"
)

// rememberDatabaseNotice keeps the notice until the user dismisses it; a
// service notice that no longer applies disappears by itself, and a notice
// once closed is not shown again for the same situation.
func rememberDatabaseNotice(appDir string, notice *pgserver.Notice) {
	path := filepath.Join(appDir, databaseNoticeName)
	if notice != nil {
		var dismissed pgserver.Notice
		if raw, err := os.ReadFile(filepath.Join(appDir, databaseNoticeDismissedName)); err == nil &&
			json.Unmarshal(raw, &dismissed) == nil && dismissed.Kind == notice.Kind && dismissed.Source == notice.Source {
			return
		}
	}
	if notice == nil {
		if previous := readDatabaseNotice(appDir); previous != nil && (previous.Kind == pgserver.NoticeService || previous.Kind == pgserver.NoticeFailed) {
			_ = os.Remove(path)
		}
		return
	}
	if err := writeJSONFile(path, notice); err != nil {
		log.Println("postgres: avis:", err)
	}
}

func readDatabaseNotice(appDir string) *pgserver.Notice {
	raw, err := os.ReadFile(filepath.Join(appDir, databaseNoticeName))
	if err != nil {
		return nil
	}
	var notice pgserver.Notice
	if json.Unmarshal(raw, &notice) != nil || notice.Message == "" {
		return nil
	}
	return &notice
}

// GetDatabaseNotice returns the notice about this account's database (moved
// into the profile, belongs to another Windows account…), or nil. Readable
// before sign-in: a fresh private database starts at the setup wizard.
func (app *App) GetDatabaseNotice() (*pgserver.Notice, error) {
	databasePlace.Lock()
	appDir := databasePlace.appDir
	databasePlace.Unlock()
	if appDir == "" {
		return nil, nil
	}
	return readDatabaseNotice(appDir), nil
}

// DismissDatabaseNotice hides the notice for good.
func (app *App) DismissDatabaseNotice() error {
	databasePlace.Lock()
	appDir := databasePlace.appDir
	databasePlace.Unlock()
	if appDir == "" {
		return nil
	}
	if notice := readDatabaseNotice(appDir); notice != nil {
		_ = writeJSONFile(filepath.Join(appDir, databaseNoticeDismissedName), notice)
	}
	if err := os.Remove(filepath.Join(appDir, databaseNoticeName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// ensureServer starts (or reuses, or repairs) this account's PostgreSQL.
// clusterConfig is how this app runs the cluster of place.
func clusterConfig(place clusterPlace) pgserver.Config {
	// Windows: always the user's own process (no service, no UAC prompt).
	mode := pgserver.ModeService
	if goruntime.GOOS == "windows" || strings.EqualFold(brand.Env("PG_MODE"), "process") {
		mode = pgserver.ModeProcess
	}
	return pgserver.Config{
		Root:     place.Root,
		Service:  place.Service,
		KeepACL:  place.InPlace,
		BinDir:   brand.Env("PG_BIN"),
		Mode:     mode,
		Port:     postgresPort(),
		Alive:    processAlive,
		Log:      func(line string) { log.Println("postgres:", line) },
		Progress: startup.progress,
		Journal:  startup.recordRecovery,
	}
}

func (app *App) ensureServer(ctx context.Context) (*pgserver.Server, error) {
	appDir, dataDirOverride := app.dbAppDir, app.dbOverride
	place := postgresPlace(ctx, appDir, dataDirOverride)
	ensure := func(place clusterPlace) (*pgserver.Server, error) {
		startup.mu.Lock()
		startup.root = place.Root
		startup.mu.Unlock()
		return pgserver.Ensure(ctx, clusterConfig(place))
	}
	server, err := ensure(place)
	if err != nil && !errors.Is(err, pgserver.ErrNoBinaries) && place.Fallback != nil {
		log.Println("postgres: la copie dans le profil ne démarre pas, ancienne base utilisée sur place:", err)
		place = *place.Fallback
		server, err = ensure(place)
	}
	databasePlace.Lock()
	databasePlace.appDir, databasePlace.services = appDir, place.Services
	databasePlace.Unlock()
	rememberDatabaseNotice(appDir, place.Notice)
	app.currentPlace = place
	if errors.Is(err, pgserver.ErrNoBinaries) {
		return nil, telemetry.WithCode(telemetry.CodePGNoBinaries, errors.New("PostgreSQL est introuvable dans l'installation de "+brand.DisplayName+" : réinstallez l'application"))
	}
	return server, err
}

// openDatabaseOnce starts (or reuses) the bundled PostgreSQL, opens the
// store and imports the SQLite-era base once.
func (app *App) openDatabaseOnce(ctx context.Context) (*store.Store, error) {
	appDir := app.dbAppDir
	server, err := app.ensureServer(ctx)
	if errors.Is(err, pgserver.ErrNoBinaries) || telemetry.CodeOf(err) == telemetry.CodePGNoBinaries {
		return nil, err
	}
	if err != nil {
		// The server did not come up: not a sign of a broken update.
		noteUpdateInconclusive("base PostgreSQL non démarrée : " + err.Error())
		return nil, fmt.Errorf("démarrage de la base PostgreSQL: %w", err)
	}
	place := app.currentPlace
	startup.progress(pgserver.Progress{Phase: PhaseStartupMigrating, Percent: 92, Message: "Mise à jour de la structure des données…"})
	app.pgServer = server
	// From here a failure comes from this version (pre-update backup, schema
	// migration): it counts against a fresh update, which may roll back.
	failed := func(err error) (*store.Store, error) {
		noteUpdateStartFailed(err.Error())
		return nil, err
	}
	if err := app.backupBeforeUpgrade(ctx, appDir, server.DSN(pgserver.Database)); err != nil {
		return failed(err)
	}
	database, err := store.Open(server.DSN(pgserver.Database))
	if err != nil {
		return failed(fmt.Errorf("ouverture de la base PostgreSQL: %w", err))
	}
	app.attachConfigFiles(database) // backups carry the configuration files
	if err := app.migrateLegacyDatabase(ctx, database, appDir); err != nil {
		_ = database.Close()
		return failed(err)
	}
	// The store is open: this version works (updater health), and a cluster
	// copied into the profile retires its machine-wide source.
	markUpdateHealthy()
	if place.finalize != nil {
		if err := place.finalize(); err != nil {
			log.Println("postgres: ancien dossier:", err)
		}
	}
	// Restart PostgreSQL if it dies while the app runs (pg_ctl in process
	// mode, the OS service otherwise); the pool reconnects by itself.
	if app.pgWatchdog != nil {
		app.pgWatchdog.Stop()
	}
	app.pgWatchdog = server.Watch(ctx, watchConfig(database))
	return database, nil
}

func watchConfig(database *store.Store) pgserver.WatchConfig {
	return pgserver.WatchConfig{
		Check: database.Ping,
		OnChange: func(health pgserver.Health) {
			log.Printf("postgres: surveillance %s — %s %s", health.State, health.Message, health.LastError)
		},
	}
}

// migrateLegacyDatabase imports <appDir>/paie-maroc.db into an empty
// PostgreSQL base. A dated copy is taken first; the original is renamed to
// .migrated only after a successful import and is never deleted. On failure
// the SQLite file is left exactly as it was.
func (app *App) migrateLegacyDatabase(ctx context.Context, database *store.Store, appDir string) error {
	app.migrationInfoPath = filepath.Join(appDir, migrationInfoName)
	legacy := filepath.Join(appDir, legacyDatabaseName)
	if _, err := os.Stat(legacy); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("lecture de l'ancienne base %s: %w", legacy, err)
	}
	hasData, err := database.HasData(ctx)
	if err != nil {
		return fmt.Errorf("contrôle de la base PostgreSQL: %w", err)
	}
	if hasData {
		app.legacyDatabasePath = legacy
		return nil
	}
	failed := func(step string, cause error) error {
		return fmt.Errorf("migration de l'ancienne base vers PostgreSQL impossible (%s) : %v. "+
			"Le fichier %s n'a pas été modifié ; contactez le support avant de continuer", step, cause, legacy)
	}
	backup := legacy + ".pre-postgres-" + time.Now().Format("20060102-150405")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := copyFileIfExists(legacy+suffix, backup+suffix); err != nil {
			return failed("copie de sécurité", err)
		}
	}
	report, err := database.ImportSQLite(ctx, legacy)
	if err != nil {
		return failed("import", err)
	}
	migrated := legacy + ".migrated"
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, statErr := os.Stat(legacy + suffix); statErr == nil {
			_ = os.Rename(legacy+suffix, migrated+suffix)
		}
	}
	if err := os.Rename(legacy, migrated); err != nil {
		// The data is in PostgreSQL; the next start sees a non-empty base and
		// leaves the file alone.
		log.Printf("ancienne base importée mais non renommée: %v", err)
		migrated = legacy
	}
	info := SQLiteMigration{
		MigratedAt: time.Now().Format(time.RFC3339), Source: migrated, Backup: backup,
		Rows: report.Rows, Tables: report.Tables,
	}
	if raw, err := json.MarshalIndent(info, "", "  "); err == nil {
		_ = os.WriteFile(app.migrationInfoPath, raw, 0o600)
	}
	return nil
}

func copyFileIfExists(from, to string) error {
	in, err := os.Open(from)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(to)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// GetDatabaseStatus describes the database engine for the settings screen.
func (app *App) GetDatabaseStatus() (DatabaseStatus, error) {
	if _, err := app.requireAdmin(); err != nil {
		// While PostgreSQL is down the role cannot be read: an open session
		// still sees the watchdog state (nothing else) to know what happens.
		if usererr.IsDatabaseUnavailable(err) && app.sessionStillOpen() && app.pgWatchdog != nil {
			health := app.pgWatchdog.Health()
			return DatabaseStatus{Engine: "PostgreSQL " + strings.TrimSuffix(pgserver.Version, ".0"), Health: &health}, nil
		}
		return DatabaseStatus{}, err
	}
	return app.databaseStatus()
}

// RemoveLegacyDatabaseServices removes the Windows services of earlier
// versions (« Retirer l'ancien service Windows », administrators): one UAC
// prompt, only on this click, bounded by pgserver.ElevationTimeout. The data
// is untouched; a cluster still used in place moves into the profile at the
// next start.
func (app *App) RemoveLegacyDatabaseServices() (DatabaseStatus, error) {
	if _, err := app.requireAdmin(); err != nil {
		return DatabaseStatus{}, err
	}
	databasePlace.Lock()
	services := append([]string(nil), databasePlace.services...)
	databasePlace.Unlock()
	if len(services) == 0 {
		return app.databaseStatus()
	}
	ctx := app.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	err := pgserver.RemoveLegacyServices(ctx, runCommand, services)
	remaining := pgserver.RegisteredServices(ctx, runCommand, services)
	databasePlace.Lock()
	databasePlace.services = remaining
	databasePlace.Unlock()
	if err != nil {
		return DatabaseStatus{}, fmt.Errorf("ancien service Windows: %w", err)
	}
	return app.databaseStatus()
}

func (app *App) databaseStatus() (DatabaseStatus, error) {
	status := DatabaseStatus{
		Engine:     "PostgreSQL " + strings.TrimSuffix(pgserver.Version, ".0"),
		LegacyFile: app.legacyDatabasePath,
	}
	if app.pgServer != nil {
		status.Supervisor = app.pgServer.Supervisor
		status.Port = app.pgServer.Port()
		status.DataDir = app.pgServer.DataDir()
	}
	databasePlace.Lock()
	status.LegacyServices = append([]string{}, databasePlace.services...)
	appDir := databasePlace.appDir
	databasePlace.Unlock()
	if appDir != "" {
		status.Notice = readDatabaseNotice(appDir)
	}
	if app.pgWatchdog != nil {
		health := app.pgWatchdog.Health()
		status.Health = &health
	}
	if app.migrationInfoPath != "" {
		if raw, err := os.ReadFile(app.migrationInfoPath); err == nil {
			var info SQLiteMigration
			if json.Unmarshal(raw, &info) == nil {
				status.Migration = &info
			}
		}
	}
	return status, nil
}
