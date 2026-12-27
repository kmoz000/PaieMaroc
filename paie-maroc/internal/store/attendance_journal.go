package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/attendance"
)

const maxAttendancePageSize = 200

func (store *Store) ListAttendancePunches(ctx context.Context, filter attendance.PunchFilter) (attendance.PunchPage, error) {
	where, args, err := attendanceWhere(filter)
	if err != nil {
		return attendance.PunchPage{}, err
	}
	limit := filter.Limit
	if limit <= 0 || limit > maxAttendancePageSize {
		limit = 50
	}
	query := `SELECT p.id, COALESCE(p.employee_id, ''),
		COALESCE(e.first_name || ' ' || e.last_name, ''), COALESCE(p.device_id, 0),
		COALESCE(d.name, ''), p.device_user_id, p.occurred_at, p.direction,
		p.verification, p.source, p.note, p.edited, p.updated_at,
		p.voided_at, COALESCE(del.changed_by, ''), COALESCE(del.reason, '')
		FROM attendance_punches p
		LEFT JOIN employees e ON e.id = p.employee_id
		LEFT JOIN attendance_devices d ON d.id = p.device_id
		LEFT JOIN LATERAL (SELECT COALESCE(u.display_name, c.changed_by_label) AS changed_by, c.reason
			FROM attendance_punch_changes c LEFT JOIN users u ON u.id = c.changed_by
			WHERE c.punch_id = p.id AND c.action = 'delete' ORDER BY c.id DESC LIMIT 1) del ON p.voided_at <> ''` + where +
		` ORDER BY p.id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := store.q().QueryContext(ctx, query, args...)
	if err != nil {
		return attendance.PunchPage{}, fmt.Errorf("lecture du journal de pointage: %w", err)
	}
	defer rows.Close()
	items := make([]attendance.Punch, 0, limit)
	for rows.Next() {
		var punch attendance.Punch
		var edited int
		if err := rows.Scan(&punch.ID, &punch.EmployeeID, &punch.EmployeeName, &punch.DeviceID,
			&punch.DeviceName, &punch.DeviceUserID, &punch.OccurredAt, &punch.Direction,
			&punch.Verification, &punch.Source, &punch.Note, &edited, &punch.UpdatedAt,
			&punch.DeletedAt, &punch.DeletedBy, &punch.DeleteReason); err != nil {
			return attendance.PunchPage{}, fmt.Errorf("décodage du pointage: %w", err)
		}
		punch.Edited, punch.Deleted = edited == 1, punch.DeletedAt != ""
		punch.Unlinked = punch.EmployeeID == ""
		items = append(items, punch)
	}
	if err := rows.Err(); err != nil {
		return attendance.PunchPage{}, err
	}
	if err := rows.Close(); err != nil {
		return attendance.PunchPage{}, err
	}
	page := attendance.PunchPage{Items: items, Total: -1}
	if len(items) > limit {
		page.NextCursor = items[limit-1].ID
		page.Items = items[:limit]
	}
	if filter.Cursor == 0 {
		countWhere, countArgs, err := attendanceWhere(attendance.PunchFilter{
			From: filter.From, To: filter.To, EmployeeID: filter.EmployeeID,
			DeviceID: filter.DeviceID, Query: filter.Query, ShowDeleted: filter.ShowDeleted,
		})
		if err != nil {
			return attendance.PunchPage{}, err
		}
		countQuery := `SELECT COUNT(*), COALESCE(SUM(CASE WHEN p.employee_id IS NULL THEN 1 ELSE 0 END), 0)
			FROM attendance_punches p LEFT JOIN employees e ON e.id = p.employee_id` + countWhere
		if err := store.q().QueryRowContext(ctx, countQuery, countArgs...).Scan(&page.Total, &page.Unlinked); err != nil {
			return attendance.PunchPage{}, fmt.Errorf("comptage du journal: %w", err)
		}
	}
	return page, nil
}

// WalkAttendancePunches streams the matching journal in chronological order;
// export memory usage therefore stays independent of the record count.
func (store *Store) WalkAttendancePunches(ctx context.Context, filter attendance.PunchFilter, yield func(attendance.Punch) error) error {
	filter.Cursor, filter.ShowDeleted = 0, false
	where, args, err := attendanceWhere(filter)
	if err != nil {
		return err
	}
	query := `SELECT p.id, COALESCE(p.employee_id, ''),
		COALESCE(e.first_name || ' ' || e.last_name, ''), COALESCE(p.device_id, 0),
		COALESCE(d.name, ''), p.device_user_id, p.occurred_at, p.direction,
		p.verification, p.source, p.note, p.edited, p.updated_at
		FROM attendance_punches p
		LEFT JOIN employees e ON e.id = p.employee_id
		LEFT JOIN attendance_devices d ON d.id = p.device_id` + where +
		` ORDER BY p.occurred_at, p.id`
	rows, err := store.q().QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("export du journal: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var punch attendance.Punch
		var edited int
		if err := rows.Scan(&punch.ID, &punch.EmployeeID, &punch.EmployeeName, &punch.DeviceID,
			&punch.DeviceName, &punch.DeviceUserID, &punch.OccurredAt, &punch.Direction,
			&punch.Verification, &punch.Source, &punch.Note, &edited, &punch.UpdatedAt); err != nil {
			return err
		}
		punch.Edited, punch.Unlinked = edited == 1, punch.EmployeeID == ""
		if err := yield(punch); err != nil {
			return err
		}
	}
	return rows.Err()
}

func attendanceWhere(filter attendance.PunchFilter) (string, []any, error) {
	// A deleted punch (voided_at set) stays stored with its history but is
	// out of the journal (unless ShowDeleted), its exports and summaries.
	// A clock punch held for a closed month (held_month) is out of it too
	// until the month is reopened.
	clauses := []string{" WHERE p.voided_at = '' AND p.held_month = ''"}
	if filter.ShowDeleted {
		clauses = []string{" WHERE p.held_month = ''"}
	}
	args := []any{}
	if filter.From != "" {
		if _, err := time.Parse("2006-01-02", filter.From); err != nil {
			return "", nil, errors.New("from: date de début invalide")
		}
		clauses = append(clauses, " AND p.occurred_at >= ?")
		args = append(args, filter.From+"T00:00:00")
	}
	if filter.To != "" {
		to, err := time.Parse("2006-01-02", filter.To)
		if err != nil {
			return "", nil, errors.New("to: date de fin invalide")
		}
		clauses = append(clauses, " AND p.occurred_at < ?")
		args = append(args, to.AddDate(0, 0, 1).Format("2006-01-02")+"T00:00:00")
	}
	if employeeID := strings.TrimSpace(filter.EmployeeID); employeeID != "" {
		clauses = append(clauses, " AND p.employee_id = ?")
		args = append(args, employeeID)
	}
	if filter.DeviceID > 0 {
		clauses = append(clauses, " AND p.device_id = ?")
		args = append(args, filter.DeviceID)
	}
	if query := strings.ToUpper(strings.TrimSpace(filter.Query)); query != "" {
		clauses = append(clauses, " AND (UPPER(COALESCE(p.employee_id, '')) LIKE ? ESCAPE '' OR UPPER(COALESCE(e.first_name || ' ' || e.last_name, '')) LIKE ? ESCAPE '' OR p.device_user_id ILIKE ? ESCAPE '')")
		needle := query + "%"
		args = append(args, needle, needle, needle)
	}
	if filter.Cursor > 0 {
		clauses = append(clauses, " AND p.id < ?")
		args = append(args, filter.Cursor)
	}
	return strings.Join(clauses, ""), args, nil
}

func (store *Store) SaveAttendancePunch(ctx context.Context, actorID int64, input attendance.PunchInput) (attendance.Punch, error) {
	validated, err := attendance.ValidatePunch(input)
	if err != nil {
		return attendance.Punch{}, err
	}
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return attendance.Punch{}, err
	}
	defer tx.Rollback()

	beforeJSON := "{}"
	action := "create"
	if validated.ID == 0 {
		if err := refusePunchInClosedMonth(ctx, tx, validated.OccurredAt); err != nil {
			return attendance.Punch{}, err
		}
		err := tx.QueryRowContext(ctx, `INSERT INTO attendance_punches
			(device_id, employee_id, occurred_at, direction, verification, source, note)
			VALUES (NULLIF(?, 0), ?, ?, ?, ?, 'manual', ?) RETURNING id`, validated.DeviceID,
			validated.EmployeeID, validated.OccurredAt, validated.Direction, validated.Verification, validated.Note).Scan(&validated.ID)
		if err != nil {
			return attendance.Punch{}, fmt.Errorf("ajout du pointage: %w", err)
		}
	} else {
		action = "edit"
		before, err := attendancePunchByID(ctx, tx, validated.ID)
		if err != nil {
			return attendance.Punch{}, err
		}
		if err := refusePunchInClosedMonth(ctx, tx, before.OccurredAt, validated.OccurredAt); err != nil {
			return attendance.Punch{}, err
		}
		beforeBytes, _ := json.Marshal(before)
		beforeJSON = string(beforeBytes)
		result, err := tx.ExecContext(ctx, `UPDATE attendance_punches SET employee_id = ?,
			device_id = NULLIF(?, 0), occurred_at = ?, direction = ?, verification = ?, note = ?,
			edited = 1, updated_at = paie_now() WHERE id = ? AND voided_at = ''`, validated.EmployeeID,
			validated.DeviceID, validated.OccurredAt, validated.Direction, validated.Verification,
			validated.Note, validated.ID)
		if err != nil {
			return attendance.Punch{}, fmt.Errorf("correction du pointage: %w", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return attendance.Punch{}, errors.New("pointage introuvable")
		}
	}
	afterBytes, _ := json.Marshal(validated)
	reason := validated.Reason
	if action == "create" && reason == "" {
		reason = "Ajout manuel"
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO attendance_punch_changes
		(punch_id, action, reason, changed_by, before_json, after_json) VALUES (?, ?, ?, ?, ?, ?)`,
		validated.ID, action, reason, actorID, beforeJSON, string(afterBytes)); err != nil {
		return attendance.Punch{}, fmt.Errorf("journalisation de la correction: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return attendance.Punch{}, err
	}
	return store.AttendancePunchByID(ctx, validated.ID)
}

// punchVoidSchemaStatements: a deleted punch is kept (voided_at set, out of
// every read) so its history stays and a device re-read never brings it
// back; the history gains the « delete » action.
var punchVoidSchemaStatements = []string{
	`ALTER TABLE attendance_punches ADD COLUMN IF NOT EXISTS voided_at TEXT NOT NULL DEFAULT ''`,
	// A clock punch read for a closed month is stored but held (its YYYY-MM)
	// until the month is reopened: never lost, counted once.
	`ALTER TABLE attendance_punches ADD COLUMN IF NOT EXISTS held_month TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE attendance_punch_changes DROP CONSTRAINT IF EXISTS attendance_punch_changes_action_check`,
	`ALTER TABLE attendance_punch_changes ADD CONSTRAINT attendance_punch_changes_action_check CHECK(action IN ('create', 'edit', 'delete'))`,
}

// ErrPunchMonthClosed refuses adding, correcting or deleting a punch of a closed
// month (its payslips are frozen): the month must be reopened first.
var ErrPunchMonthClosed = errors.New("mois clôturé : rouvrez le mois d'abord pour ajouter, corriger ou supprimer ce pointage")

// refusePunchInClosedMonth refuses when one of the punch times falls in a
// closed month (the month is the YYYY-MM of the stored time, as written).
func refusePunchInClosedMonth(ctx context.Context, query rowQuerier, times ...string) error {
	for _, at := range times {
		if len(at) < 7 {
			continue
		}
		var closed bool
		if err := query.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM payroll_periods WHERE period = ? AND status = 'closed')`,
			at[:7]).Scan(&closed); err != nil {
			return fmt.Errorf("contrôle du mois clôturé: %w", err)
		}
		if closed {
			return fmt.Errorf("%w (%s)", ErrPunchMonthClosed, at[:7])
		}
	}
	return nil
}

// heldMonthOf returns the month of occurredAt when it is closed ("" when
// open); closed caches the answer per month for one batch.
func heldMonthOf(ctx context.Context, query rowQuerier, closed map[string]bool, occurredAt string) (string, error) {
	if len(occurredAt) < 7 {
		return "", nil
	}
	month := occurredAt[:7]
	shut, known := closed[month]
	if !known {
		if err := query.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM payroll_periods WHERE period = ? AND status = 'closed')`,
			month).Scan(&shut); err != nil {
			return "", fmt.Errorf("contrôle du mois clôturé: %w", err)
		}
		closed[month] = shut
	}
	if shut {
		return month, nil
	}
	return "", nil
}

// releaseHeldPunches lets the clock punches held for a month take effect
// (the month was reopened). Writes: attendance_punches (held_month).
func releaseHeldPunches(ctx context.Context, tx *Tx, month string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE attendance_punches SET held_month = '', updated_at = paie_now() WHERE held_month = ?`, month); err != nil {
		return fmt.Errorf("pointages en attente du mois: %w", err)
	}
	return nil
}

// DeleteAttendancePunch removes a punch (manual or read from a time clock)
// from the journal: the row is kept as deleted (voided_at), so a device
// re-read or a later batch never brings it back, and the deletion is
// recorded with its reason in the immutable history. Refused in a closed
// month. Writes: attendance_punches (voided_at),
// attendance_punch_changes (one « delete » row).
func (store *Store) DeleteAttendancePunch(ctx context.Context, actorID int64, id int64, reason string) error {
	reason, err := attendance.ValidateDeleteReason(reason)
	if err != nil {
		return err
	}
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	before, err := attendancePunchByID(ctx, tx, id)
	if err != nil {
		return err
	}
	if err := refusePunchInClosedMonth(ctx, tx, before.OccurredAt); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE attendance_punches SET voided_at = paie_now(), updated_at = paie_now()
		WHERE id = ? AND voided_at = ''`, id)
	if err != nil {
		return fmt.Errorf("suppression du pointage: %w", err)
	}
	if changed, _ := result.RowsAffected(); changed != 1 {
		return errors.New("pointage introuvable")
	}
	beforeBytes, _ := json.Marshal(before)
	if _, err := tx.ExecContext(ctx, `INSERT INTO attendance_punch_changes
		(punch_id, action, reason, changed_by, before_json, after_json) VALUES (?, 'delete', ?, ?, ?, '{}')`,
		id, reason, actorID, string(beforeBytes)); err != nil {
		return fmt.Errorf("journalisation de la suppression: %w", err)
	}
	return tx.Commit()
}

func (store *Store) AttendancePunchByID(ctx context.Context, id int64) (attendance.Punch, error) {
	return attendancePunchByID(ctx, store.q(), id)
}

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func attendancePunchByID(ctx context.Context, query rowQuerier, id int64) (attendance.Punch, error) {
	var punch attendance.Punch
	var edited int
	err := query.QueryRowContext(ctx, `SELECT p.id, COALESCE(p.employee_id, ''),
		COALESCE(e.first_name || ' ' || e.last_name, ''), COALESCE(p.device_id, 0),
		COALESCE(d.name, ''), p.device_user_id, p.occurred_at, p.direction,
		p.verification, p.source, p.note, p.edited, p.updated_at
		FROM attendance_punches p LEFT JOIN employees e ON e.id = p.employee_id
		LEFT JOIN attendance_devices d ON d.id = p.device_id WHERE p.id = ? AND p.voided_at = '' AND p.held_month = ''`, id).Scan(
		&punch.ID, &punch.EmployeeID, &punch.EmployeeName, &punch.DeviceID, &punch.DeviceName,
		&punch.DeviceUserID, &punch.OccurredAt, &punch.Direction, &punch.Verification,
		&punch.Source, &punch.Note, &edited, &punch.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return attendance.Punch{}, errors.New("pointage introuvable")
	}
	if err != nil {
		return attendance.Punch{}, err
	}
	punch.Edited, punch.Unlinked = edited == 1, punch.EmployeeID == ""
	return punch, nil
}

func (store *Store) ListAttendancePunchChanges(ctx context.Context, punchID int64) ([]attendance.PunchChange, error) {
	rows, err := store.q().QueryContext(ctx, `SELECT c.id, c.punch_id, c.action, c.reason,
		COALESCE(u.display_name, c.changed_by_label), c.before_json, c.after_json, c.changed_at
		FROM attendance_punch_changes c LEFT JOIN users u ON u.id = c.changed_by
		WHERE c.punch_id = ? ORDER BY c.id DESC`, punchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	changes := []attendance.PunchChange{}
	for rows.Next() {
		var change attendance.PunchChange
		if err := rows.Scan(&change.ID, &change.PunchID, &change.Action, &change.Reason,
			&change.ChangedBy, &change.BeforeJSON, &change.AfterJSON, &change.ChangedAt); err != nil {
			return nil, err
		}
		changes = append(changes, change)
	}
	return changes, rows.Err()
}

func (store *Store) LastAttendanceSync(ctx context.Context, deviceID int64) (time.Time, error) {
	var value sql.NullString
	if err := store.q().QueryRowContext(ctx, `SELECT last_synced_at FROM attendance_sync_state WHERE device_id = ?`, deviceID).Scan(&value); errors.Is(err, sql.ErrNoRows) {
		return time.Date(2000, 1, 1, 0, 0, 0, 0, time.Local), nil
	} else if err != nil {
		return time.Time{}, err
	}
	parsed, err := time.Parse(time.RFC3339, value.String)
	if err != nil {
		return time.Date(2000, 1, 1, 0, 0, 0, 0, time.Local), nil
	}
	return parsed, nil
}

// AttendanceImportSession caches employee links once while committing each
// bounded device batch independently. A failed transfer can therefore resume
// safely without retaining the complete device journal in memory.
type AttendanceImportSession struct {
	store    *Store
	deviceID int64
	serial   string
	links    map[string]string
	imported []string // sync ids of the punches inserted since the last TakeImported
}

// TakeImported returns (and forgets) the group-wide ids of the punches
// inserted by ImportBatch since the previous call.
func (session *AttendanceImportSession) TakeImported() []string {
	ids := session.imported
	session.imported = nil
	return ids
}

func (store *Store) BeginAttendanceImport(ctx context.Context, deviceID int64) (*AttendanceImportSession, error) {
	links := make(map[string]string)
	rows, err := store.q().QueryContext(ctx, `SELECT device_user_id, employee_id FROM attendance_employee_links WHERE device_id = ?`, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var userID, employeeID string
		if err := rows.Scan(&userID, &employeeID); err != nil {
			return nil, err
		}
		links[userID] = employeeID
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var serial string
	if err := store.q().QueryRowContext(ctx, `SELECT serial_number FROM attendance_devices WHERE id = ?`, deviceID).Scan(&serial); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	return &AttendanceImportSession{store: store, deviceID: deviceID, serial: strings.TrimSpace(serial), links: links}, nil
}

func (session *AttendanceImportSession) ImportBatch(ctx context.Context, raw []attendance.RawPunch) (attendance.SyncResult, error) {
	result := attendance.SyncResult{DeviceID: session.deviceID, Read: int64(len(raw))}
	if len(raw) == 0 {
		return result, nil
	}
	tx, err := session.store.q().BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	// The group-wide id is derived from the device serial when known, so twin
	// instances reading the same device agree; otherwise it is random.
	statement, err := tx.PrepareContext(ctx, `INSERT INTO attendance_punches
		(sync_id, device_id, employee_id, device_user_id, external_id, occurred_at, direction, verification, source, held_month)
		VALUES (COALESCE(NULLIF(?, ''), gen_random_uuid()::text), ?, NULLIF(?, ''), ?, ?, ?, ?, ?, 'device', ?)
		ON CONFLICT DO NOTHING RETURNING sync_id`)
	if err != nil {
		return result, err
	}
	defer statement.Close()
	var pending []string
	closed := map[string]bool{}
	for _, punch := range raw {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		employeeID := session.links[punch.DeviceUserID]
		occurredAt := punch.OccurredAt.Format(time.RFC3339)
		syncID := ""
		if session.serial != "" {
			syncID = DevicePunchSyncID(session.serial, punch.DeviceUserID, punch.ExternalID, occurredAt)
		}
		held, err := heldMonthOf(ctx, tx, closed, occurredAt)
		if err != nil {
			return result, err
		}
		var inserted string
		err = statement.QueryRowContext(ctx, syncID, session.deviceID, employeeID, punch.DeviceUserID,
			punch.ExternalID, occurredAt, punch.Direction, punch.Verification, held).Scan(&inserted)
		if errors.Is(err, sql.ErrNoRows) {
			result.Ignored++
			continue
		}
		if err != nil {
			return result, fmt.Errorf("import du pointage: %w", err)
		}
		pending = append(pending, inserted)
		result.Imported++
		if employeeID == "" {
			result.Unlinked++
		}
	}
	if err := tx.Commit(); err != nil {
		return result, err
	}
	session.imported = append(session.imported, pending...)
	return result, nil
}

func (store *Store) CompleteAttendanceSync(ctx context.Context, deviceID int64, latest time.Time) error {
	latestValue := ""
	if !latest.IsZero() {
		latestValue = latest.Format(time.RFC3339)
	}
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO attendance_sync_state(device_id, last_synced_at, last_error)
		VALUES (?, NULLIF(?, ''), '') ON CONFLICT(device_id) DO UPDATE SET
		last_synced_at = CASE
			WHEN excluded.last_synced_at IS NULL THEN attendance_sync_state.last_synced_at
			WHEN attendance_sync_state.last_synced_at IS NULL THEN excluded.last_synced_at
			WHEN paie_unixepoch(excluded.last_synced_at) > paie_unixepoch(attendance_sync_state.last_synced_at) THEN excluded.last_synced_at
			ELSE attendance_sync_state.last_synced_at END,
		last_error = '', updated_at = paie_now()`, deviceID, latestValue); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE attendance_devices SET last_status = 'online',
		last_checked_at = paie_now(), updated_at = paie_now() WHERE id = ?`, deviceID); err != nil {
		return err
	}
	return tx.Commit()
}

// ImportAttendancePunches remains the convenient atomic API for tests and
// small adapters. Standalone device synchronization uses the streaming session.
func (store *Store) ImportAttendancePunches(ctx context.Context, deviceID int64, raw []attendance.RawPunch) (attendance.SyncResult, error) {
	session, err := store.BeginAttendanceImport(ctx, deviceID)
	if err != nil {
		return attendance.SyncResult{DeviceID: deviceID}, err
	}
	result, err := session.ImportBatch(ctx, raw)
	if err != nil {
		return result, err
	}
	var latest time.Time
	for _, punch := range raw {
		if punch.OccurredAt.After(latest) {
			latest = punch.OccurredAt
		}
	}
	if err := store.CompleteAttendanceSync(ctx, deviceID, latest); err != nil {
		return result, err
	}
	result.Message = fmt.Sprintf("%d nouveau(x), %d déjà présent(s), %d non lié(s)", result.Imported, result.Ignored, result.Unlinked)
	return result, nil
}

func (store *Store) RecordAttendanceSyncError(ctx context.Context, deviceID int64, syncErr error) {
	_, _ = store.q().ExecContext(ctx, `INSERT INTO attendance_sync_state(device_id, last_error)
		VALUES (?, ?) ON CONFLICT(device_id) DO UPDATE SET last_error = excluded.last_error,
		updated_at = paie_now()`, deviceID, syncErr.Error())
	_, _ = store.q().ExecContext(ctx, `UPDATE attendance_devices SET last_status = 'offline',
		last_checked_at = paie_now(), updated_at = paie_now() WHERE id = ?`, deviceID)
}

func (store *Store) AttendanceDeviceByID(ctx context.Context, id int64) (attendance.Device, error) {
	return store.attendanceDeviceByID(ctx, id)
}

func (store *Store) ListAttendanceHolidays(ctx context.Context, month string) ([]attendance.Holiday, error) {
	parsed, err := time.Parse("2006-01", month)
	if err != nil {
		return nil, errors.New("mois invalide, format attendu AAAA-MM")
	}
	if err := store.ensureFixedHolidays(ctx, parsed.Year()); err != nil {
		return nil, err
	}
	next := parsed.AddDate(0, 1, 0).Format("2006-01")
	rows, err := store.q().QueryContext(ctx, `SELECT date, name, kind, paid, premium_basis_points, status, source
		FROM attendance_holidays WHERE date >= ? AND date < ? ORDER BY date`, month+"-01", next+"-01")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	holidays := []attendance.Holiday{}
	for rows.Next() {
		var holiday attendance.Holiday
		var paid int
		if err := rows.Scan(&holiday.Date, &holiday.Name, &holiday.Kind, &paid,
			&holiday.PremiumBasisPoints, &holiday.Status, &holiday.Source); err != nil {
			return nil, err
		}
		holiday.Paid = paid == 1
		holidays = append(holidays, holiday)
	}
	return holidays, rows.Err()
}

func (store *Store) SaveAttendanceHoliday(ctx context.Context, holiday attendance.Holiday) error {
	if _, err := time.Parse("2006-01-02", holiday.Date); err != nil {
		return errors.New("date: date invalide")
	}
	holiday.Name = strings.TrimSpace(holiday.Name)
	if holiday.Name == "" {
		return errors.New("name: le nom est obligatoire")
	}
	if holiday.Kind != "national" && holiday.Kind != "religious" && holiday.Kind != "company" {
		return errors.New("kind: type invalide")
	}
	if holiday.Status != "confirmed" && holiday.Status != "provisional" {
		return errors.New("status: statut invalide")
	}
	if holiday.PremiumBasisPoints < 0 || holiday.PremiumBasisPoints > 50000 {
		return errors.New("premiumBasisPoints: majoration invalide")
	}
	_, err := store.q().ExecContext(ctx, `INSERT INTO attendance_holidays
		(date, name, kind, paid, premium_basis_points, status, source) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(date) DO UPDATE SET name=excluded.name, kind=excluded.kind, paid=excluded.paid,
		premium_basis_points=excluded.premium_basis_points, status=excluded.status,
		source=excluded.source, updated_at=paie_now()`, holiday.Date, holiday.Name, holiday.Kind,
		holiday.Paid, holiday.PremiumBasisPoints, holiday.Status, strings.TrimSpace(holiday.Source))
	return err
}

func (store *Store) DeleteAttendanceHoliday(ctx context.Context, date string) error {
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return errors.New("date invalide")
	}
	_, err := store.q().ExecContext(ctx, `DELETE FROM attendance_holidays WHERE date = ?`, date)
	return err
}

func (store *Store) ensureFixedHolidays(ctx context.Context, year int) error {
	// Fixed statutory dates are materialized locally. Religious dates are not
	// guessed because their official observance is announced separately.
	// Correct only the former built-in value; administrator overrides have a
	// different source and remain untouched.
	if _, err := store.q().ExecContext(ctx, `UPDATE attendance_holidays
		SET premium_basis_points = 10000,
			source = 'Calendrier légal intégré; contrôle annuel requis',
			updated_at = paie_now()
		WHERE source = 'Décret n° 2-04-426; calendrier légal intégré'`); err != nil {
		return err
	}
	fixed := []struct{ date, name string }{
		{"01-01", "Nouvel An"}, {"01-11", "Manifeste de l’Indépendance"},
		{"01-14", "Nouvel An amazigh"}, {"05-01", "Fête du Travail"},
		{"07-30", "Fête du Trône"}, {"08-14", "Allégeance Oued Eddahab"},
		{"08-20", "Révolution du Roi et du Peuple"}, {"08-21", "Fête de la Jeunesse"},
		{"11-06", "Marche Verte"}, {"11-18", "Fête de l’Indépendance"},
	}
	for _, item := range fixed {
		_, err := store.q().ExecContext(ctx, `INSERT INTO attendance_holidays
			(date, name, kind, paid, premium_basis_points, status, source)
			VALUES (?, ?, 'national', 1, 10000, 'confirmed', 'Calendrier légal intégré; contrôle annuel requis')
			ON CONFLICT(date) DO NOTHING`, strconv.Itoa(year)+"-"+item.date, item.name)
		if err != nil {
			return err
		}
	}
	return nil
}

func (store *Store) GetAttendanceWorkPolicy(ctx context.Context) (attendance.WorkPolicy, error) {
	policy := attendance.DefaultWorkPolicy()
	err := store.q().QueryRowContext(ctx, `SELECT sector, weekly_minutes, day_start, day_end,
		break_minutes, grace_minutes, day_premium_basis_points, night_premium_basis_points,
		rest_day_premium_basis_points, rest_night_premium_basis_points, rules_version
		FROM attendance_work_policy WHERE id = 1`).Scan(&policy.Sector, &policy.WeeklyMinutes,
		&policy.DayStart, &policy.DayEnd, &policy.BreakMinutes, &policy.GraceMinutes,
		&policy.DayPremiumBasisPoints, &policy.NightPremiumBasisPoints,
		&policy.RestDayPremiumBasisPoints, &policy.RestNightPremiumBasisPoints, &policy.RulesVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return policy, nil
	}
	return policy, err
}

func (store *Store) SaveAttendanceWorkPolicy(ctx context.Context, policy attendance.WorkPolicy) error {
	if policy.Sector != "non_agricultural" && policy.Sector != "agricultural" {
		return errors.New("sector: secteur invalide")
	}
	if policy.WeeklyMinutes <= 0 || policy.WeeklyMinutes > 7*24*60 {
		return errors.New("weeklyMinutes: durée hebdomadaire invalide")
	}
	for field, value := range map[string]string{"dayStart": policy.DayStart, "dayEnd": policy.DayEnd} {
		if _, err := time.Parse("15:04", value); err != nil {
			return fmt.Errorf("%s: horaire invalide", field)
		}
	}
	if policy.BreakMinutes < 0 || policy.BreakMinutes > 720 || policy.GraceMinutes < 0 || policy.GraceMinutes > 180 {
		return errors.New("durée de pause ou tolérance invalide")
	}
	_, err := store.q().ExecContext(ctx, `INSERT INTO attendance_work_policy
		(id, sector, weekly_minutes, day_start, day_end, break_minutes, grace_minutes,
		day_premium_basis_points, night_premium_basis_points, rest_day_premium_basis_points,
		rest_night_premium_basis_points, rules_version) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET sector=excluded.sector, weekly_minutes=excluded.weekly_minutes,
		day_start=excluded.day_start, day_end=excluded.day_end, break_minutes=excluded.break_minutes,
		grace_minutes=excluded.grace_minutes, day_premium_basis_points=excluded.day_premium_basis_points,
		night_premium_basis_points=excluded.night_premium_basis_points,
		rest_day_premium_basis_points=excluded.rest_day_premium_basis_points,
		rest_night_premium_basis_points=excluded.rest_night_premium_basis_points,
		rules_version=excluded.rules_version, updated_at=paie_now()`, policy.Sector,
		policy.WeeklyMinutes, policy.DayStart, policy.DayEnd, policy.BreakMinutes, policy.GraceMinutes,
		policy.DayPremiumBasisPoints, policy.NightPremiumBasisPoints,
		policy.RestDayPremiumBasisPoints, policy.RestNightPremiumBasisPoints, policy.RulesVersion)
	return err
}
