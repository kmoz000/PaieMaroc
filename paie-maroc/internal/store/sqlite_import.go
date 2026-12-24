package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	_ "modernc.org/sqlite" // read-only access to bases from the SQLite era
)

// ImportReport lists what an import copied, per table.
type ImportReport struct {
	Tables     map[string]int64 `json:"tables"`
	Rows       int64            `json:"rows"`
	DurationMS int64            `json:"durationMs"`
}

// ImportSQLite copies a SQLite-era database into PostgreSQL. It only
// runs on a database without data (ErrNotEmpty otherwise) and is all or
// nothing: one transaction, the SQLite file is opened read-only.
func (store *Store) ImportSQLite(ctx context.Context, sqlitePath string) (ImportReport, error) {
	startedAt := time.Now()
	if _, err := inspectSQLite(ctx, sqlitePath); err != nil {
		return ImportReport{}, err
	}
	var counts map[string]int64
	err := store.replaceAll(ctx, true, func(tx pgx.Tx) (map[string]int64, error) {
		var err error
		counts, err = loadSQLite(ctx, tx, sqlitePath)
		if err != nil {
			return counts, err
		}
		// The old base did not enforce it: a pay line of an unknown employee
		// (payroll_entries is no longer linked to employees, employee_scope.go).
		var orphans int64
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM payroll_entries pe LEFT JOIN employees e ON e.id = pe.employee_id
			WHERE e.id IS NULL`).Scan(&orphans); err != nil {
			return counts, err
		}
		if orphans > 0 {
			return counts, fmt.Errorf("import refusé : %d ligne(s) de paie sans salarié dans l'ancienne base", orphans)
		}
		return counts, nil
	})
	if err != nil {
		return ImportReport{}, err
	}
	report := ImportReport{Tables: counts, DurationMS: time.Since(startedAt).Milliseconds()}
	for _, count := range counts {
		report.Rows += count
	}
	return report, nil
}

func openSQLiteReadOnly(path string) (*sql.DB, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	location := url.URL{Scheme: "file", Path: filepath.ToSlash(absolute), RawQuery: "mode=ro"}
	if filepath.VolumeName(absolute) != "" { // Windows: file:///C:/...
		location.Path = "/" + location.Path
	}
	db, err := sql.Open("sqlite", location.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// inspectSQLite checks an old SQLite base (backup or live file) read-only.
func inspectSQLite(ctx context.Context, path string) (BackupInfo, error) {
	db, err := openSQLiteReadOnly(path)
	if err != nil {
		return BackupInfo{}, err
	}
	defer db.Close()
	info := BackupInfo{Users: []string{}}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM employees`).Scan(&info.Employees); err != nil {
		return BackupInfo{}, errNotABackup
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(MAX(period), '') FROM payroll_periods`).Scan(&info.Periods, &info.LastMonth); err != nil {
		return BackupInfo{}, errors.New("sauvegarde Radex Paie & RH incomplète (périodes manquantes)")
	}
	var integrity string
	if err := db.QueryRowContext(ctx, `PRAGMA quick_check`).Scan(&integrity); err != nil || integrity != "ok" {
		return BackupInfo{}, errors.New("la sauvegarde est corrompue (contrôle d'intégrité)")
	}
	return info, nil
}

// loadSQLite copies every known table present in the SQLite file. Only the
// columns both sides know are copied; older files simply leave newer columns
// to their PostgreSQL defaults.
func loadSQLite(ctx context.Context, tx pgx.Tx, path string) (map[string]int64, error) {
	db, err := openSQLiteReadOnly(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	present := map[string]bool{}
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		return nil, fmt.Errorf("lecture SQLite: %w", err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, err
		}
		present[name] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	counts := map[string]int64{}
	for _, table := range appTables {
		if !present[table] {
			continue
		}
		columns, err := sqliteColumns(ctx, db, table)
		if err != nil {
			return counts, err
		}
		quoted := make([]string, len(columns))
		for i, column := range columns {
			quoted[i] = `"` + column + `"`
		}
		source, err := db.QueryContext(ctx, `SELECT `+strings.Join(quoted, ", ")+` FROM "`+table+`"`)
		if err != nil {
			return counts, fmt.Errorf("lecture SQLite %s: %w", table, err)
		}
		count, err := copyTable(ctx, tx, table, columns, func() ([]any, error) {
			if !source.Next() {
				return nil, source.Err()
			}
			values := make([]any, len(columns))
			pointers := make([]any, len(columns))
			for i := range values {
				pointers[i] = &values[i]
			}
			if err := source.Scan(pointers...); err != nil {
				return nil, err
			}
			return values, nil
		})
		source.Close()
		if err != nil {
			return counts, err
		}
		counts[table] = count
	}
	return counts, nil
}

func sqliteColumns(ctx context.Context, db *sql.DB, table string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return nil, fmt.Errorf("schéma SQLite %s: %w", table, err)
	}
	defer rows.Close()
	var columns []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		columns = append(columns, name)
	}
	return columns, rows.Err()
}
