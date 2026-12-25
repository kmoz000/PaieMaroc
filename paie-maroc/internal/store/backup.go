package store

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Backup files are a portable logical dump: gzip'd JSON lines, one header line
// then one line per row ({"t": table, "r": [values in header column order]}),
// tables in appTables order. No pg_dump needed, and readable by any version
// that knows the format.
const (
	BackupFormat        = "paiemaroc-backup" // file format identifier: never renamed
	BackupFormatVersion = 1
	// BackupExtension is the suggested file extension for new backups.
	BackupExtension = ".paiebak"
)

// appTables lists every application table, parents before children so rows
// can be reloaded with foreign keys enforced.
var appTables = []string{
	"users",
	"sites",
	"employees",
	"payroll_periods",
	"payroll_entries",
	"attendance_devices",
	"attendance_employee_links",
	"attendance_punches",
	"attendance_punch_changes",
	"attendance_sync_state",
	"attendance_holidays",
	"attendance_work_policy",
	"employee_leaves",
	"navette_entries",
	// Employee history (fiche collaborateur): field changes and the journal
	// of produced HR documents. No foreign keys; older backups have neither.
	"employee_changes",
	"hr_document_log",
	// Talents & stagiaires and their onboarding (talents.go, talent_onboarding.go).
	// Parent before child. No foreign keys; older backups have neither.
	"talents",
	"talent_onboarding",
	// Annual reminders « Fait » / « Reporter » (reminder_marks.go). No
	// foreign keys; older backups have none.
	"annual_reminder_marks",
	// Employee documents and their tombstones (employee_documents.go); the
	// content is bytea (base64 in the dump). No foreign keys; older backups
	// have none.
	"employee_documents",
	"app_settings",
	// Cross-site user administration (user_admin.go): the directory the
	// group's instances publish and the audit of user commands (which also
	// keeps a replayed command from applying twice). No foreign keys; older
	// backups have neither.
	"relay_user_directory",
	"user_admin_audit",
	// Relay identity conflicts and the installation codes of the group
	// (sync_conflicts.go). No foreign keys; older backups have neither.
	"sync_conflicts",
	"relay_installation_codes",
	// Decoded change log (change_log.go): metadata only, no foreign keys;
	// older backups have none.
	"change_log",
	// The relay cursor rewinds with the data on restore, so the chain is
	// re-applied from that point. The outbox is not backed up: unsent local
	// edits survive a restore and are still sent.
	"relay_cursor",
	// Situation codes chosen for préétabli CNSS employees (cnss_situations.go).
	"cnss_situations",
}

// dataTables are the tables whose content means "this database is in use".
// sites (seeded), holidays and the work policy (filled with defaults) are not.
var dataTables = []string{
	"users", "employees", "payroll_periods", "payroll_entries", "attendance_devices",
	"attendance_punches", "employee_leaves", "navette_entries", "talents", "app_settings",
}

type backupHeader struct {
	Format    string        `json:"format"`
	Version   int           `json:"version"`
	CreatedAt string        `json:"createdAt"`
	Engine    string        `json:"engine"`
	Tables    []backupTable `json:"tables"`
	// Files are the configuration files kept outside the database (signature
	// templates, printer, time-clock network without its keys). Older
	// versions ignore the field; older backups simply have none.
	Files map[string]json.RawMessage `json:"files,omitempty"`
}

// SetConfigFiles installs the provider of the configuration files that every
// backup written by this store (manual, relay, safety copy before a restore)
// carries in its header. The pre-update backup gets them through
// BackupBeforeUpgradeWithConfig.
func (store *Store) SetConfigFiles(provider func() map[string]json.RawMessage) {
	store.configFiles = provider
}

func (store *Store) currentConfigFiles() map[string]json.RawMessage {
	if store.configFiles == nil {
		return nil
	}
	return store.configFiles()
}

// BackupConfigFiles returns the configuration files saved in a backup (none
// for an older backup or a SQLite-era .db).
func BackupConfigFiles(path string) (map[string]json.RawMessage, error) {
	kind, err := backupKind(path)
	if err != nil || kind != "dump" {
		return nil, err
	}
	var files map[string]json.RawMessage
	stop := errors.New("header read")
	err = readDump(path, func(header backupHeader) error {
		files = header.Files
		return stop
	}, func(*backupTable, []any) error { return nil })
	if err != nil && !errors.Is(err, stop) {
		return nil, err
	}
	return files, nil
}

type backupTable struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Rows    int64    `json:"rows"`
}

type backupRow struct {
	Table  string `json:"t"`
	Values []any  `json:"r"`
}

// BackupInfo describes a backup candidate before restoring it.
type BackupInfo struct {
	Employees int    `json:"employees"`
	Periods   int    `json:"periods"`
	LastMonth string `json:"lastMonth"`
	// What tells two backups of one company apart before a restore: when it
	// was written, its accounts, the state of its last month and its navette
	// cells. Empty for a SQLite-era .db.
	CreatedAt       string   `json:"createdAt"`
	Users           []string `json:"users"`
	LastMonthStatus string   `json:"lastMonthStatus"`
	Navette         int      `json:"navette"`
}

// Backup writes a consistent logical dump of every application table to path.
// An existing file is only replaced once the new dump is complete.
func (store *Store) Backup(ctx context.Context, path string) error {
	return store.writeBackupFile(ctx, path, false)
}

func (store *Store) writeBackupFile(ctx context.Context, path string, skipMissing bool) error {
	return store.writeBackupFileChecked(ctx, path, skipMissing, nil)
}

// writeBackupFileChecked writes the dump to a temporary file, flushes it to
// disk, runs check on the complete temporary file (snapshots verify it
// there), then renames it into place and flushes the folder. A crash at any
// point leaves either the previous file or the complete new one, never a
// partial dump under the final name.
func (store *Store) writeBackupFileChecked(ctx context.Context, path string, skipMissing bool, check func(temp string) error) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("chemin de sauvegarde vide")
	}
	temp := path + ".tmp-" + time.Now().Format("150405.000000000")
	defer os.Remove(temp)
	file, err := os.OpenFile(temp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("création de la sauvegarde: %w", err)
	}
	writeErr := store.withPgx(ctx, func(conn *pgx.Conn) error {
		tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		return writeDump(ctx, tx, file, skipMissing, store.currentConfigFiles())
	})
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if closeErr := file.Close(); writeErr == nil {
		writeErr = closeErr
	}
	if writeErr != nil {
		return fmt.Errorf("sauvegarde: %w", writeErr)
	}
	if check != nil {
		if err := check(temp); err != nil {
			return fmt.Errorf("vérification de la sauvegarde: %w", err)
		}
	}
	if err := os.Rename(temp, path); err != nil {
		return fmt.Errorf("remplacement de la sauvegarde: %w", err)
	}
	syncDir(filepath.Dir(path))
	return nil
}

// writeDump writes every application table. skipMissing leaves out tables
// the schema does not have yet (backup of an older schema before upgrade).
func writeDump(ctx context.Context, tx pgx.Tx, out io.Writer, skipMissing bool, files map[string]json.RawMessage) error {
	header := backupHeader{
		Format: BackupFormat, Version: BackupFormatVersion,
		CreatedAt: time.Now().UTC().Format(time.RFC3339), Engine: "PostgreSQL", Files: files,
	}
	// Each table is read ORDER BY its first column: with the default 4 MB
	// work_mem, sorting the payroll entries (snapshots included) spilled to
	// disk and dominated the dump. Same order, sorted in memory.
	if _, err := tx.Exec(ctx, `SET LOCAL work_mem = '64MB'`); err != nil {
		return err
	}
	for _, table := range appTables {
		if skipMissing {
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&exists); err != nil {
				return fmt.Errorf("table %s: %w", table, err)
			}
			if !exists {
				continue
			}
		}
		columns, err := tableColumns(ctx, tx, table)
		if err != nil {
			return err
		}
		names := make([]string, len(columns))
		for i, column := range columns {
			names[i] = column.name
		}
		var rows int64
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM `+pgx.Identifier{table}.Sanitize()).Scan(&rows); err != nil {
			return fmt.Errorf("comptage %s: %w", table, err)
		}
		header.Tables = append(header.Tables, backupTable{Name: table, Columns: names, Rows: rows})
	}
	// Compression runs in its own goroutine, overlapping the reading and JSON
	// encoding of the rows (same byte stream, same file). The compressor emits
	// a few hundred bytes at a time: what reaches the file is buffered too, or
	// each of those would be a write system call.
	sink := bufio.NewWriterSize(out, 256*1024)
	piped, pipeWriter := io.Pipe()
	compressed := make(chan error, 1)
	go func() {
		zipped := gzip.NewWriter(sink)
		_, err := io.CopyBuffer(zipped, piped, make([]byte, 256*1024))
		if err == nil {
			err = zipped.Close()
		}
		if err == nil {
			err = sink.Flush()
		}
		piped.CloseWithError(err) // unblocks the encoder when compression failed
		compressed <- err
	}()
	finished := false
	defer func() {
		if !finished { // an early return: stop the compressor
			pipeWriter.CloseWithError(errors.New("sauvegarde interrompue"))
			<-compressed
		}
	}()
	buffered := bufio.NewWriterSize(pipeWriter, 256*1024)
	encoder := json.NewEncoder(buffered)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(header); err != nil {
		return err
	}
	for _, table := range header.Tables {
		quoted := make([]string, len(table.Columns))
		for i, name := range table.Columns {
			quoted[i] = pgx.Identifier{name}.Sanitize()
		}
		rows, err := tx.Query(ctx, `SELECT `+strings.Join(quoted, ", ")+` FROM `+pgx.Identifier{table.Name}.Sanitize()+` ORDER BY 1`)
		if err != nil {
			return fmt.Errorf("lecture %s: %w", table.Name, err)
		}
		var written int64
		for rows.Next() {
			values, err := rows.Values()
			if err != nil {
				rows.Close()
				return fmt.Errorf("lecture %s: %w", table.Name, err)
			}
			if err := encoder.Encode(backupRow{Table: table.Name, Values: values}); err != nil {
				rows.Close()
				return err
			}
			written++
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return fmt.Errorf("lecture %s: %w", table.Name, err)
		}
		if written != table.Rows {
			return fmt.Errorf("%s: %d lignes lues au lieu de %d", table.Name, written, table.Rows)
		}
	}
	if err := buffered.Flush(); err != nil {
		return err
	}
	finished = true
	_ = pipeWriter.Close()
	return <-compressed
}

// backupKind sniffs a candidate file: an application dump or an old SQLite base.
func backupKind(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("ouverture de la sauvegarde: %w", err)
	}
	defer file.Close()
	magic := make([]byte, 16)
	n, _ := io.ReadFull(file, magic)
	magic = magic[:n]
	switch {
	case bytes.HasPrefix(magic, []byte{0x1f, 0x8b}):
		return "dump", nil
	case bytes.HasPrefix(magic, []byte("SQLite format 3\x00")):
		return "sqlite", nil
	}
	return "", errNotABackup
}

var errNotABackup = errors.New("ce fichier n'est pas une sauvegarde Radex Paie & RH")

// InspectBackup checks a backup (new dump or old SQLite .db) end to end and
// summarises its content.
func InspectBackup(ctx context.Context, path string) (BackupInfo, error) {
	kind, err := backupKind(path)
	if err != nil {
		return BackupInfo{}, err
	}
	if kind == "sqlite" {
		return inspectSQLite(ctx, path)
	}
	info := BackupInfo{Users: []string{}}
	text := func(table *backupTable, values []json.RawMessage, column string) string {
		var value any
		if index := indexOf(table.Columns, column); index >= 0 && index < len(values) {
			_ = json.Unmarshal(values[index], &value) // already syntax-checked with its row
		}
		result, _ := value.(string)
		return result
	}
	err = readDumpRaw(path, func(header backupHeader) error {
		for _, required := range []string{"employees", "payroll_periods"} {
			if header.table(required) == nil {
				return errors.New("sauvegarde Radex Paie & RH incomplète (" + required + " manquant)")
			}
		}
		info.CreatedAt = header.CreatedAt
		return nil
	}, func(table *backupTable, values []json.RawMessage) error {
		switch table.Name {
		case "employees":
			info.Employees++
		case "users":
			if username := text(table, values, "username"); username != "" {
				info.Users = append(info.Users, username)
			}
		case "navette_entries":
			info.Navette++
		case "payroll_periods":
			info.Periods++
			if month := text(table, values, "period"); month > info.LastMonth {
				info.LastMonth, info.LastMonthStatus = month, text(table, values, "status")
			}
		}
		return ctx.Err()
	})
	if err != nil {
		return BackupInfo{}, err
	}
	return info, nil
}

func (header backupHeader) table(name string) *backupTable {
	for i := range header.Tables {
		if header.Tables[i].Name == name {
			return &header.Tables[i]
		}
	}
	return nil
}

func indexOf(values []string, target string) int {
	for i, value := range values {
		if value == target {
			return i
		}
	}
	return -1
}

// readDump validates the header, then streams every row (numbers as
// json.Number) and checks the per-table counts and the gzip checksum.
func readDump(path string, onHeader func(backupHeader) error, onRow func(*backupTable, []any) error) error {
	return scanDump(path, onHeader, func(line []byte) (string, int, func(*backupTable) error, error) {
		decoder := json.NewDecoder(bytes.NewReader(line))
		decoder.UseNumber()
		var row backupRow
		if err := decoder.Decode(&row); err != nil {
			return "", 0, nil, err
		}
		return row.Table, len(row.Values), func(table *backupTable) error { return onRow(table, row.Values) }, nil
	})
}

// rawBackupRow is a dump line whose values stay undecoded (still fully
// syntax-checked by the decoder).
type rawBackupRow struct {
	Table  string            `json:"t"`
	Values []json.RawMessage `json:"r"`
}

// readDumpRaw is readDump without decoding every value: the verification
// pass (InspectBackup) only counts rows, and building a Go value for each
// field of a whole dump made it as slow as writing the dump.
func readDumpRaw(path string, onHeader func(backupHeader) error, onRow func(*backupTable, []json.RawMessage) error) error {
	return scanDump(path, onHeader, func(line []byte) (string, int, func(*backupTable) error, error) {
		// A decoder, as readDump: the same lines are accepted or refused.
		var row rawBackupRow
		if err := json.NewDecoder(bytes.NewReader(line)).Decode(&row); err != nil {
			return "", 0, nil, err
		}
		return row.Table, len(row.Values), func(table *backupTable) error { return onRow(table, row.Values) }, nil
	})
}

// scanDump validates the header, then decodes every row line with decode and
// checks the grouping, column counts, per-table counts and gzip checksum.
func scanDump(path string, onHeader func(backupHeader) error,
	decode func(line []byte) (table string, values int, deliver func(*backupTable) error, err error)) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("ouverture de la sauvegarde: %w", err)
	}
	defer file.Close()
	// gzip reads its input 4 KB at a time unless given a larger buffer.
	zipped, err := gzip.NewReader(bufio.NewReaderSize(file, 256*1024))
	if err != nil {
		return errNotABackup
	}
	defer zipped.Close()
	// Decompression runs in its own goroutine, overlapping the decoding of the
	// lines. A gzip error (checksum included) reaches the reader below exactly
	// as when it read the gzip stream itself.
	piped, pipeWriter := io.Pipe()
	decompressed := make(chan struct{})
	go func() {
		defer close(decompressed)
		_, err := io.CopyBuffer(pipeWriter, zipped, make([]byte, 256*1024))
		pipeWriter.CloseWithError(err) // nil: io.EOF for the reader
	}()
	defer func() {
		piped.Close() // an early return: stop the decompressor before the file closes
		<-decompressed
	}()
	reader := bufio.NewReaderSize(piped, 256*1024)
	line, err := reader.ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return errors.New("la sauvegarde est corrompue (en-tête illisible)")
	}
	var header backupHeader
	if json.Unmarshal(line, &header) != nil || header.Format != BackupFormat {
		return errNotABackup
	}
	if header.Version < 1 || header.Version > BackupFormatVersion {
		return fmt.Errorf("format de sauvegarde %d non pris en charge par cette version", header.Version)
	}
	if err := onHeader(header); err != nil {
		return err
	}
	seen := make(map[string]int64, len(header.Tables))
	order := 0
	for {
		line, err := reader.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			rowTable, values, deliver, decodeErr := decode(line)
			if decodeErr != nil {
				return errors.New("la sauvegarde est corrompue (ligne illisible)")
			}
			// Rows come grouped, in header order.
			for order < len(header.Tables) && header.Tables[order].Name != rowTable {
				order++
			}
			if order == len(header.Tables) {
				return errors.New("la sauvegarde est corrompue (table inattendue " + rowTable + ")")
			}
			table := &header.Tables[order]
			if values != len(table.Columns) {
				return errors.New("la sauvegarde est corrompue (colonnes de " + rowTable + ")")
			}
			seen[rowTable]++
			if err := deliver(table); err != nil {
				return err
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return errors.New("la sauvegarde est corrompue (contrôle d'intégrité)")
		}
	}
	for _, table := range header.Tables {
		if seen[table.Name] != table.Rows {
			return fmt.Errorf("sauvegarde incomplète: %s contient %d ligne(s) au lieu de %d", table.Name, seen[table.Name], table.Rows)
		}
	}
	return nil
}

func (store *Store) restore(ctx context.Context, path string, detached bool) (string, error) {
	kind, err := backupKind(path)
	if err != nil {
		return "", err
	}
	if _, err := InspectBackup(ctx, path); err != nil {
		return "", err
	}
	safety := filepath.Join(filepath.Dir(path), "RadexPaieRH-avant-restauration-"+time.Now().Format("20060102-150405")+BackupExtension)
	if sameFile(safety, path) {
		safety = strings.TrimSuffix(safety, BackupExtension) + "-2" + BackupExtension
	}
	if err := store.Backup(ctx, safety); err != nil {
		return "", fmt.Errorf("copie de sécurité: %w", err)
	}
	if err := store.restoreChecked(ctx, path, kind, detached); err != nil {
		return safety, err
	}
	return safety, nil
}

// RestoreDetached restores a backup like Restore, for a poste outside any
// sync group: the sync position the backup carries (cursor of the poste that
// wrote it) and the record clocks are dropped in the same transaction. A
// later join then starts from the restored data (« Migrer mes données »)
// instead of refusing « événements déjà appliqués » or replaying the chain
// from another poste's cursor over it.
func (store *Store) RestoreDetached(ctx context.Context, path string) (string, error) {
	return store.restore(ctx, path, true)
}

// Restore replaces every table by the content of a backup (new dump or old
// SQLite .db). A safety backup of the current data is written first, next to
// the chosen file; the replacement itself is a single transaction. The
// backup's relay cursor is kept (group backup restored on a member) and the
// record clocks (relay_entity_clock, not in the backup) are emptied: they
// describe the data before the rewind, and a change replayed from the
// restored cursor must apply again instead of being dropped as stale.
func (store *Store) Restore(ctx context.Context, path string) (string, error) {
	return store.restore(ctx, path, false)
}

// RestoreSnapshot replaces every table by a snapshot the caller has already
// verified, after having taken its own safety snapshot (no copy is written
// next to the file). The replacement is a single transaction.
func (store *Store) RestoreSnapshot(ctx context.Context, path string) error {
	kind, err := backupKind(path)
	if err != nil {
		return err
	}
	return store.restoreChecked(ctx, path, kind, false)
}

// BackupRelayRooms lists the sync rooms whose cursor a backup or snapshot
// carries (none for a base that never synced or a SQLite-era .db).
func BackupRelayRooms(path string) ([]string, error) {
	kind, err := backupKind(path)
	if err != nil || kind == "sqlite" {
		return nil, err
	}
	rooms := []string{}
	err = readDumpRaw(path, func(backupHeader) error { return nil }, func(table *backupTable, values []json.RawMessage) error {
		if table.Name != "relay_cursor" {
			return nil
		}
		var room string
		if index := indexOf(table.Columns, "room_id"); index >= 0 && index < len(values) {
			_ = json.Unmarshal(values[index], &room)
		}
		if room != "" {
			rooms = append(rooms, room)
		}
		return nil
	})
	return rooms, err
}

// RestoreSnapshotDetached is RestoreSnapshot for a poste outside any sync
// group: the snapshot's relay cursor is dropped too (see RestoreDetached).
func (store *Store) RestoreSnapshotDetached(ctx context.Context, path string) error {
	kind, err := backupKind(path)
	if err != nil {
		return err
	}
	return store.restoreChecked(ctx, path, kind, true)
}

// restoreChecked reloads every table from path in one transaction. The
// record clocks are always emptied (they describe the replaced data); a
// detached restore also drops the relay cursor.
func (store *Store) restoreChecked(ctx context.Context, path, kind string, detached bool) error {
	err := store.replaceAll(ctx, false, func(tx pgx.Tx) (map[string]int64, error) {
		load := loadDump
		if kind == "sqlite" {
			load = loadSQLite
		}
		counts, err := load(ctx, tx, path)
		if err != nil {
			return counts, err
		}
		statements := []string{`DELETE FROM relay_entity_clock`}
		if detached {
			statements = append(statements, `DELETE FROM relay_cursor`)
		}
		for _, statement := range statements {
			if _, err := tx.Exec(ctx, statement); err != nil {
				return nil, fmt.Errorf("état de synchronisation de la sauvegarde: %w", err)
			}
		}
		return counts, nil
	})
	if err != nil {
		return fmt.Errorf("restauration: %w", err)
	}
	return nil
}

// ResetToZero empties every table in one transaction and keeps only the
// default site: the base is back to a fresh install (first-run wizard).
func (store *Store) ResetToZero(ctx context.Context) error {
	err := store.replaceAll(ctx, false, func(tx pgx.Tx) (map[string]int64, error) {
		_, err := tx.Exec(ctx, reseedSageDefaults)
		return nil, err
	})
	if err != nil {
		return fmt.Errorf("remise à zéro: %w", err)
	}
	return nil
}

// ErrNotEmpty means an import was refused because the database already holds data.
var ErrNotEmpty = errors.New("la base PostgreSQL contient déjà des données")

// replaceAll empties every table and reloads them with load, in one transaction.
func (store *Store) replaceAll(ctx context.Context, onlyIfEmpty bool, load func(pgx.Tx) (map[string]int64, error)) error {
	return store.withPgx(ctx, func(conn *pgx.Conn) error {
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, schemaLockKey); err != nil {
			return err
		}
		if onlyIfEmpty {
			hasData, err := hasData(ctx, tx)
			if err != nil {
				return err
			}
			if hasData {
				return ErrNotEmpty
			}
		}
		quoted := make([]string, len(appTables))
		for i, table := range appTables {
			quoted[i] = pgx.Identifier{table}.Sanitize()
		}
		if _, err := tx.Exec(ctx, `TRUNCATE `+strings.Join(quoted, ", ")+` RESTART IDENTITY CASCADE`); err != nil {
			return fmt.Errorf("vidage des tables: %w", err)
		}
		if _, err := load(tx); err != nil {
			return err
		}
		// The default site exists in every base (older backups may predate sites).
		if _, err := tx.Exec(ctx, `INSERT INTO sites (id, name, address, is_local, use_wireguard, enabled)
			VALUES ('SITE-01', 'Siège principal', '', 1, 1, 1) ON CONFLICT (id) DO NOTHING`); err != nil {
			return fmt.Errorf("site par défaut: %w", err)
		}
		if err := resetSequences(ctx, tx); err != nil {
			return err
		}
		return tx.Commit(ctx)
	})
}

// HasData reports whether the database already holds payroll data (users,
// employees, months, attendance, settings…); a fresh schema does not.
func (store *Store) HasData(ctx context.Context) (bool, error) {
	var result bool
	err := store.withPgx(ctx, func(conn *pgx.Conn) error {
		var err error
		result, err = hasData(ctx, conn)
		return err
	})
	return result, err
}

type pgQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func hasData(ctx context.Context, q pgQuerier) (bool, error) {
	for _, table := range dataTables {
		var exists bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+pgx.Identifier{table}.Sanitize()+`)`).Scan(&exists); err != nil {
			return false, err
		}
		if exists {
			return true, nil
		}
	}
	return false, nil
}

type pgColumn struct {
	name, dataType string
}

func tableColumns(ctx context.Context, q pgQuerier, table string) ([]pgColumn, error) {
	rows, err := q.Query(ctx, `SELECT column_name, data_type FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = $1 ORDER BY ordinal_position`, table)
	if err != nil {
		return nil, fmt.Errorf("colonnes de %s: %w", table, err)
	}
	defer rows.Close()
	var columns []pgColumn
	for rows.Next() {
		var column pgColumn
		if err := rows.Scan(&column.name, &column.dataType); err != nil {
			return nil, err
		}
		columns = append(columns, column)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(columns) == 0 {
		return nil, fmt.Errorf("table %s absente du schéma", table)
	}
	return columns, nil
}

// resetSequences moves every identity sequence past the highest stored id.
func resetSequences(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `SELECT table_name, column_name FROM information_schema.columns
		WHERE table_schema = current_schema() AND is_identity = 'YES'`)
	if err != nil {
		return err
	}
	type identity struct{ table, column string }
	var identities []identity
	for rows.Next() {
		var item identity
		if err := rows.Scan(&item.table, &item.column); err != nil {
			rows.Close()
			return err
		}
		identities = append(identities, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, item := range identities {
		table, column := pgx.Identifier{item.table}.Sanitize(), pgx.Identifier{item.column}.Sanitize()
		if _, err := tx.Exec(ctx, `SELECT setval(pg_get_serial_sequence($1, $2),
			COALESCE((SELECT MAX(`+column+`) FROM `+table+`), 0) + 1, false)`, table, item.column); err != nil {
			return fmt.Errorf("séquence %s: %w", item.table, err)
		}
	}
	return nil
}

// copyTable bulk-loads rows into table; next returns nil when done. Values are
// converted to the column types, so dumps and SQLite files load the same way.
func copyTable(ctx context.Context, tx pgx.Tx, table string, sourceColumns []string, next func() ([]any, error)) (int64, error) {
	columns, err := tableColumns(ctx, tx, table)
	if err != nil {
		return 0, err
	}
	types := make(map[string]string, len(columns))
	for _, column := range columns {
		types[column.name] = column.dataType
	}
	// Columns unknown to this schema are dropped; missing ones take their default.
	var keep []int
	var names []string
	for i, name := range sourceColumns {
		if _, ok := types[name]; ok {
			keep = append(keep, i)
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		for {
			row, err := next()
			if err != nil || row == nil {
				return 0, err
			}
		}
	}
	count, err := tx.CopyFrom(ctx, pgx.Identifier{table}, names, pgx.CopyFromFunc(func() ([]any, error) {
		values, err := next()
		if err != nil || values == nil {
			return nil, err
		}
		row := make([]any, len(keep))
		for j, i := range keep {
			if row[j], err = coerce(values[i], types[names[j]]); err != nil {
				return nil, fmt.Errorf("%s.%s: %w", table, names[j], err)
			}
		}
		return row, nil
	}))
	if err != nil {
		return count, fmt.Errorf("chargement %s: %w", table, err)
	}
	return count, nil
}

// coerce converts a dumped or SQLite value to the Go type matching a column.
func coerce(value any, dataType string) (any, error) {
	if value == nil {
		return nil, nil
	}
	if dataType == "bytea" {
		switch v := value.(type) {
		case []byte:
			return v, nil
		case string:
			// A dump holds bytea as base64 (encoding/json of []byte).
			raw, err := base64.StdEncoding.DecodeString(v)
			if err != nil {
				return nil, fmt.Errorf("binaire base64 attendu: %w", err)
			}
			return raw, nil
		}
		return nil, fmt.Errorf("valeur %T inattendue pour bytea", value)
	}
	if raw, ok := value.([]byte); ok {
		value = string(raw)
	}
	switch dataType {
	case "bigint", "integer", "smallint":
		switch v := value.(type) {
		case int64:
			return v, nil
		case int:
			return int64(v), nil
		case float64:
			if v != math.Trunc(v) {
				return nil, fmt.Errorf("entier attendu: %v", v)
			}
			return int64(v), nil
		case bool:
			if v {
				return int64(1), nil
			}
			return int64(0), nil
		case json.Number:
			return parseInteger(string(v))
		case string:
			return parseInteger(strings.TrimSpace(v))
		}
	case "double precision", "real", "numeric":
		switch v := value.(type) {
		case float64:
			return v, nil
		case int64:
			return float64(v), nil
		case int:
			return float64(v), nil
		case json.Number:
			return strconv.ParseFloat(string(v), 64)
		case string:
			return strconv.ParseFloat(strings.TrimSpace(v), 64)
		}
	default:
		switch v := value.(type) {
		case string:
			return v, nil
		case json.Number:
			return string(v), nil
		case int64:
			return strconv.FormatInt(v, 10), nil
		case int:
			return strconv.Itoa(v), nil
		case float64:
			return strconv.FormatFloat(v, 'f', -1, 64), nil
		case bool:
			return strconv.FormatBool(v), nil
		case time.Time:
			return v.UTC().Format("2006-01-02 15:04:05"), nil
		}
	}
	return nil, fmt.Errorf("valeur %T inattendue pour %s", value, dataType)
}

func parseInteger(text string) (any, error) {
	if number, err := strconv.ParseInt(text, 10, 64); err == nil {
		return number, nil
	}
	number, err := strconv.ParseFloat(text, 64)
	if err != nil || number != math.Trunc(number) {
		return nil, fmt.Errorf("entier attendu: %q", text)
	}
	return int64(number), nil
}

// loadDump reloads a dump file table by table (the tables are already empty).
// One goroutine streams the rows; each table's run of rows feeds one COPY.
func loadDump(ctx context.Context, tx pgx.Tx, path string) (map[string]int64, error) {
	var header backupHeader
	if err := readDump(path, func(h backupHeader) error { header = h; return errStopDump }, nil); !errors.Is(err, errStopDump) {
		return nil, err
	}
	type item struct {
		table  string
		values []any
	}
	readCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	items := make(chan item, 256)
	readErr := make(chan error, 1)
	go func() {
		defer close(items)
		readErr <- readDump(path, func(backupHeader) error { return nil }, func(table *backupTable, values []any) error {
			select {
			case items <- item{table.Name, values}:
				return nil
			case <-readCtx.Done():
				return readCtx.Err()
			}
		})
	}()
	var pending *item
	nextFor := func(table string) func() ([]any, error) {
		return func() ([]any, error) {
			var current item
			if pending != nil {
				current, pending = *pending, nil
			} else {
				var ok bool
				if current, ok = <-items; !ok {
					return nil, nil
				}
			}
			if current.table != table {
				pending = &current
				return nil, nil
			}
			return current.values, nil
		}
	}
	known := make(map[string]bool, len(appTables))
	for _, table := range appTables {
		known[table] = true
	}
	counts := make(map[string]int64, len(header.Tables))
	var loadErr error
	for _, table := range header.Tables {
		next := nextFor(table.Name)
		if !known[table.Name] {
			for {
				values, _ := next()
				if values == nil {
					break
				}
			}
			continue
		}
		count, err := copyTable(ctx, tx, table.Name, table.Columns, next)
		if err != nil {
			loadErr = err
			break
		}
		counts[table.Name] = count
	}
	cancel()
	for range items {
	}
	if err := <-readErr; loadErr == nil && err != nil {
		loadErr = err
	}
	return counts, loadErr
}

var errStopDump = errors.New("stop")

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
