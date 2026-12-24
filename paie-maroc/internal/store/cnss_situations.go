package store

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/cnss"
)

// cnss_situations: the e-BDS situation code (SO, CS…) chosen for a préétabli
// employee the payroll cannot declare, per period and CNSS number. The BDS
// then writes its B02 line with 0 jour / 0 salaire and that code.
var cnssSituationSchemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS cnss_situations (
		period TEXT NOT NULL,
		cnss TEXT NOT NULL,
		code TEXT NOT NULL,
		updated_at TEXT NOT NULL DEFAULT paie_now(),
		PRIMARY KEY (period, cnss)
	)`,
}

var cnssNumberPattern = regexp.MustCompile(`^[0-9]{9}$`)

// CNSSSituations returns the codes chosen for period, by CNSS number.
func (store *Store) CNSSSituations(ctx context.Context, period string) (map[string]string, error) {
	period = strings.TrimSpace(period)
	if !periodPattern.MatchString(period) {
		return nil, errors.New("la période doit respecter AAAA-MM")
	}
	rows, err := store.q().QueryContext(ctx, `SELECT cnss, code FROM cnss_situations WHERE period = ?`, period)
	if err != nil {
		return nil, fmt.Errorf("situations CNSS: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var number, code string
		if err := rows.Scan(&number, &code); err != nil {
			return nil, err
		}
		out[number] = code
	}
	return out, rows.Err()
}

// SaveCNSSSituation stores the code chosen for an employee of the préétabli
// of period; an empty code removes the choice (the line is left out again).
func (store *Store) SaveCNSSSituation(ctx context.Context, period, number, code string) error {
	period, number, code = strings.TrimSpace(period), strings.TrimSpace(number), strings.ToUpper(strings.TrimSpace(code))
	if !periodPattern.MatchString(period) {
		return errors.New("la période doit respecter AAAA-MM")
	}
	if !cnssNumberPattern.MatchString(number) {
		return errors.New("cnss: numéro CNSS du préétabli invalide (9 chiffres)")
	}
	if code == "" {
		_, err := store.q().ExecContext(ctx, `DELETE FROM cnss_situations WHERE period = ? AND cnss = ?`, period, number)
		return err
	}
	if !cnss.ValidSituationCode(code) {
		return fmt.Errorf("situation: code %q inconnu de l'e-BDS", code)
	}
	_, err := store.q().ExecContext(ctx, `INSERT INTO cnss_situations (period, cnss, code) VALUES (?, ?, ?)
		ON CONFLICT (period, cnss) DO UPDATE SET code = excluded.code, updated_at = paie_now()`, period, number, code)
	return err
}
