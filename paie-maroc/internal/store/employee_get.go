package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// ErrEmployeeNotFound: no employee with that matricule here (a definite
// not-found, unlike a database error).
var ErrEmployeeNotFound = errors.New("salarié introuvable")

// GetEmployee returns one master employee record.
func (store *Store) GetEmployee(ctx context.Context, id string) (payroll.Employee, error) {
	var e payroll.Employee
	var profileJSON string
	err := store.q().QueryRowContext(ctx, `SELECT id, first_name, last_name, cin, cnss, rib, days_worked, dependants,
		gross_centimes, exempt_centimes, advance_centimes, hire_date, job_title, site_id, profile_json
		FROM employees WHERE id = ?`, id).Scan(&e.ID, &e.FirstName, &e.LastName, &e.CIN, &e.CNSS, &e.RIB,
		&e.DaysWorked, &e.Dependants, &e.GrossCentimes, &e.ExemptCentimes, &e.AdvanceCentimes,
		&e.HireDate, &e.JobTitle, &e.SiteID, &profileJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return payroll.Employee{}, ErrEmployeeNotFound
	}
	if err != nil {
		return payroll.Employee{}, fmt.Errorf("lecture salarié: %w", err)
	}
	applyProfileJSON(&e, profileJSON)
	return e, nil
}
