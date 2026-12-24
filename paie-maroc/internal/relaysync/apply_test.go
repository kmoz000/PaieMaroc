package relaysync

import (
	"context"
	"errors"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

type fakeTarget struct {
	settings  []store.CompanySettings
	sites     map[string]store.Site
	employees map[string]payroll.Employee
	periods   map[string]bool
	created   int
	periodEmp []string
	navette   []store.NavetteEntry
}

func newFakeTarget() *fakeTarget {
	return &fakeTarget{sites: map[string]store.Site{}, employees: map[string]payroll.Employee{}, periods: map[string]bool{}}
}

func (f *fakeTarget) SaveCompanySettings(_ context.Context, s store.CompanySettings) (store.CompanySettings, error) {
	f.settings = append(f.settings, s)
	return s, nil
}
func (f *fakeTarget) SiteByID(_ context.Context, id string) (store.Site, error) {
	site, ok := f.sites[id]
	if !ok {
		return store.Site{}, errors.New("not found")
	}
	return site, nil
}
func (f *fakeTarget) SaveSite(_ context.Context, site store.Site) (store.Site, error) {
	if existing, ok := f.sites[site.ID]; ok && site.SyncToken == "" {
		site.SyncToken = existing.SyncToken
	}
	f.sites[site.ID] = site
	return site, nil
}
func (f *fakeTarget) GetEmployee(_ context.Context, id string) (payroll.Employee, error) {
	employee, ok := f.employees[id]
	if !ok {
		return payroll.Employee{}, errors.New("not found")
	}
	return employee, nil
}
func (f *fakeTarget) Upsert(_ context.Context, employee payroll.Employee) error {
	f.employees[employee.ID] = employee
	return nil
}
func (f *fakeTarget) Delete(_ context.Context, id string) error {
	delete(f.employees, id)
	return nil
}
func (f *fakeTarget) GetPeriod(_ context.Context, period string) (store.Period, error) {
	if !f.periods[period] {
		return store.Period{}, errors.New("not found")
	}
	return store.Period{Period: period}, nil
}
func (f *fakeTarget) CreatePeriod(_ context.Context, input store.CreatePeriodInput) (store.Period, error) {
	f.periods[input.Period] = true
	f.created++
	return store.Period{Period: input.Period}, nil
}
func (f *fakeTarget) SavePeriodEmployee(_ context.Context, period string, employee payroll.Employee) error {
	f.periodEmp = append(f.periodEmp, period+"/"+employee.ID)
	return nil
}
func (f *fakeTarget) SaveNavetteBulk(_ context.Context, _, _ string, entries []store.NavetteEntry) (int, error) {
	f.navette = append(f.navette, entries...)
	return len(entries), nil
}

func mustChange(t *testing.T, kind, site string, data any) Change {
	t.Helper()
	c, err := NewChange(kind, site, data)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestStoreApplierRespectsSitesAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	target := newFakeTarget()
	applier := StoreApplier{Target: target}
	all := Member{Sites: "*"}
	site2 := Member{Sites: "SITE-02"}
	target.employees["E1"] = payroll.Employee{ID: "E1", SiteID: "SITE-01"}
	target.sites["SITE-02"] = store.Site{ID: "SITE-02", SyncEndpoint: "10.0.0.2", SyncToken: "secret"}

	cases := []struct {
		name   string
		author Member
		change Change
		ok     bool
	}{
		{"settings by all-sites admin", all, mustChange(t, KindSettingsSave, "*", store.CompanySettings{Name: "Valori"}), true},
		{"settings by site admin", site2, mustChange(t, KindSettingsSave, "*", store.CompanySettings{Name: "x"}), false},
		{"employee of own site", site2, mustChange(t, KindEmployeeSave, "SITE-02", validEmployee("E2", "SITE-02")), true},
		{"moving another site's employee", site2, mustChange(t, KindEmployeeSave, "SITE-02", validEmployee("E1", "SITE-02")), false},
		{"header lies about the site", site2, mustChange(t, KindEmployeeSave, "SITE-02", validEmployee("E3", "SITE-01")), false},
		{"delete another site's employee", site2, mustChange(t, KindEmployeeDelete, "SITE-02", EmployeeDelete{ID: "E1"}), false},
		{"delete unknown employee", site2, mustChange(t, KindEmployeeDelete, "SITE-02", EmployeeDelete{ID: "nope"}), true},
		{"period by site admin", site2, mustChange(t, KindPeriodCreate, "*", store.CreatePeriodInput{Period: "2026-12"}), false},
		{"period create", all, mustChange(t, KindPeriodCreate, "*", store.CreatePeriodInput{Period: "2026-12"}), true},
		{"period create again", all, mustChange(t, KindPeriodCreate, "*", store.CreatePeriodInput{Period: "2026-12"}), true},
		{"period employee", all, mustChange(t, KindPeriodEmployeeSave, "SITE-01", PeriodEmployee{Period: "2026-12", Employee: validEmployee("E1", "SITE-01")}), true},
		{"navette for another site's employee", site2, mustChange(t, KindNavetteSave, "SITE-02", NavetteData{SiteID: "SITE-02", Month: "2026-12", Entries: []store.NavetteEntry{{EmployeeID: "E1", Day: 1, Code: "P"}}}), false},
		{"navette", all, mustChange(t, KindNavetteSave, "SITE-01", NavetteData{SiteID: "SITE-01", Month: "2026-12", Entries: []store.NavetteEntry{{EmployeeID: "E1", Day: 1, Code: "P"}}}), true},
		{"site update keeps local endpoint", all, mustChange(t, KindSiteSave, "SITE-02", SiteData{ID: "SITE-02", Name: "Tanger", Enabled: true}), true},
		{"unknown kind", all, Change{Kind: "salary.hack", Data: []byte("{}")}, false},
	}
	for _, tc := range cases {
		err := applier.Apply(ctx, tc.author, tc.change)
		if (err == nil) != tc.ok {
			t.Errorf("%s: err=%v", tc.name, err)
		}
	}
	if target.employees["E1"].SiteID != "SITE-01" {
		t.Error("employee moved by a site-limited author")
	}
	if target.created != 1 {
		t.Errorf("period created %d times", target.created)
	}
	if site := target.sites["SITE-02"]; site.Name != "Tanger" || site.SyncEndpoint != "10.0.0.2" || site.SyncToken != "secret" {
		t.Errorf("site merge lost local fields: %+v", site)
	}
	if len(target.navette) != 1 || len(target.settings) != 1 {
		t.Errorf("navette %d settings %d", len(target.navette), len(target.settings))
	}
}

// validEmployee is an employee the data model accepts (names, pay, days).
func validEmployee(id, site string) payroll.Employee {
	employee := baseEmployee()
	employee.ID, employee.SiteID = id, site
	return employee
}
