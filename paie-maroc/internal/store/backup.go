package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// Backup writes a consistent copy of the live database to path (SQLite VACUUM INTO).
func (store *Store) Backup(ctx context.Context, path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("chemin de sauvegarde vide")
	}
	var seq int
	var name, live string
	if err := store.db.QueryRowContext(ctx, `PRAGMA database_list`).Scan(&seq, &name, &live); err == nil && live != "" {
		if sameFile(path, live) || sameFile(path, live+"-wal") || sameFile(path, live+"-shm") {
			return errors.New("la sauvegarde ne peut pas remplacer la base de paie en cours d'utilisation")
		}
	}
	// Write next to the target, then rename: an existing backup is only replaced
	// once the new copy is complete.
	temp := path + ".tmp-" + time.Now().Format("150405.000000000")
	defer os.Remove(temp)
	if _, err := store.db.ExecContext(ctx, `VACUUM INTO ?`, temp); err != nil {
		return fmt.Errorf("sauvegarde SQLite: %w", err)
	}
	_ = os.Chmod(temp, 0o600)
	if err := os.Rename(temp, path); err != nil {
		return fmt.Errorf("remplacement de la sauvegarde: %w", err)
	}
	return nil
}

// sameFile reports whether both paths resolve to the same existing file.
func sameFile(a, b string) bool {
	left, err := os.Stat(a)
	if err != nil {
		return false
	}
	right, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(left, right)
}

// BackupInfo describes a backup candidate before restoring it.
type BackupInfo struct {
	Employees int    `json:"employees"`
	Periods   int    `json:"periods"`
	LastMonth string `json:"lastMonth"`
}

// InspectBackup opens a file read-only and checks it is a PaieMaroc database.
func InspectBackup(ctx context.Context, path string) (BackupInfo, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return BackupInfo{}, err
	}
	defer db.Close()
	var info BackupInfo
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM employees`).Scan(&info.Employees); err != nil {
		return BackupInfo{}, errors.New("ce fichier n'est pas une sauvegarde PaieMaroc")
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(MAX(period), '') FROM payroll_periods`).Scan(&info.Periods, &info.LastMonth); err != nil {
		return BackupInfo{}, errors.New("sauvegarde PaieMaroc incomplète (périodes manquantes)")
	}
	var integrity string
	if err := db.QueryRowContext(ctx, `PRAGMA quick_check`).Scan(&integrity); err != nil || integrity != "ok" {
		return BackupInfo{}, errors.New("la sauvegarde est corrompue (contrôle d'intégrité)")
	}
	return info, nil
}

// RestoreFile replaces livePath by backupPath after keeping a safety copy of the live
// database. The caller must close the store before and reopen it after.
func RestoreFile(ctx context.Context, backupPath, livePath string) (string, error) {
	if sameFile(backupPath, livePath) {
		return "", errors.New("choisissez une sauvegarde : ce fichier est la base de paie en cours d'utilisation")
	}
	if _, err := InspectBackup(ctx, backupPath); err != nil {
		return "", err
	}
	safety := strings.TrimSuffix(livePath, ".db") + ".avant-restauration-" + time.Now().Format("20060102-150405") + ".db"
	if err := copyFile(livePath, safety); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("copie de sécurité: %w", err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		_ = os.Remove(livePath + suffix)
	}
	if err := copyFile(backupPath, livePath); err != nil {
		return safety, fmt.Errorf("restauration: %w", err)
	}
	return safety, nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
