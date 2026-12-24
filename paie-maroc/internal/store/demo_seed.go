package store

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/demo"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// DemoSeedResult summarizes what LoadDemoData created.
type DemoSeedResult struct {
	Employees int      `json:"employees"`
	Periods   []string `json:"periods"`
	Sites     int      `json:"sites"`
	Leaves    int      `json:"leaves"`
}

// LoadDemoData fills an EMPTY database with a realistic company: settings, sites,
// employees covering every pay mode, three payroll months (two closed, one draft
// with overtime, absences and advances) and leave records.
func (store *Store) LoadDemoData(ctx context.Context, employeeCount int, months []string) (DemoSeedResult, error) {
	var existing int
	if err := store.q().QueryRowContext(ctx, `SELECT COUNT(*) FROM employees`).Scan(&existing); err != nil {
		return DemoSeedResult{}, err
	}
	if existing > 0 {
		return DemoSeedResult{}, errors.New("des salariés existent déjà : les données de démonstration ne s'installent que sur une base vide")
	}
	if employeeCount <= 0 || employeeCount > 5000 {
		employeeCount = 60
	}
	if len(months) == 0 {
		months = []string{"2026-08", "2026-09", "2026-10"}
	}
	result := DemoSeedResult{}
	company := demo.Company()
	settings := CompanySettings{
		Name: company.Name, Address: company.Address, City: company.City, ICE: company.ICE, IF: company.IF,
		RC: company.RC, Patente: company.Patente, AffiliateCNSS: company.AffiliateCNSS, RIB: company.RIB,
		BankName: company.BankName, Participant: company.Participant, Sage: exporter.DefaultSageConfig(),
	}
	if _, err := store.SaveCompanySettings(ctx, settings); err != nil {
		return result, err
	}
	for i, site := range demo.Sites {
		if _, err := store.SaveSite(ctx, Site{ID: site.ID, Name: site.Name, Address: site.City,
			CNSSAffiliate: company.AffiliateCNSS, RIB: company.RIB, IsLocal: i == 0, Enabled: true}); err != nil {
			return result, fmt.Errorf("site %s: %w", site.ID, err)
		}
		result.Sites++
	}
	first := slices.Min(months)
	employees := demo.HiredBy(demo.Employees(employeeCount), first)
	for _, employee := range employees {
		if err := store.Upsert(ctx, employee); err != nil {
			return result, fmt.Errorf("salarié %s: %w", employee.ID, err)
		}
		result.Employees++
	}
	for index, month := range months {
		input := CreatePeriodInput{Period: month}
		if index > 0 {
			input.CopyFrom = months[index-1]
		}
		if _, err := store.CreatePeriod(ctx, input); err != nil {
			return result, fmt.Errorf("période %s: %w", month, err)
		}
		for i, base := range employees {
			employee := base
			employee.Period = month
			// Month-specific variable elements.
			if (i+index)%5 == 0 && employee.Itemized() {
				employee.OvertimeHours25 = float64(4 + (i+index)%8)
				employee.OvertimeHours50 = float64((i + index) % 3)
			}
			if (i+index)%11 == 3 {
				employee.DaysWorked = 22
			}
			if (i+index)%13 == 7 {
				employee.AdvanceCentimes = 500_00
			}
			if index == len(months)-1 && i%6 == 2 {
				employee.Items = append(append([]payroll.PayItem{}, employee.Items...),
					payroll.PayItem{Code: "3040", Label: "Gratification exceptionnelle", Kind: payroll.ItemGain, AmountCentimes: 750_00, Taxable: true})
			}
			employee.Items = payroll.WithSeniorityFlags(employee.Items, true) // seeded by this version
			if err := store.SavePeriodEmployee(ctx, month, employee); err != nil {
				return result, fmt.Errorf("paie %s %s: %w", month, employee.ID, err)
			}
		}
		if index < len(months)-1 {
			if err := store.ClosePeriod(ctx, month); err != nil {
				return result, fmt.Errorf("clôture %s: %w", month, err)
			}
		}
		result.Periods = append(result.Periods, month)
	}
	leaveTypes := []string{"conge_paye", "maladie", "exceptionnel", "conge_paye", "sans_solde"}
	for i := 0; i < min(len(employees), 12); i++ {
		day := 3 + i
		if _, err := store.SaveLeave(ctx, LeaveInput{
			EmployeeID: employees[i].ID, LeaveType: leaveTypes[i%len(leaveTypes)],
			StartDate: fmt.Sprintf("%s-%02d", months[len(months)-1], day), EndDate: fmt.Sprintf("%s-%02d", months[len(months)-1], day+1),
			Days: 2, Status: []string{"approved", "pending", "approved"}[i%3], Note: "Donnée de démonstration",
		}); err != nil {
			return result, fmt.Errorf("congé %s: %w", employees[i].ID, err)
		}
		result.Leaves++
	}
	return result, nil
}
