package relaysync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Target is the part of *store.Store the applier writes to.
type Target interface {
	SaveCompanySettings(ctx context.Context, settings store.CompanySettings) (store.CompanySettings, error)
	SiteByID(ctx context.Context, id string) (store.Site, error)
	SaveSite(ctx context.Context, site store.Site) (store.Site, error)
	GetEmployee(ctx context.Context, id string) (payroll.Employee, error)
	Upsert(ctx context.Context, employee payroll.Employee) error
	Delete(ctx context.Context, id string) error
	GetPeriod(ctx context.Context, period string) (store.Period, error)
	CreatePeriod(ctx context.Context, input store.CreatePeriodInput) (store.Period, error)
	SavePeriodEmployee(ctx context.Context, period string, employee payroll.Employee) error
	SaveNavetteBulk(ctx context.Context, siteID, month string, entries []store.NavetteEntry) (int, error)
}

// SiteData is the synced part of a site (endpoints and tokens stay local).
type SiteData struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Address       string `json:"address"`
	CNSSAffiliate string `json:"cnssAffiliate"`
	RIB           string `json:"rib"`
	Enabled       bool   `json:"enabled"`
}

// EmployeeDelete is the data of employee.delete.
type EmployeeDelete struct {
	ID string `json:"id"`
}

// PeriodEmployee is the data of period_employee.save.
type PeriodEmployee struct {
	Period   string           `json:"period"`
	Employee payroll.Employee `json:"employee"`
}

// NavetteData is the data of navette.save.
type NavetteData struct {
	SiteID  string               `json:"siteId"`
	Month   string               `json:"month"`
	Entries []store.NavetteEntry `json:"entries"`
}

// NewChange builds a change with its JSON data.
func NewChange(kind, site string, data any) (Change, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return Change{}, err
	}
	return Change{Kind: kind, Site: normalizeSite(site), Data: raw}, nil
}

func normalizeSite(site string) string {
	site = strings.ToUpper(strings.TrimSpace(site))
	if site == "" {
		return "SITE-01"
	}
	return site
}

// StoreApplier applies verified changes to the local database. It derives
// sites from the data and the local records (never from the change header)
// and refuses changes outside the author's sites.
type StoreApplier struct {
	Target Target
}

var errOutsideSites = errors.New("site hors du périmètre de l'auteur")

// Apply implements Applier.
func (applier StoreApplier) Apply(ctx context.Context, author Member, change Change) error {
	target := applier.Target
	covers := func(site string) error {
		if !SitesCover(author.Sites, normalizeSite(site)) {
			return fmt.Errorf("%w (%s)", errOutsideSites, site)
		}
		return nil
	}
	// existing checks that an already known employee belongs to the author's sites.
	existing := func(id string) error {
		if employee, err := target.GetEmployee(ctx, id); err == nil {
			return covers(employee.SiteID)
		}
		return nil
	}
	switch change.Kind {
	case KindSettingsSave:
		if author.Sites != "*" {
			return errOutsideSites
		}
		var settings store.CompanySettings
		if err := json.Unmarshal(change.Data, &settings); err != nil {
			return err
		}
		_, err := target.SaveCompanySettings(ctx, settings)
		return err
	case KindSiteSave:
		var data SiteData
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		if err := covers(data.ID); err != nil {
			return err
		}
		site, err := target.SiteByID(ctx, data.ID)
		if err != nil {
			site = store.Site{ID: data.ID}
		}
		site.Name, site.Address, site.CNSSAffiliate, site.RIB, site.Enabled = data.Name, data.Address, data.CNSSAffiliate, data.RIB, data.Enabled
		site.SyncToken = "" // keep the stored token
		_, err = target.SaveSite(ctx, site)
		return err
	case KindEmployeeSave:
		var employee payroll.Employee
		if err := json.Unmarshal(change.Data, &employee); err != nil {
			return err
		}
		if err := covers(employee.SiteID); err != nil {
			return err
		}
		if err := existing(employee.ID); err != nil {
			return err
		}
		return target.Upsert(ctx, employee)
	case KindEmployeeDelete:
		var data EmployeeDelete
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		employee, err := target.GetEmployee(ctx, data.ID)
		if err != nil {
			return nil // already gone: idempotent
		}
		if err := covers(employee.SiteID); err != nil {
			return err
		}
		return target.Delete(ctx, data.ID)
	case KindPeriodCreate:
		if author.Sites != "*" {
			return errOutsideSites
		}
		var input store.CreatePeriodInput
		if err := json.Unmarshal(change.Data, &input); err != nil {
			return err
		}
		if _, err := target.GetPeriod(ctx, input.Period); err == nil {
			return nil // idempotent
		}
		_, err := target.CreatePeriod(ctx, input)
		return err
	case KindPeriodEmployeeSave:
		var data PeriodEmployee
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		if err := covers(data.Employee.SiteID); err != nil {
			return err
		}
		if err := existing(data.Employee.ID); err != nil {
			return err
		}
		return target.SavePeriodEmployee(ctx, data.Period, data.Employee)
	case KindNavetteSave:
		var data NavetteData
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		if author.Sites != "*" {
			if err := covers(data.SiteID); err != nil {
				return err
			}
			for _, entry := range data.Entries {
				if err := existing(entry.EmployeeID); err != nil {
					return err
				}
			}
		}
		_, err := target.SaveNavetteBulk(ctx, data.SiteID, data.Month, data.Entries)
		return err
	}
	return fmt.Errorf("type de modification inconnu: %s", change.Kind)
}
