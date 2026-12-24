package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/talents"
)

// This file persists the onboarding checklist of the talents/stagiaires module
// (internal/talents, type Onboarding). It mirrors talents.go: a text primary
// key (the talent id, which is itself a UUID — onboarding rows sync alongside
// their talent, so an IDENTITY sequence would collide), a JSON blob for the
// steps and notes, paie_now() timestamps, and keyset (cursor) pagination.
//
// One onboarding per talent: the talent id is the primary key, so a save is an
// upsert on that id. The row is intentionally NOT foreign-keyed to talents: an
// onboarding may be drafted before the talent row is committed in some import
// flows, and the app layer is responsible for keeping them consistent.
//
// SCHEMA REGISTRATION — ACTION REQUIRED, NOT DONE HERE.
// prepare() in store.go builds its DDL by appending each file's *SchemaStatements
// slice; there is no init()/registry hook, so this file cannot self-register
// without editing store.go (out of scope for this change). Add this one line to
// prepare(), right after the talentSchemaStatements append (store.go ~line 916):
//
//	statements = append(statements, talentOnboardingSchemaStatements...) // talent onboarding (talent_onboarding.go)
//
// Until that line is added, the talent_onboarding table does not exist and every
// method here fails at runtime. talentOnboardingSchemaStatements is declared
// ready for exactly that wiring.

// ErrOnboardingNotFound is returned by GetTalentOnboarding and
// DeleteTalentOnboarding when a talent has no onboarding row. Callers use
// errors.Is to tell a genuine "none yet" from a transient read error (the app
// seeds a default checklist only for this sentinel, never on any error).
var ErrOnboardingNotFound = errors.New("onboarding introuvable")

// talentOnboardingSchemaStatements create the talent_onboarding table.
// Idempotent (IF NOT EXISTS), so a restart with the schema installed is a no-op
// the hash check skips.
var talentOnboardingSchemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS talent_onboarding (
		talent_id TEXT PRIMARY KEY,
		data_json TEXT NOT NULL DEFAULT '{}',
		updated_at TEXT NOT NULL DEFAULT paie_now()
	)`,
}

// OnboardingPage is one keyset page of onboarding checklists.
type OnboardingPage struct {
	Items      []talents.Onboarding `json:"items"`
	NextCursor string               `json:"nextCursor"`
	Total      int64                `json:"total"`
}

// onboardingData is the JSON blob of an onboarding row: everything that is not
// a dedicated column. The tags match talents.Onboarding so the blob is readable.
type onboardingData struct {
	Steps []talents.OnboardingStep `json:"steps,omitempty"`
	Notes string                   `json:"notes,omitempty"`
}

func encodeOnboarding(o talents.Onboarding) string {
	raw, err := json.Marshal(onboardingData{Steps: o.Steps, Notes: o.Notes})
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func applyOnboardingData(o *talents.Onboarding, raw string) {
	if strings.TrimSpace(raw) == "" || raw == "{}" {
		return
	}
	var d onboardingData
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		return
	}
	o.Steps, o.Notes = d.Steps, d.Notes
}

func scanOnboarding(scan func(dest ...any) error) (talents.Onboarding, error) {
	var o talents.Onboarding
	var dataJSON string
	if err := scan(&o.TalentID, &dataJSON, &o.UpdatedAt); err != nil {
		return talents.Onboarding{}, err
	}
	applyOnboardingData(&o, dataJSON)
	return o, nil
}

// SaveTalentOnboarding inserts or updates the onboarding checklist of a talent.
// The talent id is required (it is the primary key); the record is sanitised
// (control characters stripped) before it is stored. It returns the stored row.
func (store *Store) SaveTalentOnboarding(ctx context.Context, o talents.Onboarding) (talents.Onboarding, error) {
	o = talents.SanitizeOnboarding(o)
	o.TalentID = strings.TrimSpace(o.TalentID)
	if o.TalentID == "" {
		return talents.Onboarding{}, errors.New("identifiant de talent requis pour l'onboarding")
	}
	_, err := store.q().ExecContext(ctx, `INSERT INTO talent_onboarding (talent_id, data_json)
		VALUES (?1, ?2)
		ON CONFLICT(talent_id) DO UPDATE SET
			data_json=excluded.data_json,
			updated_at=paie_now()`,
		o.TalentID, encodeOnboarding(o))
	if err != nil {
		return talents.Onboarding{}, fmt.Errorf("enregistrement onboarding: %w", err)
	}
	return store.GetTalentOnboarding(ctx, o.TalentID)
}

// GetTalentOnboarding returns the onboarding of a talent. A talent with no
// onboarding row yet is reported as not found (the app seeds a default).
func (store *Store) GetTalentOnboarding(ctx context.Context, talentID string) (talents.Onboarding, error) {
	o, err := scanOnboarding(store.q().QueryRowContext(ctx,
		`SELECT talent_id, data_json, updated_at FROM talent_onboarding WHERE talent_id = ?`,
		strings.TrimSpace(talentID)).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return talents.Onboarding{}, ErrOnboardingNotFound
	}
	if err != nil {
		return talents.Onboarding{}, fmt.Errorf("lecture onboarding: %w", err)
	}
	return o, nil
}

// ListTalentOnboarding returns a keyset page of onboarding rows in talent_id
// order, so page cost stays stable as the table grows (same contract as
// ListTalents). It is unscoped by site: the app pairs each row with its talent
// (which carries the site) for any site restriction.
func (store *Store) ListTalentOnboarding(ctx context.Context, cursor string, limit int) (OnboardingPage, error) {
	if limit <= 0 || limit > maxPageSize {
		limit = 50
	}
	rows, err := store.q().QueryContext(ctx,
		`SELECT talent_id, data_json, updated_at FROM talent_onboarding WHERE talent_id > ? ORDER BY talent_id LIMIT ?`,
		strings.TrimSpace(cursor), limit+1)
	if err != nil {
		return OnboardingPage{}, fmt.Errorf("lecture onboardings: %w", err)
	}
	defer rows.Close()
	items := make([]talents.Onboarding, 0, limit)
	for rows.Next() {
		o, err := scanOnboarding(rows.Scan)
		if err != nil {
			return OnboardingPage{}, fmt.Errorf("décodage onboarding: %w", err)
		}
		items = append(items, o)
	}
	if err := rows.Err(); err != nil {
		return OnboardingPage{}, fmt.Errorf("parcours onboardings: %w", err)
	}
	var nextCursor string
	if len(items) > limit {
		nextCursor = items[limit-1].TalentID
		items = items[:limit]
	}
	var total int64
	if err := store.q().QueryRowContext(ctx, `SELECT COUNT(*) FROM talent_onboarding`).Scan(&total); err != nil {
		return OnboardingPage{}, fmt.Errorf("comptage onboardings: %w", err)
	}
	return OnboardingPage{Items: items, NextCursor: nextCursor, Total: total}, nil
}

// DeleteTalentOnboarding removes a talent's onboarding checklist. Deleting a
// missing row is a no-op (idempotent), reported as not found only when nothing
// matched, so a double-delete from the UI is harmless.
func (store *Store) DeleteTalentOnboarding(ctx context.Context, talentID string) error {
	talentID = strings.TrimSpace(talentID)
	if talentID == "" {
		return errors.New("identifiant de talent vide")
	}
	res, err := store.q().ExecContext(ctx, `DELETE FROM talent_onboarding WHERE talent_id = ?`, talentID)
	if err != nil {
		return fmt.Errorf("suppression onboarding: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrOnboardingNotFound
	}
	return nil
}
