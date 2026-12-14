package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// BackupBeforeUpgrade dumps the database at dsn exactly as the previous
// application version left it, before Open creates or migrates anything.
// Tables that the older schema does not have yet are left out. It writes
// nothing and returns false when the database holds no application data
// (fresh install).
func BackupBeforeUpgrade(ctx context.Context, dsn, path string) (bool, error) {
	return BackupBeforeUpgradeWithConfig(ctx, dsn, path, nil)
}

// BackupBeforeUpgradeWithConfig is BackupBeforeUpgrade with the configuration
// files of the data folder in the backup header (see SetConfigFiles).
func BackupBeforeUpgradeWithConfig(ctx context.Context, dsn, path string, configFiles func() map[string]json.RawMessage) (bool, error) {
	db, err := openPostgres(dsn)
	if err != nil {
		return false, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	store := &Store{db: db, configFiles: configFiles}
	var found bool
	err = store.withPgx(ctx, func(conn *pgx.Conn) error {
		for _, table := range dataTables {
			var exists bool
			if err := conn.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				continue
			}
			if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+pgx.Identifier{table}.Sanitize()+`)`).Scan(&found); err != nil {
				return err
			}
			if found {
				return nil
			}
		}
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("sauvegarde avant mise à jour: %w", err)
	}
	if !found {
		return false, nil
	}
	if err := store.writeBackupFile(ctx, path, true); err != nil {
		return false, fmt.Errorf("sauvegarde avant mise à jour: %w", err)
	}
	return true, nil
}
