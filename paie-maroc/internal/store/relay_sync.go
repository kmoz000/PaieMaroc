package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/attendance"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// This file holds the store side of the relay synchronisation of month
// closes, leaves and attendance punches: the group-wide form of each row
// (keyed by sync_id instead of the local BIGINT identity) and the idempotent
// "apply" operations used for changes received from other instances.

// ---------------------------------------------------------------- months

// PeriodCloseData is the frozen state of a closed month, as issued by the
// instance that closed it. Every instance writes these snapshots verbatim.
type PeriodCloseData struct {
	Period    string
	ClosedAt  string
	Snapshots map[string]string // employee id -> snapshot_json
}

// SnapshotDigest is a deterministic digest of a set of month snapshots.
func SnapshotDigest(snapshots map[string]string) string {
	ids := make([]string, 0, len(snapshots))
	for id := range snapshots {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	hash := sha256.New()
	for _, id := range ids {
		hash.Write([]byte(id))
		hash.Write([]byte{0})
		hash.Write([]byte(snapshots[id]))
		hash.Write([]byte{'\n'})
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// PeriodCloseSnapshots reads the frozen snapshots of a closed month.
func (store *Store) PeriodCloseSnapshots(ctx context.Context, period string) (PeriodCloseData, error) {
	var status string
	var closedAt sql.NullString
	if err := store.q().QueryRowContext(ctx, `SELECT status, closed_at FROM payroll_periods WHERE period = ?`, period).Scan(&status, &closedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return PeriodCloseData{}, errors.New("période introuvable")
		}
		return PeriodCloseData{}, err
	}
	if status != PeriodClosed {
		return PeriodCloseData{}, errors.New("la période n'est pas clôturée")
	}
	rows, err := store.q().QueryContext(ctx, `SELECT employee_id, snapshot_json FROM payroll_entries WHERE period = ? ORDER BY employee_id`, period)
	if err != nil {
		return PeriodCloseData{}, err
	}
	defer rows.Close()
	data := PeriodCloseData{Period: period, ClosedAt: closedAt.String, Snapshots: map[string]string{}}
	for rows.Next() {
		var id, snapshot string
		if err := rows.Scan(&id, &snapshot); err != nil {
			return PeriodCloseData{}, err
		}
		data.Snapshots[id] = snapshot
	}
	return data, rows.Err()
}

// StagePeriodSnapshots stores received snapshots of a month close until its
// close marker arrives (idempotent).
func (store *Store) StagePeriodSnapshots(ctx context.Context, closeID, period string, snapshots map[string]string) error {
	if strings.TrimSpace(closeID) == "" || !periodPattern.MatchString(period) {
		return errors.New("instantané de clôture invalide")
	}
	// Written under an older renumber generation: the line stays as issued,
	// linked to its person's current matricule (read before the transaction
	// holds the connection).
	ids := make([]string, 0, len(snapshots))
	for id := range snapshots {
		ids = append(ids, id)
	}
	owners, err := stagedOwners(ctx, store, ids)
	if err != nil {
		return err
	}
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for id, snapshot := range snapshots {
		var employee payroll.Employee
		if err := json.Unmarshal([]byte(snapshot), &employee); err != nil || employee.ID != id {
			return fmt.Errorf("instantané de clôture illisible pour %s", id)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO relay_close_staging (close_id, period, employee_id, snapshot_json, current_id)
			VALUES (?, ?, ?, ?, ?) ON CONFLICT (close_id, employee_id) DO UPDATE SET period = excluded.period, snapshot_json = excluded.snapshot_json,
			current_id = excluded.current_id`,
			closeID, period, id, snapshot, owners[id]); err != nil {
			return fmt.Errorf("instantané de clôture: %w", err)
		}
	}
	return tx.Commit()
}

// ApplyPeriodClose closes a month with the staged snapshots of closeID: the
// month then holds exactly those employees with exactly those frozen pays,
// whatever its local state was. count and digest must match the staged set.
func (store *Store) ApplyPeriodClose(ctx context.Context, closeID, period, closedAt string, count int, digest string) error {
	if !periodPattern.MatchString(period) {
		return errors.New("la période doit respecter AAAA-MM")
	}
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT employee_id, snapshot_json FROM relay_close_staging WHERE close_id = ? AND period = ?`, closeID, period)
	if err != nil {
		return err
	}
	snapshots := map[string]string{}
	for rows.Next() {
		var id, snapshot string
		if err := rows.Scan(&id, &snapshot); err != nil {
			rows.Close()
			return err
		}
		snapshots[id] = snapshot
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if len(snapshots) == 0 || len(snapshots) != count || SnapshotDigest(snapshots) != digest {
		return fmt.Errorf("clôture %s : instantanés incomplets (%d reçus sur %d)", period, len(snapshots), count)
	}
	ids := make([]any, 0, len(snapshots)+1)
	ids = append(ids, period)
	for id := range snapshots {
		ids = append(ids, id)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM payroll_entries WHERE period = ? AND employee_id NOT IN (?`+
		strings.Repeat(",?", len(snapshots)-1)+`)`, ids...); err != nil {
		return fmt.Errorf("clôture %s: %w", period, err)
	}
	if err := writeClosedMonth(ctx, tx, closeID, period, closedAt, snapshots); err != nil {
		return err
	}
	return tx.Commit()
}

// writeClosedMonth writes the frozen entries of a closed month, marks it
// closed and drops the staged snapshots of closeID (inside tx).
func writeClosedMonth(ctx context.Context, tx *Tx, closeID, period, closedAt string, snapshots map[string]string) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO payroll_periods (period) VALUES (?) ON CONFLICT (period) DO NOTHING`, period); err != nil {
		return fmt.Errorf("clôture %s: %w", period, err)
	}
	for id, snapshot := range snapshots {
		var employee payroll.Employee
		if err := json.Unmarshal([]byte(snapshot), &employee); err != nil {
			return fmt.Errorf("instantané de clôture illisible pour %s", id)
		}
		// Stored as sent, whatever the closer's model: a closed month
		// reproduces exactly the payslips its closer issued.
		if _, err := tx.ExecContext(ctx, `INSERT INTO payroll_entries (period, employee_id, days_worked, dependants,
			gross_centimes, exempt_centimes, advance_centimes, variables_json, snapshot_json)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (period, employee_id) DO UPDATE SET
			days_worked = excluded.days_worked, dependants = excluded.dependants, gross_centimes = excluded.gross_centimes,
			exempt_centimes = excluded.exempt_centimes, advance_centimes = excluded.advance_centimes,
			variables_json = excluded.variables_json, snapshot_json = excluded.snapshot_json, updated_at = paie_now()`,
			period, id, employee.DaysWorked, employee.Dependants, employee.GrossCentimes, employee.ExemptCentimes,
			employee.AdvanceCentimes, encodeVariablesJSON(employee), snapshot); err != nil {
			return fmt.Errorf("clôture %s (%s): %w", period, id, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE payroll_periods SET status = 'closed',
		closed_at = COALESCE(NULLIF(?, ''), paie_now()), updated_at = paie_now() WHERE period = ?`, closedAt, period); err != nil {
		return fmt.Errorf("clôture %s: %w", period, err)
	}
	if err := writeStagedAliases(ctx, tx, closeID, period); err != nil {
		return fmt.Errorf("clôture %s: %w", period, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM relay_close_staging WHERE close_id = ?`, closeID); err != nil {
		return err
	}
	return nil
}

// ApplyPeriodReopen reopens a month (no-op when already in preparation).
func (store *Store) ApplyPeriodReopen(ctx context.Context, period string) error {
	current, err := store.GetPeriod(ctx, period)
	if err != nil {
		return err
	}
	if current.Status == PeriodDraft {
		return nil
	}
	return store.ReopenPeriod(ctx, period)
}

// ApplyPeriodDelete deletes a month in preparation (no-op when absent). A
// closed month is refused, as locally.
func (store *Store) ApplyPeriodDelete(ctx context.Context, period string) error {
	if _, err := store.GetPeriod(ctx, period); err != nil {
		return nil
	}
	return store.DeletePeriod(ctx, period)
}

// ---------------------------------------------------------------- leaves

// LeaveSync is the group-wide form of a leave.
type LeaveSync struct {
	SyncID     string  `json:"syncId"`
	EmployeeID string  `json:"employeeId"`
	LeaveType  string  `json:"leaveType"`
	StartDate  string  `json:"startDate"`
	EndDate    string  `json:"endDate"`
	Days       float64 `json:"days"`
	Status     string  `json:"status"`
	Note       string  `json:"note"`
}

// LeaveForSync reads a leave by its local id.
func (store *Store) LeaveForSync(ctx context.Context, id int64) (LeaveSync, error) {
	var leave LeaveSync
	err := store.q().QueryRowContext(ctx, `SELECT sync_id, employee_id, leave_type, start_date, end_date, days, status, note
		FROM employee_leaves WHERE id = ?`, id).Scan(&leave.SyncID, &leave.EmployeeID, &leave.LeaveType,
		&leave.StartDate, &leave.EndDate, &leave.Days, &leave.Status, &leave.Note)
	if errors.Is(err, sql.ErrNoRows) {
		return LeaveSync{}, errors.New("congé introuvable")
	}
	return leave, err
}

// LeaveBySyncID reads a leave by its group-wide id.
func (store *Store) LeaveBySyncID(ctx context.Context, syncID string) (LeaveSync, error) {
	var id int64
	if err := store.q().QueryRowContext(ctx, `SELECT id FROM employee_leaves WHERE sync_id = ?`, syncID).Scan(&id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return LeaveSync{}, errors.New("congé introuvable")
		}
		return LeaveSync{}, err
	}
	return store.LeaveForSync(ctx, id)
}

// WalkLeavesForSync yields every leave (group snapshot).
func (store *Store) WalkLeavesForSync(ctx context.Context, yield func(LeaveSync) error) error {
	rows, err := store.q().QueryContext(ctx, `SELECT sync_id, employee_id, leave_type, start_date, end_date, days, status, note
		FROM employee_leaves ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var leave LeaveSync
		if err := rows.Scan(&leave.SyncID, &leave.EmployeeID, &leave.LeaveType, &leave.StartDate,
			&leave.EndDate, &leave.Days, &leave.Status, &leave.Note); err != nil {
			return err
		}
		if err := yield(leave); err != nil {
			return err
		}
	}
	return rows.Err()
}

// ApplyRemoteLeave upserts a leave received from the group. The overlap check
// of SaveLeave is not applied: chain order decides, identically everywhere.
func (store *Store) ApplyRemoteLeave(ctx context.Context, leave LeaveSync) error {
	if err := ValidateLeaveSync(leave); err != nil {
		return err
	}
	_, err := store.q().ExecContext(ctx, `INSERT INTO employee_leaves (sync_id, employee_id, leave_type, start_date, end_date, days, status, note)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (sync_id) DO UPDATE SET employee_id = excluded.employee_id,
		leave_type = excluded.leave_type, start_date = excluded.start_date, end_date = excluded.end_date,
		days = excluded.days, status = excluded.status, note = excluded.note`,
		leave.SyncID, leave.EmployeeID, leave.LeaveType, leave.StartDate, leave.EndDate, leave.Days, leave.Status, leave.Note)
	if err != nil {
		return fmt.Errorf("congé synchronisé: %w", err)
	}
	return nil
}

// DeleteLeaveBySyncID deletes a leave by its group-wide id (idempotent).
func (store *Store) DeleteLeaveBySyncID(ctx context.Context, syncID string) error {
	_, err := store.q().ExecContext(ctx, `DELETE FROM employee_leaves WHERE sync_id = ?`, syncID)
	return err
}

// ---------------------------------------------------------------- punches

// PunchSync is the group-wide form of an attendance punch. Device ids are
// local to each instance and are not carried.
type PunchSync struct {
	SyncID       string `json:"syncId"`
	EmployeeID   string `json:"employeeId"`
	DeviceUserID string `json:"deviceUserId"`
	ExternalID   string `json:"externalId,omitempty"`
	OccurredAt   string `json:"occurredAt"`
	Direction    string `json:"direction"`
	Verification string `json:"verification"`
	Source       string `json:"source"`
	Note         string `json:"note"`
	Edited       bool   `json:"edited"`
	// SiteID is the employee's site (routing only, not applied).
	SiteID string `json:"-"`
}

// PunchChangeSync is the group-wide form of a punch correction record.
type PunchChangeSync struct {
	SyncID     string `json:"syncId"`
	Action     string `json:"action"`
	Reason     string `json:"reason"`
	ChangedBy  string `json:"changedBy"`
	BeforeJSON string `json:"beforeJson"`
	AfterJSON  string `json:"afterJson"`
	ChangedAt  string `json:"changedAt"`
}

const punchSyncColumns = `p.sync_id, COALESCE(p.employee_id, ''), p.device_user_id, COALESCE(p.external_id, ''),
	p.occurred_at, p.direction, p.verification, p.source, p.note, p.edited, COALESCE(e.site_id, '')`

func scanPunchSync(scan func(...any) error) (PunchSync, error) {
	var punch PunchSync
	var edited int
	err := scan(&punch.SyncID, &punch.EmployeeID, &punch.DeviceUserID, &punch.ExternalID, &punch.OccurredAt,
		&punch.Direction, &punch.Verification, &punch.Source, &punch.Note, &edited, &punch.SiteID)
	punch.Edited = edited == 1
	return punch, err
}

// PunchesForSync reads punches by group-wide id (unlinked punches included;
// the caller decides what to publish).
func (store *Store) PunchesForSync(ctx context.Context, syncIDs []string) ([]PunchSync, error) {
	var out []PunchSync
	for start := 0; start < len(syncIDs); start += 500 {
		chunk := syncIDs[start:min(start+500, len(syncIDs))]
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		rows, err := store.q().QueryContext(ctx, `SELECT `+punchSyncColumns+` FROM attendance_punches p
			LEFT JOIN employees e ON e.id = p.employee_id WHERE p.sync_id IN (?`+strings.Repeat(",?", len(chunk)-1)+`) ORDER BY p.id`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			punch, err := scanPunchSync(rows.Scan)
			if err != nil {
				rows.Close()
				return nil, err
			}
			out = append(out, punch)
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// PunchSyncIDsForDeviceUser lists the punches of a device user (after a link).
func (store *Store) PunchSyncIDsForDeviceUser(ctx context.Context, deviceID int64, deviceUserID string) ([]string, error) {
	rows, err := store.q().QueryContext(ctx, `SELECT sync_id FROM attendance_punches WHERE device_id = ? AND device_user_id = ? ORDER BY id`, deviceID, deviceUserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// WalkPunchesForSync yields linked punches occurring at or after since (group snapshot).
func (store *Store) WalkPunchesForSync(ctx context.Context, since string, yield func(PunchSync) error) error {
	rows, err := store.q().QueryContext(ctx, `SELECT `+punchSyncColumns+` FROM attendance_punches p
		JOIN employees e ON e.id = p.employee_id WHERE p.occurred_at >= ? AND p.voided_at = '' ORDER BY p.id`, since)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		punch, err := scanPunchSync(rows.Scan)
		if err != nil {
			return err
		}
		if err := yield(punch); err != nil {
			return err
		}
	}
	return rows.Err()
}

// PunchCorrectionForSync reads a punch and its latest correction record.
func (store *Store) PunchCorrectionForSync(ctx context.Context, id int64) (PunchSync, PunchChangeSync, error) {
	punch, err := scanPunchSync(store.q().QueryRowContext(ctx, `SELECT `+punchSyncColumns+` FROM attendance_punches p
		LEFT JOIN employees e ON e.id = p.employee_id WHERE p.id = ?`, id).Scan)
	if err != nil {
		return PunchSync{}, PunchChangeSync{}, fmt.Errorf("pointage introuvable: %w", err)
	}
	var change PunchChangeSync
	err = store.q().QueryRowContext(ctx, `SELECT c.sync_id, c.action, c.reason,
		COALESCE(u.display_name, c.changed_by_label), c.before_json, c.after_json, c.changed_at
		FROM attendance_punch_changes c LEFT JOIN users u ON u.id = c.changed_by
		WHERE c.punch_id = ? ORDER BY c.id DESC LIMIT 1`, id).Scan(&change.SyncID, &change.Action, &change.Reason,
		&change.ChangedBy, &change.BeforeJSON, &change.AfterJSON, &change.ChangedAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return PunchSync{}, PunchChangeSync{}, err
	}
	return punch, change, nil
}

func validRemotePunch(punch PunchSync) error {
	if strings.TrimSpace(punch.SyncID) == "" {
		return errors.New("pointage synchronisé sans identifiant")
	}
	if _, err := time.Parse(time.RFC3339, punch.OccurredAt); err != nil {
		return errors.New("pointage synchronisé : date invalide")
	}
	switch punch.Direction {
	case attendance.DirectionEntry, attendance.DirectionExit, attendance.DirectionUnknown:
	default:
		return errors.New("pointage synchronisé : sens invalide")
	}
	switch punch.Source {
	case "device", "manual":
	default:
		return errors.New("pointage synchronisé : source invalide")
	}
	return nil
}

// ApplyRemotePunches upserts punches received from the group (keyed by
// sync_id; the local device link of a punch read here is kept).
func (store *Store) ApplyRemotePunches(ctx context.Context, punches []PunchSync) error {
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := applyRemotePunches(ctx, tx, punches); err != nil {
		return err
	}
	return tx.Commit()
}

// applyRemotePunches upserts punches received from the group. A closed month
// is left as issued: a punch already stored there (or moved into one) is not
// changed, and a new one is stored held (held_month) until the month is
// reopened here, so nothing is lost nor counted twice.
func applyRemotePunches(ctx context.Context, tx *Tx, punches []PunchSync) error {
	closed := map[string]bool{}
	for _, punch := range punches {
		if err := validRemotePunch(punch); err != nil {
			return err
		}
		held, err := heldMonthOf(ctx, tx, closed, punch.OccurredAt)
		if err != nil {
			return err
		}
		var stored string
		if err := tx.QueryRowContext(ctx, `SELECT occurred_at FROM attendance_punches WHERE sync_id = ?`, punch.SyncID).Scan(&stored); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if stored != "" {
			storedHeld, err := heldMonthOf(ctx, tx, closed, stored)
			if err != nil {
				return err
			}
			if held != "" || storedHeld != "" {
				continue
			}
		}
		edited := 0
		if punch.Edited {
			edited = 1
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO attendance_punches (sync_id, device_id, employee_id, device_user_id,
			external_id, occurred_at, direction, verification, source, note, edited, held_month)
			VALUES (?, NULL, (SELECT id FROM employees WHERE id = NULLIF(?, '')), ?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (sync_id) DO UPDATE SET employee_id = excluded.employee_id, occurred_at = excluded.occurred_at,
			direction = excluded.direction, verification = excluded.verification, note = excluded.note,
			edited = excluded.edited, updated_at = paie_now()`,
			punch.SyncID, punch.EmployeeID, punch.DeviceUserID, punch.ExternalID, punch.OccurredAt, punch.Direction,
			attendanceVerification(punch.Verification), punch.Source, punch.Note, edited, held); err != nil {
			return fmt.Errorf("pointage synchronisé: %w", err)
		}
	}
	return nil
}

func attendanceVerification(value string) string {
	switch value {
	case "face", "fingerprint", "card", "password", "manual", "other":
		return value
	}
	return "other"
}

// refuseRemotePunchChangeInClosedMonth: a correction or deletion received
// for a punch of a month closed here (before or after the change) is
// refused, so the apply quarantines it (SYNC_APPLY_REFUSED) and writes
// nothing: the closed month stays as issued, whatever the delivery order.
// A new manual punch (« create ») of a closed month is refused the same way;
// a change already recorded here (a replay) is not.
func refuseRemotePunchChangeInClosedMonth(ctx context.Context, tx *Tx, punch PunchSync, change PunchChangeSync) error {
	if strings.TrimSpace(change.SyncID) == "" {
		return nil
	}
	var recorded bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM attendance_punch_changes WHERE sync_id = ?)`,
		change.SyncID).Scan(&recorded); err != nil {
		return err
	}
	if recorded {
		return nil
	}
	times := []string{punch.OccurredAt}
	var stored string
	err := tx.QueryRowContext(ctx, `SELECT occurred_at FROM attendance_punches WHERE sync_id = ?`, punch.SyncID).Scan(&stored)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if stored != "" {
		times = append(times, stored)
	}
	return refusePunchInClosedMonth(ctx, tx, times...)
}

// ApplyRemotePunchCorrection upserts a punch and records its correction
// (idempotent by the correction's sync_id). author labels the instance.
func (store *Store) ApplyRemotePunchCorrection(ctx context.Context, punch PunchSync, change PunchChangeSync, author string) error {
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := refuseRemotePunchChangeInClosedMonth(ctx, tx, punch, change); err != nil {
		return err
	}
	if err := applyRemotePunches(ctx, tx, []PunchSync{punch}); err != nil {
		return err
	}
	if strings.TrimSpace(change.SyncID) != "" {
		action := change.Action
		if action != "create" && action != "edit" && action != "delete" {
			action = "edit"
		}
		label := strings.TrimSpace(change.ChangedBy)
		if author != "" {
			label = strings.TrimSpace(label + " (" + author + ")")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO attendance_punch_changes (sync_id, punch_id, action, reason, changed_by,
			changed_by_label, before_json, after_json, changed_at)
			VALUES (?, (SELECT id FROM attendance_punches WHERE sync_id = ?), ?, ?, NULL, ?, ?, ?, COALESCE(NULLIF(?, ''), paie_now()))
			ON CONFLICT (sync_id) DO NOTHING`, change.SyncID, punch.SyncID, action, change.Reason, label,
			change.BeforeJSON, change.AfterJSON, change.ChangedAt); err != nil {
			return fmt.Errorf("journal de correction synchronisé: %w", err)
		}
		// A deletion keeps the punch as deleted; nothing received later
		// (batch, correction from an older poste) clears voided_at.
		if action == "delete" {
			if _, err := tx.ExecContext(ctx, `UPDATE attendance_punches SET voided_at = COALESCE(NULLIF(?, ''), paie_now()),
				updated_at = paie_now() WHERE sync_id = ? AND voided_at = ''`, change.ChangedAt, punch.SyncID); err != nil {
				return fmt.Errorf("suppression du pointage synchronisée: %w", err)
			}
		}
	}
	return tx.Commit()
}

// DevicePunchSyncID derives the group-wide id of a punch read from a device
// with a serial number, so two instances reading the same device agree.
func DevicePunchSyncID(serial, deviceUserID, externalID, occurredAt string) string {
	sum := sha256.Sum256([]byte("PAIE-PUNCH-v1\n" + strings.ToUpper(strings.TrimSpace(serial)) + "\n" +
		deviceUserID + "\n" + externalID + "\n" + occurredAt))
	return "d-" + hex.EncodeToString(sum[:16])
}

// ValidateLeaveSync checks a synchronised leave's values (ApplyRemoteLeave's
// rules) without writing anything.
func ValidateLeaveSync(leave LeaveSync) error {
	if strings.TrimSpace(leave.SyncID) == "" || strings.TrimSpace(leave.EmployeeID) == "" {
		return errors.New("congé synchronisé invalide")
	}
	switch leave.LeaveType {
	case "conge_paye", "maladie", "maternite", "exceptionnel", "sans_solde":
	default:
		return errors.New("leaveType: type de congé invalide")
	}
	switch leave.Status {
	case "pending", "approved", "rejected":
	default:
		return errors.New("status: statut de congé invalide")
	}
	if leave.Days <= 0 || leave.Days > 366 {
		return errors.New("days: durée de congé invalide")
	}
	return nil
}
