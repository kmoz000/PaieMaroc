package talents

import (
	"sort"
	"strings"
	"time"
)

// Report is a read-only summary over a set of talents/stagiaires: counts by
// kind, status and site, the number already converted to collaborateurs, and
// the stages ending within a window. It is produced by BuildReport from an
// already-fetched slice (the app pages ListTalents and feeds every row here),
// so it adds no store coupling and is trivially testable with a fixed clock.
type Report struct {
	// GeneratedAt is the clock BuildReport was given (UTC, AAAA-MM-JJ), echoed so
	// the "ending soon" window is reproducible.
	GeneratedAt string `json:"generatedAt"`
	// Within is the look-ahead window in days used for StagesEndingSoon.
	Within int `json:"withinDays"`

	Total int `json:"total"`

	// ByKind / ByStatus count every row; the maps are keyed by the string value
	// so the JSON is self-describing (e.g. {"talent":3,"stagiaire":2}).
	ByKind   map[string]int `json:"byKind"`
	ByStatus map[string]int `json:"byStatus"`
	BySite   map[string]int `json:"bySite"`

	// ActiveStagiaires is interns with Status == active.
	ActiveStagiaires int `json:"activeStagiaires"`
	// Converted is rows already upgraded to a collaborateur.
	Converted int `json:"converted"`

	// StagesEndingSoon lists active stages whose EndDate falls within [now,
	// now+Within days], soonest first, so HR can prepare an exit or an upgrade.
	StagesEndingSoon []StageEndingSoon `json:"stagesEndingSoon"`
}

// StageEndingSoon is one stage reaching its term within the window.
type StageEndingSoon struct {
	TalentID  string `json:"talentId"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	SiteID    string `json:"siteId,omitempty"`
	EndDate   string `json:"endDate"`
	// DaysLeft is inclusive calendar days from now to EndDate (0 = ends today;
	// never negative here — expired stages are excluded).
	DaysLeft int `json:"daysLeft"`
}

// BuildReport summarises items as of now, flagging stages ending within the
// next withinDays. It is pure: now is injected (callers pass time.Now().UTC())
// and the function never touches the store or the wall clock. withinDays <= 0
// is treated as 0 (only stages ending today are "ending soon").
func BuildReport(items []Talent, now time.Time, withinDays int) Report {
	if withinDays < 0 {
		withinDays = 0
	}
	today := now.UTC().Truncate(24 * time.Hour)
	limit := today.AddDate(0, 0, withinDays)

	rep := Report{
		GeneratedAt:      today.Format("2006-01-02"),
		Within:           withinDays,
		Total:            len(items),
		ByKind:           map[string]int{},
		ByStatus:         map[string]int{},
		BySite:           map[string]int{},
		StagesEndingSoon: []StageEndingSoon{},
	}

	for _, t := range items {
		rep.ByKind[string(t.Kind)]++
		rep.ByStatus[string(t.Status)]++
		site := strings.TrimSpace(t.SiteID)
		if site == "" {
			site = "SITE-01"
		}
		rep.BySite[site]++

		if t.Status == StatusConverted {
			rep.Converted++
		}
		if t.Kind == KindStagiaire && t.Status == StatusActive {
			rep.ActiveStagiaires++
		}

		// Ending-soon only applies to a live stage with a parseable end date in
		// the window. A converted/ended record is excluded (its stage is over).
		if t.Stage == nil || t.Status != StatusActive {
			continue
		}
		end, err := time.Parse("2006-01-02", strings.TrimSpace(t.Stage.EndDate))
		if err != nil {
			continue
		}
		end = end.UTC().Truncate(24 * time.Hour)
		if end.Before(today) || end.After(limit) {
			continue
		}
		rep.StagesEndingSoon = append(rep.StagesEndingSoon, StageEndingSoon{
			TalentID:  t.ID,
			FirstName: t.FirstName,
			LastName:  t.LastName,
			SiteID:    site,
			EndDate:   t.Stage.EndDate,
			DaysLeft:  int(end.Sub(today).Hours() / 24),
		})
	}

	sort.Slice(rep.StagesEndingSoon, func(i, j int) bool {
		a, b := rep.StagesEndingSoon[i], rep.StagesEndingSoon[j]
		if a.DaysLeft != b.DaysLeft {
			return a.DaysLeft < b.DaysLeft
		}
		return a.TalentID < b.TalentID
	})
	return rep
}
