package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/talents"
)

// This file is the persistence of the talents/stagiaires module
// (internal/talents). It mirrors the employee store: a text UUID primary key
// (talents sync between installations, so an IDENTITY sequence would collide),
// integer centimes, ISO dates, a JSON profile blob for everything that is not
// a queried column, a site_id for site-scoped listing, a person_uid carried
// into payroll on upgrade, and keyset (cursor) pagination.
//
// SCHEMA REGISTRATION — ACTION REQUIRED, NOT DONE HERE.
// prepare() in store.go builds its DDL by appending each file's
// *SchemaStatements slice; there is no init()/registry hook, so a new file
// cannot self-register without editing store.go. Editing store.go is out of
// scope for this change, so the one line below is intentionally NOT added:
//
//	statements = append(statements, talentSchemaStatements...) // talents (talents.go)
//
// Until that line is added to prepare() (right after the mcpSchemaStatements
// append), the `talents` table does not exist and every method here, and the
// store tests, will fail at runtime. talentSchemaStatements is declared ready
// for exactly that wiring.

// talentSchemaStatements create the talents table. Append them to prepare()'s
// statements (see the note above). Idempotent (IF NOT EXISTS), so a restart
// with the schema already installed is a no-op the hash check skips.
var talentSchemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS talents (
		id TEXT PRIMARY KEY,
		kind TEXT NOT NULL DEFAULT 'talent' CHECK(kind IN ('talent', 'stagiaire')),
		status TEXT NOT NULL DEFAULT 'candidate' CHECK(status IN ('candidate', 'active', 'ended', 'converted')),
		first_name TEXT NOT NULL DEFAULT '',
		last_name TEXT NOT NULL DEFAULT '',
		search_last_name TEXT NOT NULL DEFAULT '',
		cin TEXT NOT NULL DEFAULT '',
		cnss TEXT NOT NULL DEFAULT '',
		site_id TEXT NOT NULL DEFAULT 'SITE-01',
		converted_employee_id TEXT NOT NULL DEFAULT '',
		profile_json TEXT NOT NULL DEFAULT '{}',
		updated_at TEXT NOT NULL DEFAULT paie_now()
	)`,
	`CREATE INDEX IF NOT EXISTS talents_last_name_idx ON talents(search_last_name, id)`,
	`CREATE INDEX IF NOT EXISTS talents_kind_status_idx ON talents(kind, status, id)`,
	`CREATE INDEX IF NOT EXISTS talents_site_idx ON talents(site_id, id)`,
}

// TalentPage is one keyset page of talents.
type TalentPage struct {
	Items      []talents.Talent `json:"items"`
	NextCursor string           `json:"nextCursor"`
	Total      int64            `json:"total"`
}

// talentProfile is the JSON blob of a talent row: everything that is not a
// dedicated column. The json tags match talents.Talent so the blob is readable.
type talentProfile struct {
	Nationality string `json:"nationality,omitempty"`
	IDDocType   string `json:"idDocType,omitempty"`
	IDDocNumber string `json:"idDocNumber,omitempty"`
	IDDocExpiry string `json:"idDocExpiry,omitempty"`
	BirthDate   string `json:"birthDate,omitempty"`
	Gender      string `json:"gender,omitempty"`
	Email       string `json:"email,omitempty"`
	Phone       string `json:"phone,omitempty"`
	Address     string `json:"address,omitempty"`
	City        string `json:"city,omitempty"`
	JobTitle    string `json:"jobTitle,omitempty"`
	Department  string `json:"department,omitempty"`

	Stage  *talents.StageConvention `json:"stage,omitempty"`
	Skills []string                 `json:"skills,omitempty"`
	Source string                   `json:"source,omitempty"`
	Notes  string                   `json:"notes,omitempty"`

	PersonUID string `json:"personUid,omitempty"`
}

func encodeTalentProfile(t talents.Talent) string {
	p := talentProfile{
		Nationality: strings.TrimSpace(t.Nationality),
		IDDocType:   strings.TrimSpace(t.IDDocType),
		IDDocNumber: strings.ToUpper(strings.TrimSpace(t.IDDocNumber)),
		IDDocExpiry: strings.TrimSpace(t.IDDocExpiry),
		BirthDate:   strings.TrimSpace(t.BirthDate),
		Gender:      strings.TrimSpace(t.Gender),
		Email:       strings.TrimSpace(t.Email),
		Phone:       strings.TrimSpace(t.Phone),
		Address:     strings.TrimSpace(t.Address),
		City:        strings.TrimSpace(t.City),
		JobTitle:    strings.TrimSpace(t.JobTitle),
		Department:  strings.TrimSpace(t.Department),
		Stage:       t.Stage,
		Skills:      t.Skills,
		Source:      strings.TrimSpace(t.Source),
		Notes:       strings.TrimSpace(t.Notes),
		PersonUID:   strings.TrimSpace(t.PersonUID),
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func applyTalentProfile(t *talents.Talent, raw string) {
	if strings.TrimSpace(raw) == "" || raw == "{}" {
		return
	}
	var p talentProfile
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return
	}
	t.Nationality, t.IDDocType, t.IDDocNumber, t.IDDocExpiry = p.Nationality, p.IDDocType, p.IDDocNumber, p.IDDocExpiry
	t.BirthDate, t.Gender = p.BirthDate, p.Gender
	t.Email, t.Phone, t.Address, t.City = p.Email, p.Phone, p.Address, p.City
	t.JobTitle, t.Department = p.JobTitle, p.Department
	t.Stage, t.Skills, t.Source, t.Notes = p.Stage, p.Skills, p.Source, p.Notes
	t.PersonUID = p.PersonUID
}

const talentColumns = `id, kind, status, first_name, last_name, cin, cnss, site_id,
	converted_employee_id, profile_json, updated_at`

func scanTalent(scan func(dest ...any) error) (talents.Talent, error) {
	var t talents.Talent
	var kind, status, profileJSON string
	if err := scan(&t.ID, &kind, &status, &t.FirstName, &t.LastName, &t.CIN, &t.CNSS,
		&t.SiteID, &t.ConvertedEmployeeID, &profileJSON, &t.UpdatedAt); err != nil {
		return talents.Talent{}, err
	}
	t.Kind = talents.Kind(kind)
	t.Status = talents.Status(status)
	applyTalentProfile(&t, profileJSON)
	return t, nil
}

// keepTalentPersonUIDSQL keeps the stored person UID of a talent on update, so
// a save that carries no (or a different) UID never replaces it — the same
// jsonb-merge trick as keepPersonUIDSQL for employees.
const keepTalentPersonUIDSQL = `CASE WHEN coalesce(paie_profile(talents.profile_json)->>'personUid', '') <> ''
	THEN jsonb_build_object('personUid', paie_profile(talents.profile_json)->>'personUid')
	ELSE '{}'::jsonb END`

// SaveTalent inserts or updates a talent/stagiaire. A new record (empty ID)
// gets a generated UUID primary key; an empty PersonUID is assigned one so the
// person is stable across installations. Kind defaults to talent, Status to
// candidate.
//
// Invariants (mirroring the employee save):
//   - the stored PersonUID is kept on update, never overwritten by a save;
//   - SaveTalent never writes converted_employee_id and never moves status into
//     or out of 'converted' — only MarkTalentConverted does that, so a stale
//     save cannot revert a conversion and open a second upgrade.
//
// The record is sanitised (control characters stripped) and validated on this
// save path; a blocking issue (an unknown Kind/Status) is refused.
func (store *Store) SaveTalent(ctx context.Context, t talents.Talent) (talents.Talent, error) {
	t = talents.Sanitize(t)
	t.ID = strings.TrimSpace(t.ID)
	if t.ID == "" {
		t.ID = newPersonUID()
	}
	if strings.TrimSpace(t.PersonUID) == "" {
		t.PersonUID = newPersonUID()
	}
	if t.Kind == "" {
		t.Kind = talents.KindTalent
	}
	if t.Status == "" {
		t.Status = talents.StatusCandidate
	}
	if blocking := payroll.BlockingIssues(talents.ValidateForSave(t)); len(blocking) > 0 {
		return talents.Talent{}, fmt.Errorf("%s: %s", blocking[0].Field, blocking[0].Message)
	}
	siteID := strings.TrimSpace(t.SiteID)
	_, err := store.q().ExecContext(ctx, `INSERT INTO talents (
		id, kind, status, first_name, last_name, search_last_name, cin, cnss, site_id,
		converted_employee_id, profile_json
	) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, COALESCE(NULLIF(?9, ''), 'SITE-01'), '', ?10)
	ON CONFLICT(id) DO UPDATE SET
		kind=excluded.kind,
		-- A conversion is sticky and only MarkTalentConverted leaves/enters it.
		status=CASE WHEN talents.status = 'converted' THEN 'converted'
			WHEN excluded.status = 'converted' THEN talents.status
			ELSE excluded.status END,
		first_name=excluded.first_name,
		last_name=excluded.last_name,
		search_last_name=excluded.search_last_name,
		cin=excluded.cin,
		cnss=excluded.cnss,
		site_id=CASE WHEN ?9 <> '' THEN ?9 ELSE talents.site_id END,
		-- Never touched by a save; owned by MarkTalentConverted.
		converted_employee_id=talents.converted_employee_id,
		profile_json=(excluded.profile_json::jsonb || `+keepTalentPersonUIDSQL+`)::text,
		updated_at=paie_now()`,
		t.ID, string(t.Kind), string(t.Status), t.FirstName, t.LastName,
		strings.ToUpper(t.LastName), t.CIN, digits(t.CNSS), siteID,
		encodeTalentProfile(t))
	if err != nil {
		return talents.Talent{}, fmt.Errorf("enregistrement talent: %w", err)
	}
	return store.GetTalent(ctx, t.ID)
}

// GetTalent returns one talent by id.
func (store *Store) GetTalent(ctx context.Context, id string) (talents.Talent, error) {
	t, err := scanTalent(store.q().QueryRowContext(ctx,
		`SELECT `+talentColumns+` FROM talents WHERE id = ?`, strings.TrimSpace(id)).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return talents.Talent{}, errors.New("talent introuvable")
	}
	if err != nil {
		return talents.Talent{}, fmt.Errorf("lecture talent: %w", err)
	}
	return t, nil
}

// TalentFilter narrows a ListTalents query. Zero values mean "no filter".
type TalentFilter struct {
	Kind   talents.Kind   // "" = talents and stagiaires
	Status talents.Status // "" = any status
	Sites  []string       // nil = every site; empty slice = none
	Prefix string         // matches the matricule-less id, the last name or the CNSS
}

// ListTalents returns a keyset page of talents in id order, so page cost stays
// stable as the table grows (same contract as Store.List for employees).
func (store *Store) ListTalents(ctx context.Context, cursor string, limit int, filter TalentFilter) (TalentPage, error) {
	if limit <= 0 || limit > maxPageSize {
		limit = 50
	}
	// filterWhere + filterArgs are the kind/status/site restrictions shared by
	// the page query and the total count; the prefix search is added to the page
	// query only.
	filterWhere := ""
	filterArgs := []any{}
	if filter.Kind != "" {
		filterWhere += ` AND kind = ?`
		filterArgs = append(filterArgs, string(filter.Kind))
	}
	if filter.Status != "" {
		filterWhere += ` AND status = ?`
		filterArgs = append(filterArgs, string(filter.Status))
	}
	siteSQL, siteArgs := siteClause("site_id", filter.Sites)
	filterWhere += siteSQL
	filterArgs = append(filterArgs, siteArgs...)

	query := `SELECT ` + talentColumns + ` FROM talents WHERE id > ?` + filterWhere
	args := []any{strings.TrimSpace(cursor)}
	args = append(args, filterArgs...)
	if prefix := strings.ToUpper(strings.TrimSpace(filter.Prefix)); prefix != "" {
		query += ` AND (id ILIKE ? ESCAPE '' OR search_last_name ILIKE ? ESCAPE '' OR cnss ILIKE ? ESCAPE '')`
		needle := prefix + "%"
		args = append(args, needle, needle, needle)
	}
	query += ` ORDER BY id LIMIT ?`
	args = append(args, limit+1)

	rows, err := store.q().QueryContext(ctx, query, args...)
	if err != nil {
		return TalentPage{}, fmt.Errorf("lecture talents: %w", err)
	}
	defer rows.Close()
	items := make([]talents.Talent, 0, limit)
	for rows.Next() {
		t, err := scanTalent(rows.Scan)
		if err != nil {
			return TalentPage{}, fmt.Errorf("décodage talent: %w", err)
		}
		items = append(items, t)
	}
	if err := rows.Err(); err != nil {
		return TalentPage{}, fmt.Errorf("parcours talents: %w", err)
	}
	var nextCursor string
	if len(items) > limit {
		nextCursor = items[limit-1].ID
		items = items[:limit]
	}
	// Total counts every talent matching the filter (ignoring cursor and prefix).
	var total int64
	if err := store.q().QueryRowContext(ctx, `SELECT COUNT(*) FROM talents WHERE TRUE`+filterWhere, filterArgs...).Scan(&total); err != nil {
		return TalentPage{}, fmt.Errorf("comptage talents: %w", err)
	}
	return TalentPage{Items: items, NextCursor: nextCursor, Total: total}, nil
}

// DeleteTalent removes a talent. A converted talent is kept for history and
// cannot be deleted through this path.
func (store *Store) DeleteTalent(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("identifiant de talent vide")
	}
	// One statement avoids a check-then-delete race: a converted row is never
	// deleted. Zero rows affected means either "not found" or "converted"; one
	// follow-up read tells them apart for the message.
	res, err := store.q().ExecContext(ctx, `DELETE FROM talents WHERE id = ? AND status <> 'converted'`, id)
	if err != nil {
		return fmt.Errorf("suppression talent: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var status string
		if err := store.q().QueryRowContext(ctx, `SELECT status FROM talents WHERE id = ?`, id).Scan(&status); errors.Is(err, sql.ErrNoRows) {
			return errors.New("talent introuvable")
		} else if err != nil {
			return fmt.Errorf("suppression talent: %w", err)
		}
		return errors.New("un talent converti en collaborateur est conservé pour l'historique et ne peut pas être supprimé")
	}
	return nil
}

// MarkTalentConverted records that a talent became the collaborateur with the
// given matricule: it sets the status to converted and stores the matricule.
// It does NOT create the employee (that is the caller's step, see
// talents.Talent.ToEmployeeDraft). It refuses a talent already converted.
func (store *Store) MarkTalentConverted(ctx context.Context, id, employeeMatricule string) (talents.Talent, error) {
	id = strings.TrimSpace(id)
	employeeMatricule = strings.TrimSpace(employeeMatricule)
	if id == "" || employeeMatricule == "" {
		return talents.Talent{}, errors.New("identifiant de talent et matricule requis")
	}
	res, err := store.q().ExecContext(ctx, `UPDATE talents
		SET status='converted', converted_employee_id=?, updated_at=paie_now()
		WHERE id = ? AND status <> 'converted'`, employeeMatricule, id)
	if err != nil {
		return talents.Talent{}, fmt.Errorf("conversion talent: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return talents.Talent{}, errors.New("talent introuvable ou déjà converti")
	}
	return store.GetTalent(ctx, id)
}
