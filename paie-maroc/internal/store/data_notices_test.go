package store_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func noticeFor(notices []store.DataNotice, id string) *store.DataNotice {
	for i := range notices {
		if notices[i].EntityID == id {
			return &notices[i]
		}
	}
	return nil
}

func fieldSeverity(notice *store.DataNotice, field string) string {
	if notice == nil {
		return ""
	}
	for _, item := range notice.Fields {
		if item.Field == field {
			return item.Severity
		}
	}
	return ""
}

func TestDataNoticesSeverityRulesAndAutoClear(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openStore(t)
	all := store.DataNoticeQuery{Company: true, Employees: true, Periods: true, Limit: 50}

	// Draft month without employees: blocking for the closing.
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-11"}); err != nil {
		t.Fatal(err)
	}
	// Empty company: the identifiers the declarations need are blocking.
	result, err := database.DataNotices(ctx, all)
	if err != nil {
		t.Fatal(err)
	}
	if period := noticeFor(result.General, "2026-11"); period == nil || fieldSeverity(period, "roster") != store.NoticeBlocking {
		t.Fatalf("période = %+v", result.General)
	}
	company := noticeFor(result.General, "company")
	if company == nil || company.Severity != store.NoticeBlocking ||
		fieldSeverity(company, "ice") != store.NoticeBlocking || fieldSeverity(company, "rc") != store.NoticeTodo {
		t.Fatalf("entreprise = %+v", company)
	}

	// Valid employee without CNSS (new entrant) nor dates: only « à compléter ».
	complete := validEmployee("EMP-001", "")
	if err := database.Upsert(ctx, complete); err != nil {
		t.Fatal(err)
	}
	// Employee saved with a bad RIB key (older data): blocking.
	broken := validEmployee("EMP-002", "")
	goodRIB := broken.RIB
	last := broken.RIB[len(broken.RIB)-1]
	broken.RIB = broken.RIB[:len(broken.RIB)-1] + string('0'+(last-'0'+1)%10)
	if err := database.Upsert(ctx, broken); err != nil {
		t.Fatal(err)
	}
	result, err = database.DataNotices(ctx, all)
	if err != nil {
		t.Fatal(err)
	}
	first := noticeFor(result.Employees, "EMP-001")
	if first == nil || first.Severity != store.NoticeTodo || fieldSeverity(first, "cnss") != store.NoticeTodo ||
		fieldSeverity(first, "hireDate") != store.NoticeTodo {
		t.Fatalf("EMP-001 = %+v", first)
	}
	second := noticeFor(result.Employees, "EMP-002")
	if second == nil || second.Severity != store.NoticeBlocking || fieldSeverity(second, "rib") != store.NoticeBlocking {
		t.Fatalf("EMP-002 = %+v", second)
	}
	if result.Sites[0].Blocking < 1 {
		t.Fatalf("compte par site = %+v", result.Sites)
	}

	// Fixed: the notice clears by itself (computed, never stored).
	broken.RIB = goodRIB
	if err := database.Upsert(ctx, broken); err != nil {
		t.Fatal(err)
	}
	result, err = database.DataNotices(ctx, store.DataNoticeQuery{Employees: true, BlockingOnly: true, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Employees) != 0 || result.EmployeeMatches != 0 {
		t.Fatalf("bloquants après correction = %+v", result.Employees)
	}

}

func TestDataNoticesArePaginatedAndScoped(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openStore(t)
	for _, site := range []string{"CASA", "RABAT"} {
		if _, err := database.SaveSite(ctx, store.Site{ID: site, Name: site, Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 7; i++ {
		employee := validEmployee(fmt.Sprintf("C-%03d", i), "")
		employee.SiteID = "CASA"
		if err := database.Upsert(ctx, employee); err != nil {
			t.Fatal(err)
		}
	}
	rabat := validEmployee("R-001", "")
	rabat.SiteID = "RABAT"
	if err := database.Upsert(ctx, rabat); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	cursor := ""
	for pages := 0; pages < 10; pages++ {
		page, err := database.DataNotices(ctx, store.DataNoticeQuery{Employees: true, Sites: []string{"CASA"}, Cursor: cursor, Limit: 3})
		if err != nil {
			t.Fatal(err)
		}
		if page.Todo != 7 || page.EmployeeMatches != 7 {
			t.Fatalf("compteurs = %d / %d", page.Todo, page.EmployeeMatches)
		}
		for _, notice := range page.Employees {
			if notice.SiteID != "CASA" || seen[notice.EntityID] {
				t.Fatalf("notice hors périmètre ou répétée: %+v", notice)
			}
			seen[notice.EntityID] = true
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	if len(seen) != 7 {
		t.Fatalf("%d salariés parcourus, 7 attendus", len(seen))
	}
	// No company or period section when not asked (rights).
	page, err := database.DataNotices(ctx, store.DataNoticeQuery{Employees: true, Sites: []string{"CASA"}})
	if err != nil || len(page.General) != 0 || len(page.Sites) != 1 {
		t.Fatalf("périmètre = %+v / %v", page, err)
	}
}

// A draft month whose year has no confirmed rules file is flagged « à
// compléter » with the rules applied; a confirmed year is not.
func TestDataNoticesFlagUnconfirmedRulesYear(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openStore(t)
	for _, period := range []string{"2019-06", "2023-06", "2026-11"} {
		if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: period}); err != nil {
			t.Fatal(err)
		}
	}
	result, err := database.DataNotices(ctx, store.DataNoticeQuery{Periods: true, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	old := noticeFor(result.General, "2019-06")
	if fieldSeverity(old, "rules") != store.NoticeTodo {
		t.Fatalf("2019-06 = %+v", old)
	}
	for _, field := range old.Fields {
		if field.Field == "rules" && field.Message != "Barème 2019 non confirmé : règles de MA-2020-01-01 appliquées." {
			t.Fatalf("message %q", field.Message)
		}
	}
	for _, period := range []string{"2023-06", "2026-11"} {
		if fieldSeverity(noticeFor(result.General, period), "rules") != "" {
			t.Fatalf("%s flagged", period)
		}
	}
}
