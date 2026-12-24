package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/demo"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// YearMonthFacts describes one simulated month after its closing.
type YearMonthFacts struct {
	Period       string `json:"period"`
	Headcount    int    `json:"headcount"`
	Hires        int    `json:"hires"`
	Exits        int    `json:"exits"`
	NavetteCells int    `json:"navetteCells"`
	Absentees    int    `json:"absentees"`
	Snapshots    int    `json:"snapshots"`
	// Totals computed right after closing, to check later that closed months never move.
	GrossCentimes     int64 `json:"grossCentimes"`
	NetCentimes       int64 `json:"netCentimes"`
	IncomeTaxCentimes int64 `json:"incomeTaxCentimes"`
}

// YearSimulationResult summarizes LoadYearSimulation.
type YearSimulationResult struct {
	Year      int              `json:"year"`
	Employees int              `json:"employees"`
	Hires     int              `json:"hires"`
	Exits     int              `json:"exits"`
	Leaves    int              `json:"leaves"`
	Months    []YearMonthFacts `json:"months"`
}

// LoadYearSimulation fills an EMPTY database with the one-year simulation of
// demo.NewYearPlan: every month is created (copied from the previous one), each
// paid employee is saved with the month's inputs, absences go through the
// navette (ApplyNavetteToPeriod), and the month is closed with its snapshots,
// in order, January to December.
func (store *Store) LoadYearSimulation(ctx context.Context, year int) (YearSimulationResult, error) {
	result := YearSimulationResult{Year: year}
	if year < 2000 || year > 2099 {
		return result, fmt.Errorf("année invalide: %d", year)
	}
	var existing int
	if err := store.q().QueryRowContext(ctx, `SELECT COUNT(*) FROM employees`).Scan(&existing); err != nil {
		return result, err
	}
	if existing > 0 {
		return result, errors.New("des salariés existent déjà : la simulation annuelle ne s'installe que sur une base vide")
	}
	company := demo.YearCompany()
	if _, err := store.SaveCompanySettings(ctx, CompanySettings{
		Name: company.Name, Address: company.Address, City: company.City, ICE: company.ICE, IF: company.IF,
		RC: company.RC, Patente: company.Patente, AffiliateCNSS: company.AffiliateCNSS, RIB: company.RIB,
		BankName: company.BankName, Participant: company.Participant, Sage: exporter.DefaultSageConfig(),
	}); err != nil {
		return result, err
	}
	for i, site := range demo.YearSites {
		if _, err := store.SaveSite(ctx, Site{ID: site.ID, Name: site.Name, Address: site.City,
			CNSSAffiliate: company.AffiliateCNSS, RIB: company.RIB, IsLocal: i == 0, Enabled: true}); err != nil {
			return result, fmt.Errorf("site %s: %w", site.ID, err)
		}
	}
	plan := demo.NewYearPlan(year)
	for m := 1; m <= 12; m++ {
		period := plan.Period(m)
		facts := YearMonthFacts{Period: period}
		for _, hire := range plan.Hires(m) {
			if err := store.Upsert(ctx, hire); err != nil {
				return result, fmt.Errorf("embauche %s: %w", hire.ID, err)
			}
			result.Employees++
			if m > 1 || strings.HasPrefix(hire.HireDate, fmt.Sprint(year)) {
				facts.Hires++
			}
		}
		input := CreatePeriodInput{Period: period}
		if m > 1 {
			input.CopyFrom = plan.Period(m - 1)
		}
		if _, err := store.CreatePeriod(ctx, input); err != nil {
			return result, fmt.Errorf("période %s: %w", period, err)
		}
		if err := store.dropLeaversFromDraft(ctx, period, plan.Gone(m)); err != nil {
			return result, err
		}
		lines := plan.Month(m)
		for _, line := range lines {
			line.Employee.Items = payroll.WithSeniorityFlags(line.Employee.Items, true) // seeded by this version
			if err := store.SavePeriodEmployee(ctx, period, line.Employee); err != nil {
				return result, fmt.Errorf("paie %s %s: %w", period, line.Employee.ID, err)
			}
			if line.Leaving {
				facts.Exits++
			}
		}
		// Navette: the absentees' month is filled (P / REPO), their absence codes
		// written, then the paid days are applied to the draft month.
		for _, line := range lines {
			if len(line.Absences) == 0 {
				continue
			}
			e := line.Employee
			filled, err := store.FillNavetteDefaults(ctx, e.SiteID, period, e.ID)
			if err != nil {
				return result, fmt.Errorf("navette %s %s: %w", period, e.ID, err)
			}
			facts.NavetteCells += filled
			facts.Absentees++
			for _, absence := range line.Absences {
				entries := make([]NavetteEntry, 0, len(absence.Days))
				for _, day := range absence.Days {
					entries = append(entries, NavetteEntry{SiteID: e.SiteID, Month: period, EmployeeID: e.ID, Day: day, Code: absence.Code})
				}
				if _, err := store.SaveNavetteBulk(ctx, e.SiteID, period, entries); err != nil {
					return result, fmt.Errorf("navette %s %s: %w", period, e.ID, err)
				}
				if absence.LeaveType == "" {
					continue
				}
				first, last := absence.Days[0], absence.Days[len(absence.Days)-1]
				if _, err := store.SaveLeave(ctx, LeaveInput{
					EmployeeID: e.ID, LeaveType: absence.LeaveType,
					StartDate: fmt.Sprintf("%s-%02d", period, first), EndDate: fmt.Sprintf("%s-%02d", period, last),
					Days: float64(len(absence.Days)), Status: "approved", Note: "Simulation annuelle (navette)",
				}); err != nil {
					return result, fmt.Errorf("congé %s %s: %w", period, e.ID, err)
				}
				result.Leaves++
			}
		}
		if facts.Absentees > 0 {
			if _, err := store.ApplyNavetteToPeriod(ctx, "", period); err != nil {
				return result, fmt.Errorf("navette → paie %s: %w", period, err)
			}
		}
		if err := store.ClosePeriod(ctx, period); err != nil {
			return result, fmt.Errorf("clôture %s: %w", period, err)
		}
		if err := store.q().QueryRowContext(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE snapshot_json <> '')
			FROM payroll_entries WHERE period = ?`, period).Scan(&facts.Headcount, &facts.Snapshots); err != nil {
			return result, err
		}
		closed := []payroll.Employee{}
		if err := store.WalkPeriodEmployees(ctx, period, func(e payroll.Employee) error {
			closed = append(closed, e)
			return nil
		}); err != nil {
			return result, err
		}
		batch, issues := payroll.CalculateBatch(closed)
		if len(issues) > 0 {
			return result, fmt.Errorf("paie %s %s: %s", period, issues[0].EmployeeID, issues[0].Message)
		}
		facts.GrossCentimes, facts.NetCentimes, facts.IncomeTaxCentimes = batch.GrossTotalCentimes, batch.NetTotalCentimes, batch.IncomeTaxTotal
		result.Hires += facts.Hires
		result.Exits += facts.Exits
		result.Months = append(result.Months, facts)
	}
	return result, nil
}

// dropLeaversFromDraft removes, from a draft month just created, the entries of
// employees who left before it. The application has no exit date: CreatePeriod
// gives an entry to every employee of the master file and an employee with
// payroll history cannot be deleted, so the simulation does what an operator
// would otherwise have to do by hand for each leaver.
func (store *Store) dropLeaversFromDraft(ctx context.Context, period string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := requireDraftPeriod(ctx, tx, period); err != nil {
		return err
	}
	args := []any{period}
	for _, id := range ids {
		args = append(args, id)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM payroll_entries WHERE period = ? AND employee_id IN (?`+
		strings.Repeat(",?", len(ids)-1)+`)`, args...); err != nil {
		return fmt.Errorf("sortie des salariés partis (%s): %w", period, err)
	}
	return tx.Commit()
}
