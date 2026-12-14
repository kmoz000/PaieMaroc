package main

import "github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"

// SearchEmployees serves the global search (Ctrl+K): employees by name,
// matricule and, for users who may read identity data, CIN and CNSS. Results
// stay within the user's sites; siteID (the header's site, "ALL" = every
// allowed site) only narrows them. Hits carry no identity numbers.
func (app *App) SearchEmployees(query, siteID, cursor string, limit int) (store.SearchPage, error) {
	user, err := app.requireAuthenticated()
	if err != nil {
		return store.SearchPage{Items: []store.SearchHit{}}, err
	}
	return app.store.SearchEmployees(app.ctx, query, store.SearchOptions{
		Sites:            allowedSites(user),
		SiteFilter:       siteID,
		MatchIdentifiers: hasAnyModule(user, modulesEmployeeData),
		Cursor:           cursor,
		Limit:            limit,
	})
}
