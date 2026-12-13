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

// ExtendedTarget is the part of *store.Store used by the change kinds added
// after the first release (month close/reopen/delete, site delete, leaves,
// punches). A Target without it records those changes as not applicable.
type ExtendedTarget interface {
	DeleteSite(ctx context.Context, id string) error
	StagePeriodSnapshots(ctx context.Context, closeID, period string, snapshots map[string]string) error
	ApplyPeriodClose(ctx context.Context, closeID, period, closedAt string, count int, digest string) error
	ApplyPeriodReopen(ctx context.Context, period string) error
	ApplyPeriodDelete(ctx context.Context, period string) error
	LeaveBySyncID(ctx context.Context, syncID string) (store.LeaveSync, error)
	ApplyRemoteLeave(ctx context.Context, leave store.LeaveSync) error
	DeleteLeaveBySyncID(ctx context.Context, syncID string) error
	PunchesForSync(ctx context.Context, syncIDs []string) ([]store.PunchSync, error)
	ApplyRemotePunches(ctx context.Context, punches []store.PunchSync) error
	ApplyRemotePunchCorrection(ctx context.Context, punch store.PunchSync, change store.PunchChangeSync, author string) error
}

// SiteDelete is the data of site.delete.
type SiteDelete struct {
	ID string `json:"id"`
}

// PeriodRef is the data of period.reopen and period.delete.
type PeriodRef struct {
	Period string `json:"period"`
}

// PeriodSnapshots is the data of period.snapshots: part of the frozen pays of
// a month close, staged until the matching period.close.
type PeriodSnapshots struct {
	CloseID   string            `json:"closeId"`
	Period    string            `json:"period"`
	Snapshots map[string]string `json:"snapshots"`
}

// PeriodClose is the data of period.close: it closes the month with exactly
// the staged snapshots of CloseID (Count entries, SnapshotDigest = Digest).
type PeriodClose struct {
	CloseID  string `json:"closeId"`
	Period   string `json:"period"`
	ClosedAt string `json:"closedAt"`
	Count    int    `json:"count"`
	Digest   string `json:"digest"`
}

// LeaveDelete is the data of leave.delete.
type LeaveDelete struct {
	SyncID string `json:"syncId"`
}

// PunchBatch is the data of punch.batch (new or re-linked punches).
type PunchBatch struct {
	Punches []store.PunchSync `json:"punches"`
}

// PunchCorrection is the data of punch.correct (manual entry or correction,
// with its audit record).
type PunchCorrection struct {
	Punch  store.PunchSync       `json:"punch"`
	Change store.PunchChangeSync `json:"change"`
}

// SiteData is the synced part of a site (endpoints and tokens stay local).
type SiteData struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Address       string `json:"address"`
	CNSSAffiliate string `json:"cnssAffiliate"`
	RIB           string `json:"rib"`
	Enabled       bool   `json:"enabled"`
	// Color is the site frame colour. Older clients neither send nor read it
	// (unknown JSON fields are ignored); empty or unknown keeps the local one.
	Color string `json:"color,omitempty"`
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
		if store.ValidSiteColor(data.Color) {
			site.Color = data.Color
		}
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
	if ScopeOf(change.Kind) != "" {
		extended, ok := target.(ExtendedTarget)
		if !ok {
			return fmt.Errorf("type de modification non pris en charge: %s", change.Kind)
		}
		return applyExtended(ctx, extended, target, author, change)
	}
	return fmt.Errorf("type de modification inconnu: %s", change.Kind)
}

func applyExtended(ctx context.Context, target ExtendedTarget, base Target, author Member, change Change) error {
	covers := func(site string) error {
		if !SitesCover(author.Sites, normalizeSite(site)) {
			return fmt.Errorf("%w (%s)", errOutsideSites, site)
		}
		return nil
	}
	// employeeSite checks a (known) employee against the author's sites; an
	// unknown employee is accepted only from an all-sites author.
	employeeSite := func(id string) error {
		if strings.TrimSpace(id) == "" {
			if author.Sites != "*" {
				return errOutsideSites
			}
			return nil
		}
		employee, err := base.GetEmployee(ctx, id)
		if err != nil {
			if author.Sites != "*" {
				return fmt.Errorf("%w (salarié %s inconnu)", errOutsideSites, id)
			}
			return nil
		}
		return covers(employee.SiteID)
	}
	allSites := func() error {
		if author.Sites != "*" {
			return errOutsideSites
		}
		return nil
	}
	switch change.Kind {
	case KindSiteDelete:
		var data SiteDelete
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		if err := covers(data.ID); err != nil {
			return err
		}
		return target.DeleteSite(ctx, data.ID)
	case KindPeriodSnapshots:
		if err := allSites(); err != nil {
			return err
		}
		var data PeriodSnapshots
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		return target.StagePeriodSnapshots(ctx, data.CloseID, data.Period, data.Snapshots)
	case KindPeriodClose:
		if err := allSites(); err != nil {
			return err
		}
		var data PeriodClose
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		return target.ApplyPeriodClose(ctx, data.CloseID, data.Period, data.ClosedAt, data.Count, data.Digest)
	case KindPeriodReopen, KindPeriodDelete:
		if err := allSites(); err != nil {
			return err
		}
		var data PeriodRef
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		if change.Kind == KindPeriodReopen {
			return target.ApplyPeriodReopen(ctx, data.Period)
		}
		return target.ApplyPeriodDelete(ctx, data.Period)
	case KindLeaveSave:
		var data store.LeaveSync
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		if err := employeeSite(data.EmployeeID); err != nil {
			return err
		}
		if existing, err := target.LeaveBySyncID(ctx, data.SyncID); err == nil {
			if err := employeeSite(existing.EmployeeID); err != nil {
				return err
			}
		}
		return target.ApplyRemoteLeave(ctx, data)
	case KindLeaveDelete:
		var data LeaveDelete
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		existing, err := target.LeaveBySyncID(ctx, data.SyncID)
		if err != nil {
			return nil // already gone: idempotent
		}
		if err := employeeSite(existing.EmployeeID); err != nil {
			return err
		}
		return target.DeleteLeaveBySyncID(ctx, data.SyncID)
	case KindPunchBatch, KindPunchCorrect:
		var punches []store.PunchSync
		var correction PunchCorrection
		if change.Kind == KindPunchBatch {
			var data PunchBatch
			if err := json.Unmarshal(change.Data, &data); err != nil {
				return err
			}
			punches = data.Punches
		} else {
			if err := json.Unmarshal(change.Data, &correction); err != nil {
				return err
			}
			punches = []store.PunchSync{correction.Punch}
		}
		if author.Sites != "*" {
			ids := make([]string, 0, len(punches))
			for _, punch := range punches {
				if err := employeeSite(punch.EmployeeID); err != nil {
					return err
				}
				ids = append(ids, punch.SyncID)
			}
			// A punch already known here must belong to the author's sites too.
			existing, err := target.PunchesForSync(ctx, ids)
			if err != nil {
				return err
			}
			for _, punch := range existing {
				if err := employeeSite(punch.EmployeeID); err != nil {
					return err
				}
			}
		}
		if change.Kind == KindPunchBatch {
			return target.ApplyRemotePunches(ctx, punches)
		}
		return target.ApplyRemotePunchCorrection(ctx, correction.Punch, correction.Change, author.Label)
	}
	return fmt.Errorf("type de modification inconnu: %s", change.Kind)
}
