package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/talents"
)

// This file applies talents and onboarding checklists received from the relay
// (talent.save, talent.delete, talent_onboarding.save, talent_onboarding.delete).
//
// Conflict rule (same record written on two installations):
//   - last-writer-wins on the origin's UTC updated_at (paie_now() text,
//     to the second); the origin timestamp is stored as is, never re-stamped;
//   - on an exact tie, the writer with the lower rank wins (main 0, clone 1,
//     branch 2), then the lexicographically smaller installation kid;
//   - the conversion is a latch outside last-writer-wins: once either side is
//     converted, the row stays converted with its employee matricule, whatever
//     the order of arrival, and a converted talent is never deleted.
//
// The last remote writer (rank, kid) is kept in the JSON blob under
// syncWriterRankKey / syncWriterKidKey. A local save replaces the blob, so a
// missing writer means "this installation" (the caller passes its own
// identity as the default).

const (
	syncWriterRankKey = "_syncRank"
	syncWriterKidKey  = "_syncKid"
)

// SyncWriter identifies the origin of a synchronised write.
type SyncWriter struct {
	At   string // UTC "YYYY-MM-DD HH:MM:SS"
	Rank int    // 0 main, 1 clone, 2 branch, 3 unknown
	Kid  string // installation kid
}

// Beats reports whether writer w wins over other (last-writer-wins, then
// rank, then kid).
func (w SyncWriter) Beats(other SyncWriter) bool {
	if w.At != other.At {
		return w.At > other.At
	}
	if w.Rank != other.Rank {
		return w.Rank < other.Rank
	}
	return w.Kid <= other.Kid // same writer re-applying is idempotent
}

// SyncStamp normalises a timestamp to the paie_now() text form (UTC, to the
// second). It accepts that form, RFC3339 (any offset) and returns "" otherwise.
func SyncStamp(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if ts, err := time.Parse("2006-01-02 15:04:05", raw); err == nil {
		return ts.UTC().Format("2006-01-02 15:04:05")
	}
	if ts, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return ts.UTC().Format("2006-01-02 15:04:05")
	}
	return ""
}

// storedWriter reads the writer keys of a JSON blob; def fills a missing writer.
func storedWriter(blob, at string, def SyncWriter) SyncWriter {
	writer := SyncWriter{At: at, Rank: def.Rank, Kid: def.Kid}
	var keys struct {
		Rank *int   `json:"_syncRank"`
		Kid  string `json:"_syncKid"`
	}
	if json.Unmarshal([]byte(blob), &keys) == nil && keys.Kid != "" && keys.Rank != nil {
		writer.Rank, writer.Kid = *keys.Rank, keys.Kid
	}
	return writer
}

// withWriter adds the writer keys to a JSON object blob.
func withWriter(blob string, writer SyncWriter) string {
	var object map[string]any
	if json.Unmarshal([]byte(blob), &object) != nil || object == nil {
		object = map[string]any{}
	}
	object[syncWriterRankKey] = writer.Rank
	object[syncWriterKidKey] = writer.Kid
	raw, err := json.Marshal(object)
	if err != nil {
		return blob
	}
	return string(raw)
}

// ApplyRemoteTalent applies a talent received from the relay. incoming.UpdatedAt
// is the origin timestamp; self is this installation's writer identity (used
// when the stored row was last written locally). It reports whether the row
// changed.
func (store *Store) ApplyRemoteTalent(ctx context.Context, incoming talents.Talent, writer, self SyncWriter) (bool, error) {
	incoming = talents.Sanitize(incoming)
	incoming.ID = strings.TrimSpace(incoming.ID)
	if incoming.ID == "" {
		return false, errors.New("talent sans identifiant")
	}
	if incoming.Kind == "" {
		incoming.Kind = talents.KindTalent
	}
	if incoming.Status == "" {
		incoming.Status = talents.StatusCandidate
	}
	if blocking := payroll.BlockingIssues(talents.ValidateForSave(incoming)); len(blocking) > 0 {
		return false, fmt.Errorf("%s: %s", blocking[0].Field, blocking[0].Message)
	}
	writer.At = SyncStamp(incoming.UpdatedAt)
	if writer.At == "" {
		return false, errors.New("talent sans horodatage d'origine")
	}
	site := strings.ToUpper(strings.TrimSpace(incoming.SiteID))
	if site == "" {
		site = "SITE-01"
	}
	convertedID := ""
	if incoming.Status == talents.StatusConverted {
		convertedID = strings.TrimSpace(incoming.ConvertedEmployeeID)
	}
	profile := withWriter(encodeTalentProfile(incoming), writer)

	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("talent synchronisé: %w", err)
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO talents (
		id, kind, status, first_name, last_name, search_last_name, cin, cnss, site_id,
		converted_employee_id, profile_json, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO NOTHING`,
		incoming.ID, string(incoming.Kind), string(incoming.Status), incoming.FirstName, incoming.LastName,
		strings.ToUpper(incoming.LastName), incoming.CIN, digits(incoming.CNSS), site, convertedID, profile, writer.At)
	if err != nil {
		return false, fmt.Errorf("talent synchronisé: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 1 {
		return true, tx.Commit()
	}

	var status, storedConverted, storedProfile, storedAt string
	if err := tx.QueryRowContext(ctx, `SELECT status, converted_employee_id, profile_json, updated_at
		FROM talents WHERE id = ? FOR UPDATE`, incoming.ID).Scan(&status, &storedConverted, &storedProfile, &storedAt); err != nil {
		return false, fmt.Errorf("talent synchronisé: %w", err)
	}
	stored := storedWriter(storedProfile, storedAt, self)
	storedIsConverted := status == string(talents.StatusConverted)
	incomingConverted := incoming.Status == talents.StatusConverted

	if !writer.Beats(stored) {
		// Older (or losing) write: only the conversion latch may still apply.
		if incomingConverted && !storedIsConverted {
			if _, err := tx.ExecContext(ctx, `UPDATE talents SET status='converted', converted_employee_id=?
				WHERE id = ? AND status <> 'converted'`, convertedID, incoming.ID); err != nil {
				return false, fmt.Errorf("talent synchronisé: %w", err)
			}
			return true, tx.Commit()
		}
		return false, nil
	}

	finalStatus, finalConverted := string(incoming.Status), convertedID
	if storedIsConverted {
		// Sticky: a later non-converted write never un-converts.
		finalStatus, finalConverted = string(talents.StatusConverted), storedConverted
		if finalConverted == "" {
			finalConverted = convertedID
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE talents SET
		kind=?, status=?, first_name=?, last_name=?, search_last_name=?, cin=?, cnss=?, site_id=?,
		converted_employee_id=?,
		profile_json=(?::jsonb || `+keepTalentPersonUIDSQL+`)::text,
		updated_at=?
		WHERE id = ?`,
		string(incoming.Kind), finalStatus, incoming.FirstName, incoming.LastName, strings.ToUpper(incoming.LastName),
		incoming.CIN, digits(incoming.CNSS), site, finalConverted, profile, writer.At, incoming.ID); err != nil {
		return false, fmt.Errorf("talent synchronisé: %w", err)
	}
	return true, tx.Commit()
}

// ApplyRemoteTalentDelete deletes a talent (and its onboarding) received as
// deleted from the relay at the origin time writer.At. A converted talent, or
// one written after the deletion (last-writer-wins, rank then kid on a tie),
// is kept. It reports whether the talent was deleted.
func (store *Store) ApplyRemoteTalentDelete(ctx context.Context, id string, writer, self SyncWriter) (bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return false, errors.New("identifiant de talent vide")
	}
	writer.At = SyncStamp(writer.At)
	if writer.At == "" {
		return false, errors.New("suppression de talent sans horodatage d'origine")
	}
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("suppression talent synchronisée: %w", err)
	}
	defer tx.Rollback()
	var status, profile, at string
	err = tx.QueryRowContext(ctx, `SELECT status, profile_json, updated_at FROM talents WHERE id = ? FOR UPDATE`, id).Scan(&status, &profile, &at)
	if errors.Is(err, sql.ErrNoRows) {
		// Already gone: drop an orphaned checklist older than the deletion.
		if _, err := tx.ExecContext(ctx, `DELETE FROM talent_onboarding WHERE talent_id = ? AND updated_at <= ?`, id, writer.At); err != nil {
			return false, fmt.Errorf("suppression talent synchronisée: %w", err)
		}
		return false, tx.Commit()
	}
	if err != nil {
		return false, fmt.Errorf("suppression talent synchronisée: %w", err)
	}
	if status == string(talents.StatusConverted) || !writer.Beats(storedWriter(profile, at, self)) {
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM talents WHERE id = ? AND status <> 'converted'`, id); err != nil {
		return false, fmt.Errorf("suppression talent synchronisée: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM talent_onboarding WHERE talent_id = ?`, id); err != nil {
		return false, fmt.Errorf("suppression talent synchronisée: %w", err)
	}
	return true, tx.Commit()
}

// ApplyRemoteTalentOnboarding applies an onboarding checklist received from the
// relay (last-writer-wins on the origin's updated_at, rank then kid on a tie).
func (store *Store) ApplyRemoteTalentOnboarding(ctx context.Context, incoming talents.Onboarding, writer, self SyncWriter) (bool, error) {
	incoming = talents.SanitizeOnboarding(incoming)
	incoming.TalentID = strings.TrimSpace(incoming.TalentID)
	if incoming.TalentID == "" {
		return false, errors.New("identifiant de talent requis pour l'onboarding")
	}
	writer.At = SyncStamp(incoming.UpdatedAt)
	if writer.At == "" {
		return false, errors.New("onboarding sans horodatage d'origine")
	}
	data := withWriter(encodeOnboarding(incoming), writer)
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("onboarding synchronisé: %w", err)
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO talent_onboarding (talent_id, data_json, updated_at)
		VALUES (?, ?, ?) ON CONFLICT(talent_id) DO NOTHING`, incoming.TalentID, data, writer.At)
	if err != nil {
		return false, fmt.Errorf("onboarding synchronisé: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 1 {
		return true, tx.Commit()
	}
	var storedData, storedAt string
	if err := tx.QueryRowContext(ctx, `SELECT data_json, updated_at FROM talent_onboarding WHERE talent_id = ? FOR UPDATE`,
		incoming.TalentID).Scan(&storedData, &storedAt); err != nil {
		return false, fmt.Errorf("onboarding synchronisé: %w", err)
	}
	if !writer.Beats(storedWriter(storedData, storedAt, self)) {
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE talent_onboarding SET data_json=?, updated_at=? WHERE talent_id = ?`,
		data, writer.At, incoming.TalentID); err != nil {
		return false, fmt.Errorf("onboarding synchronisé: %w", err)
	}
	return true, tx.Commit()
}

// ApplyRemoteTalentOnboardingDelete removes a checklist deleted at writer.At on
// another installation, unless it was written later here.
func (store *Store) ApplyRemoteTalentOnboardingDelete(ctx context.Context, talentID string, writer, self SyncWriter) (bool, error) {
	talentID = strings.TrimSpace(talentID)
	if talentID == "" {
		return false, errors.New("identifiant de talent vide")
	}
	writer.At = SyncStamp(writer.At)
	if writer.At == "" {
		return false, errors.New("suppression d'onboarding sans horodatage d'origine")
	}
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("suppression onboarding synchronisée: %w", err)
	}
	defer tx.Rollback()
	var data, at string
	err = tx.QueryRowContext(ctx, `SELECT data_json, updated_at FROM talent_onboarding WHERE talent_id = ? FOR UPDATE`, talentID).Scan(&data, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("suppression onboarding synchronisée: %w", err)
	}
	if !writer.Beats(storedWriter(data, at, self)) {
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM talent_onboarding WHERE talent_id = ?`, talentID); err != nil {
		return false, fmt.Errorf("suppression onboarding synchronisée: %w", err)
	}
	return true, tx.Commit()
}
