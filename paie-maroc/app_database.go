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

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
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
	// LegacyFile is a SQLite database still waiting next to the data (not imported
	// because PostgreSQL already held data).
	LegacyFile string `json:"legacyFile"`
}

// postgresRoot is where the bundled cluster lives. On Windows the service runs
// as NetworkService, which cannot read the user profile, so the cluster goes
// to ProgramData unless a sandbox data dir is forced.
func postgresRoot(appDir string, dataDirOverride bool) string {
	if goruntime.GOOS == "windows" && !dataDirOverride {
		programData := strings.TrimSpace(os.Getenv("ProgramData"))
		if programData == "" {
			programData = `C:\ProgramData`
		}
		return filepath.Join(programData, "PaieMaroc", "postgres")
	}
	return filepath.Join(appDir, "postgres")
}

// openDatabase starts (or reuses) the bundled PostgreSQL, opens the store and
// imports the SQLite-era base once.
func (app *App) openDatabase(ctx context.Context, appDir string, dataDirOverride bool) (*store.Store, error) {
	mode := pgserver.ModeService
	if strings.EqualFold(strings.TrimSpace(os.Getenv("PAIEMAROC_PG_MODE")), "process") {
		mode = pgserver.ModeProcess
	}
	server, err := pgserver.Ensure(ctx, pgserver.Config{
		Root:   postgresRoot(appDir, dataDirOverride),
		BinDir: strings.TrimSpace(os.Getenv("PAIEMAROC_PG_BIN")),
		Mode:   mode,
		Port:   postgresPort(),
		Log:    func(line string) { log.Println("postgres:", line) },
	})
	if errors.Is(err, pgserver.ErrNoBinaries) {
		return nil, errors.New("PostgreSQL est introuvable dans l'installation de PaieMaroc : réinstallez l'application")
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
	return database, nil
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
		return DatabaseStatus{}, err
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
