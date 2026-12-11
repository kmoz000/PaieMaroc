package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

type LeaveRecord struct {
	ID           int64   `json:"id"`
	EmployeeID   string  `json:"employeeId"`
	EmployeeName string  `json:"employeeName"`
	LeaveType    string  `json:"leaveType"`
	StartDate    string  `json:"startDate"`
	EndDate      string  `json:"endDate"`
	Days         float64 `json:"days"`
	Status       string  `json:"status"`
	Note         string  `json:"note"`
	CreatedAt    string  `json:"createdAt"`
}

type LeaveInput struct {
	ID         int64   `json:"id"`
	EmployeeID string  `json:"employeeId"`
	LeaveType  string  `json:"leaveType"`
	StartDate  string  `json:"startDate"`
	EndDate    string  `json:"endDate"`
	Days       float64 `json:"days"`
	Status     string  `json:"status"`
	Note       string  `json:"note"`
}

type LeaveBalance struct {
	EmployeeID        string  `json:"employeeId"`
	HireDate          string  `json:"hireDate"`
	SeniorityYears    int     `json:"seniorityYears"`
	AnnualEntitlement float64 `json:"annualEntitlement"`
	AccruedDays       float64 `json:"accruedDays"`
	TakenPaidDays     float64 `json:"takenPaidDays"`
	RemainingDays     float64 `json:"remainingDays"`
}

func (store *Store) ListLeaves(ctx context.Context, employeeID string) ([]LeaveRecord, error) {
	query := `SELECT l.id, l.employee_id, TRIM(e.first_name || ' ' || e.last_name),
		l.leave_type, l.start_date, l.end_date, l.days, l.status, l.note, l.created_at
		FROM employee_leaves l
		JOIN employees e ON e.id = l.employee_id`
	args := []any{}
	if strings.TrimSpace(employeeID) != "" {
		query += ` WHERE l.employee_id = ?`
		args = append(args, strings.TrimSpace(employeeID))
	}
	query += ` ORDER BY l.start_date DESC, l.id DESC LIMIT 500`

	rows, err := store.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("lecture des congés: %w", err)
	}
	defer rows.Close()

	records := []LeaveRecord{}
	for rows.Next() {
		var rec LeaveRecord
		if err := rows.Scan(
			&rec.ID, &rec.EmployeeID, &rec.EmployeeName,
			&rec.LeaveType, &rec.StartDate, &rec.EndDate,
			&rec.Days, &rec.Status, &rec.Note, &rec.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("décodage congé: %w", err)
		}
		records = append(records, rec)
	}
	return records, rows.Err()
}

func (store *Store) SaveLeave(ctx context.Context, input LeaveInput) (LeaveRecord, error) {
	input.EmployeeID = strings.TrimSpace(input.EmployeeID)
	input.LeaveType = strings.TrimSpace(input.LeaveType)
	input.StartDate = strings.TrimSpace(input.StartDate)
	input.EndDate = strings.TrimSpace(input.EndDate)
	input.Status = strings.TrimSpace(input.Status)
	input.Note = strings.TrimSpace(input.Note)

	if input.EmployeeID == "" {
		return LeaveRecord{}, errors.New("employeeId: sélectionnez un salarié")
	}
	switch input.LeaveType {
	case "conge_paye", "maladie", "maternite", "exceptionnel", "sans_solde":
	default:
		return LeaveRecord{}, errors.New("leaveType: type de congé invalide")
	}
	start, err := time.Parse("2006-01-02", input.StartDate)
	if err != nil {
		return LeaveRecord{}, errors.New("startDate: date de début invalide (AAAA-MM-JJ)")
	}
	end, err := time.Parse("2006-01-02", input.EndDate)
	if err != nil {
		return LeaveRecord{}, errors.New("endDate: date de fin invalide (AAAA-MM-JJ)")
	}
	if end.Before(start) {
		return LeaveRecord{}, errors.New("endDate: la date de fin doit être postérieure au début")
	}
	if input.Days <= 0 || input.Days > 365 {
		return LeaveRecord{}, errors.New("days: le nombre de jours doit être supérieur à 0")
	}
	if calendarDays := int(end.Sub(start).Hours()/24) + 1; input.Days > float64(calendarDays) {
		return LeaveRecord{}, fmt.Errorf("days: %v jour(s) ne tiennent pas entre le %s et le %s (%d jour(s) calendaires)",
			input.Days, input.StartDate, input.EndDate, calendarDays)
	}
	if input.Status == "" {
		input.Status = "approved"
	}
	switch input.Status {
	case "pending", "approved", "rejected":
	default:
		return LeaveRecord{}, errors.New("status: statut invalide")
	}
	if input.Status != "rejected" {
		var overlapping int
		if err := store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM employee_leaves
			WHERE employee_id = ? AND id <> ? AND status <> 'rejected' AND start_date <= ? AND end_date >= ?`,
			input.EmployeeID, input.ID, input.EndDate, input.StartDate).Scan(&overlapping); err != nil {
			return LeaveRecord{}, fmt.Errorf("contrôle des chevauchements: %w", err)
		}
		if overlapping > 0 {
			return LeaveRecord{}, errors.New("startDate: ce congé chevauche une absence déjà enregistrée pour ce salarié")
		}
	}

	if input.ID == 0 {
		res, err := store.db.ExecContext(ctx, `INSERT INTO employee_leaves (
			employee_id, leave_type, start_date, end_date, days, status, note
		) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			input.EmployeeID, input.LeaveType, input.StartDate, input.EndDate, input.Days, input.Status, input.Note)
		if err != nil {
			return LeaveRecord{}, fmt.Errorf("enregistrement congé: %w", err)
		}
		id, _ := res.LastInsertId()
		input.ID = id
	} else {
		res, err := store.db.ExecContext(ctx, `UPDATE employee_leaves
			SET leave_type=?, start_date=?, end_date=?, days=?, status=?, note=?
			WHERE id=? AND employee_id=?`,
			input.LeaveType, input.StartDate, input.EndDate, input.Days, input.Status, input.Note, input.ID, input.EmployeeID)
		if err != nil {
			return LeaveRecord{}, fmt.Errorf("mise à jour congé: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return LeaveRecord{}, errors.New("congé introuvable")
		}
	}

	var rec LeaveRecord
	err = store.db.QueryRowContext(ctx, `SELECT l.id, l.employee_id, TRIM(e.first_name || ' ' || e.last_name),
		l.leave_type, l.start_date, l.end_date, l.days, l.status, l.note, l.created_at
		FROM employee_leaves l JOIN employees e ON e.id = l.employee_id WHERE l.id = ?`, input.ID).
		Scan(&rec.ID, &rec.EmployeeID, &rec.EmployeeName, &rec.LeaveType, &rec.StartDate,
			&rec.EndDate, &rec.Days, &rec.Status, &rec.Note, &rec.CreatedAt)
	if err != nil {
		return LeaveRecord{}, fmt.Errorf("lecture congé enregistré: %w", err)
	}
	return rec, nil
}

func (store *Store) DeleteLeave(ctx context.Context, id int64) error {
	if id <= 0 {
		return errors.New("identifiant de congé invalide")
	}
	if _, err := store.db.ExecContext(ctx, `DELETE FROM employee_leaves WHERE id = ?`, id); err != nil {
		return fmt.Errorf("suppression congé: %w", err)
	}
	return nil
}

func (store *Store) GetLeaveBalance(ctx context.Context, employeeID, refDate string) (LeaveBalance, error) {
	employeeID = strings.TrimSpace(employeeID)
	if employeeID == "" {
		return LeaveBalance{}, errors.New("employeeId: matricule requis")
	}
	if strings.TrimSpace(refDate) == "" {
		refDate = time.Now().Format("2006-01-02")
	}
	var hireDate string
	if err := store.db.QueryRowContext(ctx, `SELECT hire_date FROM employees WHERE id = ?`, employeeID).Scan(&hireDate); err != nil {
		return LeaveBalance{}, fmt.Errorf("salarié introuvable: %w", err)
	}
	years := payroll.SeniorityYears(hireDate, refDate)
	annual := payroll.AnnualLeaveEntitlementDays(years)

	// Accrued days in current reference year (1.5 days/month + seniority pro-rata, or from hire date).
	ref, err := time.Parse("2006-01-02", refDate)
	if err != nil {
		ref = time.Now()
	}
	monthsWorked := float64(ref.Month())
	if hire, err := time.Parse("2006-01-02", hireDate); err == nil && hire.Year() == ref.Year() && !hire.After(ref) {
		monthsWorked = float64(ref.Month()-hire.Month()) + 1
	} else if hire, err := time.Parse("2006-01-02", hireDate); err == nil && hire.After(ref) {
		monthsWorked = 0
	}
	accrued := (annual / 12.0) * monthsWorked

	yearPrefix := fmt.Sprintf("%04d-%%", ref.Year())
	var taken float64
	if err := store.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(days), 0)
		FROM employee_leaves
		WHERE employee_id = ? AND leave_type = 'conge_paye' AND status = 'approved' AND start_date LIKE ?`,
		employeeID, yearPrefix).Scan(&taken); err != nil {
		return LeaveBalance{}, fmt.Errorf("calcul congés pris: %w", err)
	}

	return LeaveBalance{
		EmployeeID:        employeeID,
		HireDate:          hireDate,
		SeniorityYears:    years,
		AnnualEntitlement: annual,
		AccruedDays:       float64(int(accrued*10+0.5)) / 10,
		TakenPaidDays:     taken,
		RemainingDays:     float64(int((accrued-taken)*10+0.5)) / 10,
	}, nil
}
