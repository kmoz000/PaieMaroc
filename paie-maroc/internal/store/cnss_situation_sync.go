package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// CNSSSituationRow is one situation chosen for a préétabli employee.
type CNSSSituationRow struct {
	Period string `json:"period"`
	CNSS   string `json:"cnss"`
	Code   string `json:"code"`
}

// AllCNSSSituations lists every situation chosen (group seed).
func (store *Store) AllCNSSSituations(ctx context.Context) ([]CNSSSituationRow, error) {
	rows, err := store.q().QueryContext(ctx, `SELECT period, cnss, code FROM cnss_situations ORDER BY period, cnss`)
	if err != nil {
		return nil, fmt.Errorf("situations CNSS: %w", err)
	}
	defer rows.Close()
	var out []CNSSSituationRow
	for rows.Next() {
		var row CNSSSituationRow
		if err := rows.Scan(&row.Period, &row.CNSS, &row.Code); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// EmployeeSiteByCNSS returns the site of the employee holding a CNSS number
// ("" when none here).
func (store *Store) EmployeeSiteByCNSS(ctx context.Context, number string) (string, error) {
	var site string
	err := store.q().QueryRowContext(ctx, `SELECT site_id FROM employees WHERE cnss = ? ORDER BY id LIMIT 1`, strings.TrimSpace(number)).Scan(&site)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return site, err
}
