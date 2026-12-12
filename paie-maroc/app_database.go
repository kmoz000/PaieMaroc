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
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/appdata"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/brand"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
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
	// ServiceInstallable: Windows cluster run as the user's process (standard
	// user, or UAC declined); an administrator may install the service.
	ServiceInstallable bool `json:"serviceInstallable"`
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
	Service string // "" = current name
	Note    string // why a pre-rename location is still used
}

// postgresPlace locates the cluster. On Windows the service runs as
// NetworkService, which cannot read the user profile, so the cluster goes to
// ProgramData unless a sandbox data dir is forced; the pre-rename
// %ProgramData%\PaieMaroc\postgres is migrated there (one UAC prompt) and kept
// in place, with its PaieMarocDB service, whenever that fails.
func postgresPlace(ctx context.Context, appDir string, dataDirOverride bool) clusterPlace {
	legacy := legacyDataDir() && !dataDirOverride
	if goruntime.GOOS != "windows" || dataDirOverride {
		place := clusterPlace{Root: filepath.Join(appDir, "postgres")}
		if legacy {
			place.Service = pgserver.LegacyLaunchAgentLabel
		}
		return place
	}
	programData := strings.TrimSpace(os.Getenv("ProgramData"))
	if programData == "" {
		programData = `C:\ProgramData`
	}
	return windowsClusterPlace(ctx, programData, legacy || version == updater.DevVersion, elevatePowerShell)
}

// windowsClusterPlace decides between the current and pre-rename ProgramData
// roots and runs the elevated migration when it is safe to.
func windowsClusterPlace(ctx context.Context, programData string, keepLegacy bool, elevate func(ctx context.Context, script string) error) clusterPlace {
	current := filepath.Join(programData, brand.DataDirName, "postgres")
	old := filepath.Join(programData, brand.LegacyDataDirName, "postgres")
	legacyPlace := func(note string) clusterPlace {
		log.Println("postgres:", note)
		return clusterPlace{Root: old, Service: pgserver.LegacyServiceName, Note: note}
	}
	if appdata.ClusterExists(current) || !appdata.ClusterExists(old) {
		return clusterPlace{Root: current}
	}
	if keepLegacy {
		return legacyPlace("base conservée dans " + old + " jusqu'à la validation de la mise à jour")
	}
	binRel := pgserver.BinRel(old)
	if binRel == "" {
		return legacyPlace("binaires PostgreSQL introuvables dans " + old)
	}
	script := pgserver.MigrationScript(pgserver.MigrationPlan{
		OldRoot: old, NewRoot: current,
		OldService: pgserver.LegacyServiceName, NewService: pgserver.ServiceName,
		BinRel: binRel,
	})
	if err := elevate(ctx, script); err != nil {
		return legacyPlace("migration de la base vers " + current + " annulée: " + err.Error())
	}
	if !appdata.ClusterExists(current) {
		return legacyPlace("migration de la base vers " + current + " non effectuée")
	}
	log.Println("postgres: base migrée vers", current)
	return clusterPlace{Root: current}
}

// elevatePowerShell runs script elevated (UAC) and fails on a non-zero exit.
// The prompt is bounded by pgserver.ElevationTimeout: left open (or without a
// desktop) it must not block the start.
func elevatePowerShell(ctx context.Context, script string) error {
	ctx, cancel := context.WithTimeout(ctx, pgserver.ElevationTimeout)
	defer cancel()
	out, err := runCommand(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", pgserver.ElevatedCommand(script))
	if err != nil {
		return fmt.Errorf("%v %s", err, strings.TrimSpace(out))
	}
	return nil
}

// openDatabase starts (or reuses) the bundled PostgreSQL, opens the store and
// imports the SQLite-era base once.
func (app *App) openDatabase(ctx context.Context, appDir string, dataDirOverride bool) (*store.Store, error) {
	mode := pgserver.ModeService
	if strings.EqualFold(brand.Env("PG_MODE"), "process") {
		mode = pgserver.ModeProcess
	}
	place := postgresPlace(ctx, appDir, dataDirOverride)
	server, err := pgserver.Ensure(ctx, pgserver.Config{
		Root:    place.Root,
		Service: place.Service,
		BinDir:  brand.Env("PG_BIN"),
		Mode:    mode,
		Port:    postgresPort(),
		Log:     func(line string) { log.Println("postgres:", line) },
	})
	if errors.Is(err, pgserver.ErrNoBinaries) {
		return nil, errors.New("PostgreSQL est introuvable dans l'installation de " + brand.DisplayName + " : réinstallez l'application")
	}
	if err != nil {
		return nil, fmt.Errorf("démarrage de la base PostgreSQL: %w", err)
	}
	app.pgServer = server
	if err := backupBeforeUpgrade(ctx, appDir, server.DSN(pgserver.Database)); err != nil {
		return nil, err
	}
	database, err := store.Open(server.DSN(pgserver.Database))
	if err != nil {
		return nil, fmt.Errorf("ouverture de la base PostgreSQL: %w", err)
	}
	if err := app.migrateLegacyDatabase(ctx, database, appDir); err != nil {
		_ = database.Close()
		return nil, err
	}
	// Restart PostgreSQL if it dies while the app runs (pg_ctl in process
	// mode, the OS service otherwise); the pool reconnects by itself.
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

// InstallDatabaseService moves PostgreSQL under the Windows service
// (« Installer le service Windows (administrateur) »): one UAC prompt, bounded
// by pgserver.ElevationTimeout; on refusal the cluster keeps running as the
// user's process.
func (app *App) InstallDatabaseService() (DatabaseStatus, error) {
	if _, err := app.requireAdmin(); err != nil {
		return DatabaseStatus{}, err
	}
	if app.pgServer == nil || !app.pgServer.ServiceInstallable() {
		return DatabaseStatus{}, errors.New("le service Windows est déjà en place ou n'est pas disponible sur ce système")
	}
	// The watchdog would restart the cluster while it changes hands.
	if app.pgWatchdog != nil {
		app.pgWatchdog.Stop()
	}
	err := app.pgServer.InstallService(app.ctx)
	app.pgWatchdog = app.pgServer.Watch(app.ctx, watchConfig(app.store))
	if err != nil {
		return DatabaseStatus{}, fmt.Errorf("installation du service Windows: %w", err)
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
		status.ServiceInstallable = app.pgServer.ServiceInstallable()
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
