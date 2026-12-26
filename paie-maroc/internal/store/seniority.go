package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// Prime d'ancienneté (Code du travail art. 350) on/off.
//
// The company setting (CompanySettings.SeniorityBonusOff, false = applied,
// today's behaviour) is the default; a fiche may follow it (seniorityMode
// "") or force it on or off. The engine reads only the resolved value,
// payroll.Employee.SeniorityOff, kept in the profile (profile_json
// "seniorityOff") so every reader, the live memo digest (profile_json) and
// the closing snapshot see it without reading the settings. Closed months
// keep the value of their snapshot.
//
// reconcileSeniority writes the resolved value of the employees following
// the company setting; it runs after every profile write and when the
// company setting changes (then the open months are recomputed). A profile
// already right is never rewritten (existing data untouched while the
// setting stays on).

// seniorityQuerier: a transaction (*Tx) or the store's querier.
type seniorityQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// companySeniorityOff reads the company setting inside the caller's
// transaction (ctx carries it, or tx is used directly).
func companySeniorityOff(ctx context.Context, query databaseQuerier) (bool, error) {
	var raw string
	err := query.QueryRowContext(ctx, `SELECT value_json FROM app_settings WHERE key = 'company'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("lecture paramètres société: %w", err)
	}
	var settings struct {
		SeniorityBonusOff bool `json:"seniorityBonusOff"`
	}
	_ = json.Unmarshal([]byte(raw), &settings)
	return settings.SeniorityBonusOff, nil
}

// withResolvedSeniority sets the resolved SeniorityOff the profile will hold
// once saved: the fiche's choice, else the company setting (what
// reconcileSeniority writes), so a gross computed before the save matches.
func withResolvedSeniority(ctx context.Context, query databaseQuerier, e payroll.Employee) (payroll.Employee, error) {
	switch payroll.NormalizeSeniorityMode(e.SeniorityMode) {
	case payroll.SeniorityOff:
		e.SeniorityOff = true
	case payroll.SeniorityOn:
		e.SeniorityOff = false
	default:
		off, err := companySeniorityOff(ctx, query)
		if err != nil {
			return e, err
		}
		e.SeniorityOff = off
	}
	return e, nil
}

// reconcileSeniority aligns the resolved seniorityOff of the employees that
// follow the company setting (all when ids is empty). Returns the number of
// profiles changed.
func reconcileSeniority(ctx context.Context, query seniorityQuerier, ids ...string) (int, error) {
	off, err := companySeniorityOff(ctx, query)
	if err != nil {
		return 0, err
	}
	// Candidates: no fiche choice, and a resolved value differing from off
	// (profiles are written compact by encoding/json, see encodeProfileJSON).
	sqlText := `SELECT id, COALESCE(profile_json, '') FROM employees
		WHERE COALESCE(profile_json, '') NOT LIKE '%"seniorityMode":%' AND `
	if off {
		sqlText += `COALESCE(profile_json, '') NOT LIKE '%"seniorityOff":true%'`
	} else {
		sqlText += `COALESCE(profile_json, '') LIKE '%"seniorityOff":true%'`
	}
	args := []any{}
	if len(ids) > 0 {
		sqlText += ` AND id IN (?` + strings.Repeat(",?", len(ids)-1) + `)`
		for _, id := range ids {
			args = append(args, strings.TrimSpace(id))
		}
	}
	rows, err := query.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return 0, fmt.Errorf("prime d'ancienneté: %w", err)
	}
	type change struct{ id, profile string }
	var changes []change
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			rows.Close()
			return 0, err
		}
		fields := map[string]json.RawMessage{}
		if strings.TrimSpace(raw) != "" {
			if json.Unmarshal([]byte(raw), &fields) != nil {
				continue // a damaged profile is left as it is
			}
		}
		if off {
			fields["seniorityOff"] = json.RawMessage("true")
		} else {
			delete(fields, "seniorityOff")
		}
		encoded, err := json.Marshal(fields)
		if err != nil {
			continue
		}
		changes = append(changes, change{id, string(encoded)})
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, c := range changes {
		if _, err := query.ExecContext(ctx, `UPDATE employees SET profile_json = ? WHERE id = ?`, c.profile, c.id); err != nil {
			return 0, fmt.Errorf("prime d'ancienneté: %w", err)
		}
	}
	return len(changes), nil
}

// applySeniorityDefault resolves the company setting into the profiles (one
// statement, in one transaction: a savepoint of ctx's when it has one) and,
// when one changed, marks the months in preparation (gross stored for the
// masse brute), recomputed once the outermost transaction has committed
// (afterCommit: never inside a sync apply). Closed months are not touched.
func (store *Store) applySeniorityDefault(ctx context.Context) error {
	return store.InTx(ctx, func(ctx context.Context) error {
		changed, err := reconcileSeniorityAll(ctx, store.q())
		if err != nil || changed == 0 {
			return err
		}
		if err := markDraftsStale(ctx, store.q()); err != nil {
			return err
		}
		afterCommit(ctx, store.refreshStaleDrafts)
		return nil
	})
}

// SeniorityOffEmployees lists the matricules whose prime d'ancienneté is set
// aside (fiche or company setting), limited to sites when given.
func (store *Store) SeniorityOffEmployees(ctx context.Context, sites []string) ([]string, error) {
	return store.profileFlagEmployees(ctx, sites, `%"seniorityOff":true%`)
}

// RestDayNoneEmployees lists the matricules whose rest day is « Aucun »
// (RestDayNone), limited to sites when given.
func (store *Store) RestDayNoneEmployees(ctx context.Context, sites []string) ([]string, error) {
	return store.profileFlagEmployees(ctx, sites, `%"restDay":"`+RestDayNone+`"%`)
}

// DailyEmployees lists the matricules paid by the day (fiche), limited to
// sites when given.
func (store *Store) DailyEmployees(ctx context.Context, sites []string) ([]string, error) {
	return store.profileFlagEmployees(ctx, sites, `%"dailyPaid":true%`)
}
