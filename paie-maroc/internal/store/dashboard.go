package store

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// PeriodTrend summarizes one payroll month for charts.
type PeriodTrend struct {
	Period          string `json:"period"`
	Status          string `json:"status"`
	Headcount       int    `json:"headcount"`
	Gross           int64  `json:"gross"`
	Net             int64  `json:"net"`
	IncomeTax       int64  `json:"incomeTax"`
	EmployeeSocial  int64  `json:"employeeSocial"`
	EmployerCharges int64  `json:"employerCharges"`
	EmployerCost    int64  `json:"employerCost"`
	Overtime        int64  `json:"overtime"`
	Advances        int64  `json:"advances"`
	Errors          int    `json:"errors"`
}

// Bucket is one category of a distribution.
type Bucket struct {
	Label string `json:"label"`
	Count int    `json:"count"`
	Gross int64  `json:"gross"`
}

// Dashboard aggregates workforce and payroll indicators.
type Dashboard struct {
	GeneratedAt     string        `json:"generatedAt"`
	Headcount       int           `json:"headcount"`
	AverageGross    int64         `json:"averageGross"`
	MedianGross     int64         `json:"medianGross"`
	Trend           []PeriodTrend `json:"trend"`
	BySite          []Bucket      `json:"bySite"`
	ByDepartment    []Bucket      `json:"byDepartment"`
	ByContract      []Bucket      `json:"byContract"`
	ByGender        []Bucket      `json:"byGender"`
	ByAge           []Bucket      `json:"byAge"`
	BySeniority     []Bucket      `json:"bySeniority"`
	BySalaryBand    []Bucket      `json:"bySalaryBand"`
	MissingCNSS     int           `json:"missingCnss"`
	MissingBirth    int           `json:"missingBirthDate"`
	MissingHireDate int           `json:"missingHireDate"`
	LeaveDaysYear   float64       `json:"leaveDaysYear"`
}

func (store *Store) walkMasterEmployees(ctx context.Context, yield func(payroll.Employee) error) error {
	rows, err := store.q().QueryContext(ctx, `SELECT id, first_name, last_name, cin, cnss, rib, days_worked, dependants,
		gross_centimes, exempt_centimes, advance_centimes, hire_date, job_title, site_id, profile_json
		FROM employees ORDER BY id`)
	if err != nil {
		return fmt.Errorf("lecture salariés: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var e payroll.Employee
		var profileJSON string
		if err := rows.Scan(&e.ID, &e.FirstName, &e.LastName, &e.CIN, &e.CNSS, &e.RIB, &e.DaysWorked, &e.Dependants,
			&e.GrossCentimes, &e.ExemptCentimes, &e.AdvanceCentimes, &e.HireDate, &e.JobTitle, &e.SiteID, &profileJSON); err != nil {
			return fmt.Errorf("décodage salarié: %w", err)
		}
		applyProfileJSON(&e, profileJSON)
		if err := yield(e); err != nil {
			return err
		}
	}
	return rows.Err()
}

type bucketSet struct {
	order []string
	items map[string]*Bucket
}

func newBucketSet(order ...string) *bucketSet {
	set := &bucketSet{items: map[string]*Bucket{}}
	for _, label := range order {
		set.add(label, 0, false)
	}
	return set
}

func (set *bucketSet) add(label string, gross int64, count bool) {
	if strings.TrimSpace(label) == "" {
		label = "Non renseigné"
	}
	bucket, ok := set.items[label]
	if !ok {
		bucket = &Bucket{Label: label}
		set.items[label] = bucket
		set.order = append(set.order, label)
	}
	if count {
		bucket.Count++
		bucket.Gross += gross
	}
}

func (set *bucketSet) list(sortByCount bool) []Bucket {
	out := make([]Bucket, 0, len(set.order))
	for _, label := range set.order {
		out = append(out, *set.items[label])
	}
	if sortByCount {
		sort.SliceStable(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	}
	return out
}

func yearsBetween(from string, ref time.Time) (int, bool) {
	t, err := time.Parse("2006-01-02", strings.TrimSpace(from))
	if err != nil {
		return 0, false
	}
	return payroll.SeniorityYears(t.Format("2006-01-02"), ref.Format("2006-01-02")), true
}

// Dashboard computes workforce distributions and the last `months` payroll trends.
func (store *Store) Dashboard(ctx context.Context, months int) (Dashboard, error) {
	if months <= 0 || months > 36 {
		months = 12
	}
	now := time.Now()
	result := Dashboard{GeneratedAt: now.Format(time.RFC3339)}
	sites := newBucketSet()
	departments := newBucketSet()
	contracts := newBucketSet()
	genders := newBucketSet()
	ages := newBucketSet("< 25 ans", "25-34 ans", "35-44 ans", "45-54 ans", "55 ans et +", "Non renseigné")
	seniority := newBucketSet("< 2 ans", "2-4 ans", "5-11 ans", "12-19 ans", "20 ans et +", "Non renseigné")
	bands := newBucketSet("< 3 500", "3 500-5 999", "6 000-9 999", "10 000-19 999", "≥ 20 000")
	grosses := []int64{}

	err := store.walkMasterEmployees(ctx, func(e payroll.Employee) error {
		gross := e.GrossCentimes
		if e.BaseSalaryCentimes > 0 {
			gross = e.BaseSalaryCentimes
		}
		result.Headcount++
		grosses = append(grosses, gross)
		sites.add(e.SiteID, gross, true)
		departments.add(e.Department, gross, true)
		contracts.add(strings.ToUpper(e.ContractType), gross, true)
		switch strings.ToUpper(strings.TrimSpace(e.Gender)) {
		case "F":
			genders.add("Femmes", gross, true)
		case "M", "H":
			genders.add("Hommes", gross, true)
		default:
			genders.add("", gross, true)
		}
		if age, ok := yearsBetween(e.BirthDate, now); ok {
			switch {
			case age < 25:
				ages.add("< 25 ans", gross, true)
			case age < 35:
				ages.add("25-34 ans", gross, true)
			case age < 45:
				ages.add("35-44 ans", gross, true)
			case age < 55:
				ages.add("45-54 ans", gross, true)
			default:
				ages.add("55 ans et +", gross, true)
			}
		} else {
			ages.add("Non renseigné", gross, true)
			result.MissingBirth++
		}
		if years, ok := yearsBetween(e.HireDate, now); ok {
			switch {
			case years < 2:
				seniority.add("< 2 ans", gross, true)
			case years < 5:
				seniority.add("2-4 ans", gross, true)
			case years < 12:
				seniority.add("5-11 ans", gross, true)
			case years < 20:
				seniority.add("12-19 ans", gross, true)
			default:
				seniority.add("20 ans et +", gross, true)
			}
		} else {
			seniority.add("Non renseigné", gross, true)
			result.MissingHireDate++
		}
		switch mad := gross / 100; {
		case mad < 3_500:
			bands.add("< 3 500", gross, true)
		case mad < 6_000:
			bands.add("3 500-5 999", gross, true)
		case mad < 10_000:
			bands.add("6 000-9 999", gross, true)
		case mad < 20_000:
			bands.add("10 000-19 999", gross, true)
		default:
			bands.add("≥ 20 000", gross, true)
		}
		if strings.TrimSpace(e.CNSS) == "" {
			result.MissingCNSS++
		}
		return nil
	})
	if err != nil {
		return Dashboard{}, err
	}
	if len(grosses) > 0 {
		var sum int64
		for _, g := range grosses {
			sum += g
		}
		result.AverageGross = sum / int64(len(grosses))
		sort.Slice(grosses, func(i, j int) bool { return grosses[i] < grosses[j] })
		result.MedianGross = grosses[len(grosses)/2]
	}
	result.BySite = sites.list(true)
	result.ByDepartment = departments.list(true)
	result.ByContract = contracts.list(true)
	result.ByGender = genders.list(true)
	result.ByAge = ages.list(false)
	result.BySeniority = seniority.list(false)
	result.BySalaryBand = bands.list(false)

	trend, err := store.periodTrends(ctx, months)
	if err != nil {
		return Dashboard{}, err
	}
	result.Trend = trend

	year := now.Format("2006")
	_ = store.q().QueryRowContext(ctx, `SELECT COALESCE(SUM(days), 0) FROM employee_leaves WHERE substr(start_date, 1, 4) = ?`, year).
		Scan(&result.LeaveDaysYear)
	return result, nil
}

// periodTrends summarizes the last `months` payroll months (oldest first).
// Frozen entries (closed months) are summed from their calc_* cache in SQL;
// the others are decoded and calculated as WalkPeriodEmployees would.
func (store *Store) periodTrends(ctx context.Context, months int) ([]PeriodTrend, error) {
	rows, err := store.q().QueryContext(ctx, `SELECT period, status FROM payroll_periods ORDER BY period DESC LIMIT ?`, months)
	if err != nil {
		return nil, fmt.Errorf("lecture des périodes: %w", err)
	}
	var trends []PeriodTrend
	for rows.Next() {
		var trend PeriodTrend
		if err := rows.Scan(&trend.Period, &trend.Status); err != nil {
			rows.Close()
			return nil, fmt.Errorf("décodage période: %w", err)
		}
		trends = append(trends, trend)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if len(trends) == 0 {
		return nil, nil
	}
	slices.Reverse(trends)
	index := make(map[string]*PeriodTrend, len(trends))
	for i := range trends {
		index[trends[i].Period] = &trends[i]
	}
	first := trends[0].Period
	cached, err := store.q().QueryContext(ctx, `SELECT pe.period,
		COUNT(*) FILTER (WHERE pe.calc_ok = 1), COUNT(*) FILTER (WHERE pe.calc_ok <> 1),
		COALESCE(SUM(pe.calc_gross) FILTER (WHERE pe.calc_ok = 1), 0),
		COALESCE(SUM(pe.calc_net) FILTER (WHERE pe.calc_ok = 1), 0),
		COALESCE(SUM(pe.calc_income_tax) FILTER (WHERE pe.calc_ok = 1), 0),
		COALESCE(SUM(pe.calc_employee_social) FILTER (WHERE pe.calc_ok = 1), 0),
		COALESCE(SUM(pe.calc_employer_cost) FILTER (WHERE pe.calc_ok = 1), 0),
		COALESCE(SUM(pe.calc_overtime) FILTER (WHERE pe.calc_ok = 1), 0),
		COALESCE(SUM(pe.calc_advance) FILTER (WHERE pe.calc_ok = 1), 0)
		FROM `+periodEmployeeFrom+`
		WHERE `+periodEmployeeHeld+` AND pe.calc_rev = ? AND pe.period >= ? GROUP BY pe.period`, calcRev, first)
	if err != nil {
		return nil, fmt.Errorf("tendances de paie: %w", err)
	}
	for cached.Next() {
		var period string
		var headcount, errorCount int
		var gross, net, incomeTax, social, cost, overtime, advances int64
		if err := cached.Scan(&period, &headcount, &errorCount, &gross, &net, &incomeTax, &social, &cost, &overtime, &advances); err != nil {
			cached.Close()
			return nil, fmt.Errorf("tendances de paie: %w", err)
		}
		trend := index[period]
		if trend == nil {
			continue
		}
		trend.Headcount += headcount
		trend.Errors += errorCount
		trend.Gross += gross
		trend.Net += net
		trend.IncomeTax += incomeTax
		trend.EmployeeSocial += social
		trend.EmployerCharges += cost - gross
		trend.EmployerCost += cost
		trend.Overtime += overtime
		trend.Advances += advances
	}
	if err := cached.Close(); err != nil {
		return nil, fmt.Errorf("tendances de paie: %w", err)
	}
	var fresh []entryCalc
	err = store.walkUncachedResults(ctx, ` AND pe.period >= ?`, []any{calcRev, first}, true,
		func(entry uncachedEntry) {
			trend := index[entry.period]
			if trend == nil {
				return
			}
			calc := entry.live.calc
			if entry.frozen {
				calc = frozenCalc(entry.employee, entry.period, entry.snapshotJSON)
				fresh = append(fresh, calc)
			}
			if !calc.ok {
				trend.Errors++
				return
			}
			trend.Headcount++
			trend.Gross += calc.gross
			trend.Net += calc.net
			trend.IncomeTax += calc.incomeTax
			trend.EmployeeSocial += calc.employeeSocial
			trend.EmployerCharges += calc.employerCost - calc.gross
			trend.EmployerCost += calc.employerCost
			trend.Overtime += calc.ovt
			trend.Advances += calc.advance
		})
	if err != nil {
		return nil, fmt.Errorf("tendances de paie: %w", err)
	}
	store.storeCalcCache(ctx, fresh)
	return trends, nil
}

// Cumuls are the year-to-date totals printed on the payslip ("Année").
type Cumuls struct {
	Year           string `json:"year"`
	Months         int    `json:"months"`
	Gross          int64  `json:"gross"`
	NetTaxable     int64  `json:"netTaxable"`
	EmployeeSocial int64  `json:"employeeSocial"`
	CNSSBase       int64  `json:"cnssBase"`
	IncomeTax      int64  `json:"incomeTax"`
	FamilyRelief   int64  `json:"familyRelief"`
	// DaysWorked: days to the half day (summed in half-days: exact).
	DaysWorked      float64 `json:"daysWorked"`
	NetPay          int64   `json:"netPay"`
	EmployerCharges int64   `json:"employerCharges"`
}

// EmployeeCumuls sums every payroll month of the same calendar year up to and including period.
func (store *Store) EmployeeCumuls(ctx context.Context, period, employeeID string) (Cumuls, error) {
	if len(period) != 7 {
		return Cumuls{}, fmt.Errorf("période invalide: %q", period)
	}
	cumuls := Cumuls{Year: period[:4]}
	halves := 0
	// The matricule a line of period was issued with may be renumbered
	// since: the cumuls are those of its person (a detached line: its own).
	owner, filter, err := periodLineOwnerOf(ctx, store.q(), period, employeeID)
	if err != nil {
		return Cumuls{}, err
	}
	rows, err := store.q().QueryContext(ctx, `SELECT pe.period, `+periodEmployeeColumns+`
		FROM `+periodEmployeeFrom+`
		WHERE `+periodEmployeeHeld+` AND `+filter+` AND pe.period >= ? AND pe.period <= ? ORDER BY pe.period`,
		owner, cumuls.Year+"-01", period)
	if err != nil {
		return Cumuls{}, fmt.Errorf("lecture cumuls: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var e payroll.Employee
		var entryPeriod, profileJSON, variablesJSON, snapshotJSON string
		if err := rows.Scan(&entryPeriod, &e.ID, &e.FirstName, &e.LastName, &e.CIN, &e.CNSS, &e.RIB,
			&e.DaysWorked, &e.Dependants, &e.GrossCentimes, &e.ExemptCentimes, &e.AdvanceCentimes,
			&e.HireDate, &e.JobTitle, &e.SiteID, &profileJSON, &variablesJSON, &snapshotJSON); err != nil {
			return Cumuls{}, fmt.Errorf("décodage cumuls: %w", err)
		}
		decodePeriodEmployee(&e, entryPeriod, profileJSON, variablesJSON, snapshotJSON)
		row, err := payroll.Calculate(e)
		if err != nil {
			continue
		}
		cumuls.Months++
		cumuls.Gross += row.Employee.GrossCentimes
		cumuls.NetTaxable += row.NetTaxable
		cumuls.EmployeeSocial += row.EmployeeCNSS + row.EmployeeAMO + row.EmployeeCIMR + row.MutuelleEmployee
		cumuls.CNSSBase += min(row.TaxableGross, cnssCeiling(entryPeriod))
		cumuls.IncomeTax += row.IncomeTax
		cumuls.FamilyRelief += row.FamilyRelief
		halves += row.Employee.DaysWorkedHalves()
		cumuls.DaysWorked = float64(halves) / 2
		cumuls.NetPay += row.NetPay
		cumuls.EmployerCharges += row.EmployerCost - row.Employee.GrossCentimes
	}
	return cumuls, rows.Err()
}

// AnnualRow is one employee's yearly totals (basis of the état 9421 / SIMPL-IR declaration).
type AnnualRow struct {
	EmployeeID string `json:"employeeId"`
	LastName   string `json:"lastName"`
	FirstName  string `json:"firstName"`
	CIN        string `json:"cin"`
	CNSS       string `json:"cnss"`
	Address    string `json:"address"`
	Cumuls
	Exempt              int64 `json:"exempt"`
	ProfessionalExpense int64 `json:"professionalExpense"`
}

// AnnualSummary aggregates the CLOSED payroll months of a year per employee: the
// état 9421 declares salaries actually paid, and closing guarantees every row computes.
func (store *Store) AnnualSummary(ctx context.Context, year string) ([]AnnualRow, error) {
	if len(year) != 4 {
		return nil, fmt.Errorf("année invalide: %q", year)
	}
	// One person = one line under the matricule they hold now (a line
	// issued under a matricule renumbered since follows its person).
	rows, err := store.q().QueryContext(ctx, `SELECT pe.period, `+periodLineOwner+`, `+periodEmployeeColumns+`
		FROM `+periodEmployeeFrom+`
		JOIN payroll_periods pp ON pp.period = pe.period AND pp.status = 'closed'
		WHERE `+periodEmployeeHeld+` AND pe.period >= ? AND pe.period <= ?
		ORDER BY `+periodLineOwner+` = '', `+periodLineOwner+`, pe.employee_id, pe.period`, year+"-01", year+"-12")
	if err != nil {
		return nil, fmt.Errorf("lecture état annuel: %w", err)
	}
	defer rows.Close()
	out := []AnnualRow{}
	index := map[string]int{}
	halves := map[string]int{}
	for rows.Next() {
		var e payroll.Employee
		var entryPeriod, owner, profileJSON, variablesJSON, snapshotJSON string
		if err := rows.Scan(&entryPeriod, &owner, &e.ID, &e.FirstName, &e.LastName, &e.CIN, &e.CNSS, &e.RIB,
			&e.DaysWorked, &e.Dependants, &e.GrossCentimes, &e.ExemptCentimes, &e.AdvanceCentimes,
			&e.HireDate, &e.JobTitle, &e.SiteID, &profileJSON, &variablesJSON, &snapshotJSON); err != nil {
			return nil, fmt.Errorf("décodage état annuel: %w", err)
		}
		decodePeriodEmployee(&e, entryPeriod, profileJSON, variablesJSON, snapshotJSON)
		result, err := payroll.Calculate(e)
		if err != nil {
			return nil, fmt.Errorf("calcul %s %s: %w", e.ID, entryPeriod, err)
		}
		// A detached line (its matricule now held by someone else) stays
		// on its own, never merged with the current holder.
		key, shown := owner, owner
		if owner == "" {
			key, shown = "\x00"+e.ID, e.ID
		}
		i, ok := index[key]
		if !ok {
			i = len(out)
			index[key] = i
			out = append(out, AnnualRow{EmployeeID: shown, LastName: e.LastName, FirstName: e.FirstName,
				CIN: e.CIN, CNSS: e.CNSS, Address: e.Address, Cumuls: Cumuls{Year: year}})
		}
		row := &out[i]
		row.Months++
		row.Gross += result.Employee.GrossCentimes
		row.Exempt += result.Employee.ExemptCentimes
		row.NetTaxable += result.NetTaxable
		row.EmployeeSocial += result.EmployeeCNSS + result.EmployeeAMO + result.EmployeeCIMR + result.MutuelleEmployee
		row.CNSSBase += min(result.TaxableGross, cnssCeiling(entryPeriod))
		row.ProfessionalExpense += result.ProfessionalExpense
		row.IncomeTax += result.IncomeTax
		row.FamilyRelief += result.FamilyRelief
		halves[key] += result.Employee.DaysWorkedHalves()
		row.DaysWorked = float64(halves[key]) / 2
		row.NetPay += result.NetPay
		row.EmployerCharges += result.EmployerCost - result.Employee.GrossCentimes
	}
	return out, rows.Err()
}

// cnssCeiling is the CNSS monthly ceiling of the rules in force for period
// (from the versioned rules files, never hard-coded).
func cnssCeiling(period string) int64 {
	rules, _ := payroll.RulesFor(period)
	if rules.CNSS.MonthlyCeilingCentimes <= 0 {
		return 600_000 // 6 000 MAD, the ceiling since 2002
	}
	return rules.CNSS.MonthlyCeilingCentimes
}
