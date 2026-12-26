package main

import (
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// GetDataNotices is the notifications centre (bell in the header): missing or
// invalid data, blocking for the payroll/exports or to complete, counted per
// site, employees paginated (keyset on the matricule). What a user sees
// follows their rights: company and sites for administrators, employees for
// the payroll-data screens (limited to their sites), months for the period
// screens with access to every site.
func (app *App) GetDataNotices(siteID, cursor string, limit int, blockingOnly bool) (store.DataNotices, error) {
	user, err := app.requireAuthenticated()
	if err != nil {
		return store.DataNotices{}, err
	}
	sites := allowedSites(user)
	query := store.DataNoticeQuery{
		Sites:        sites,
		Company:      user.Role == auth.RoleAdmin,
		Employees:    hasAnyModule(user, modulesEmployeeData),
		Periods:      hasAnyModule(user, modulesPeriodEdit) && sites == nil,
		SiteID:       siteID,
		BlockingOnly: blockingOnly,
		Cursor:       cursor,
		Limit:        limit,
	}
	if siteID != "" && siteID != "ALL" {
		if err := requireSiteScope(user, siteID); err != nil {
			return store.DataNotices{}, err
		}
	} else {
		query.SiteID = ""
	}
	notices, err := app.store.DataNotices(app.ctx, query)
	if err == nil && query.Employees && !blockingOnly {
		// Hourly employees kept while an older poste joined the group.
		if notice, ok := app.hourlyPayNotice(sites); ok {
			notices.General = append(notices.General, notice)
			notices.Todo++
		}
		// Half-day navette cells kept likewise.
		if notice, ok := app.halfDayNotice(sites); ok {
			notices.General = append(notices.General, notice)
			notices.Todo++
		}
		// Daily pay and prime d'ancienneté set aside, kept likewise (v4).
		if notice, ok := app.dailyPayNotice(sites); ok {
			notices.General = append(notices.General, notice)
			notices.Todo++
		}
	}
	if err != nil || !query.Company || blockingOnly {
		return notices, err
	}
	// Administrators also see the state of the automatic snapshots.
	if notice, ok := snapshotNotice(time.Now()); ok {
		notices.General = append(notices.General, notice)
		notices.Todo++
	}
	return notices, nil
}
