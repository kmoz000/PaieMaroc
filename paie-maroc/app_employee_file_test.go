package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/attendance"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

const timelinePassword = "phrase secrète robuste"

// timelineFixture: one employee with payslips, an advance and a loan, leaves,
// punches, an HR document and several master changes (some in the same second).
func timelineFixture(t *testing.T) (*App, payroll.Employee) {
	t.Helper()
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin Paie", Password: timelinePassword}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SaveCompanySettings(store.CompanySettings{Name: "ATLAS SARL", City: "Rabat"}); err != nil {
		t.Fatal(err)
	}
	employee := payroll.Employee{
		ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456",
		CNSS: "123456784", RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000,
		HireDate: "2019-03-01", JobTitle: "Comptable", SiteID: "SITE-01",
	}
	for i, period := range []string{"2026-07", "2026-08", "2026-09", "2026-10"} {
		if _, err := app.CreatePeriod(store.CreatePeriodInput{Period: period}); err != nil {
			t.Fatal(err)
		}
		month := employee
		if i == 1 {
			month.AdvanceCentimes = 100_000
		}
		if i == 2 {
			month.Items = []payroll.PayItem{{Code: "9100", Label: "Remboursement prêt", Kind: payroll.ItemDeduction, AmountCentimes: 30_000}}
		}
		if _, err := app.SavePeriodEmployee(period, month); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.ClosePeriod("2026-07"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SaveEmployeeLeave(store.LeaveInput{EmployeeID: employee.ID, LeaveType: "conge_paye",
		StartDate: "2026-08-10", EndDate: "2026-08-14", Days: 5}); err != nil {
		t.Fatal(err)
	}
	for _, at := range []string{"2026-09-01T08:00:00+01:00", "2026-09-01T17:00:00+01:00", "2026-10-02T08:05:00+01:00"} {
		if _, err := app.SaveAttendancePunch(attendance.PunchInput{EmployeeID: employee.ID, OccurredAt: at,
			Direction: "entry", Verification: "manual", Reason: "saisie"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := app.RenderHRDocumentPDF(HRDocumentInput{Kind: hrdocs.KindAttestationTravail, EmployeeID: employee.ID,
		IssueDate: "2026-12-12", SignatoryName: "Karim"}); err != nil {
		t.Fatal(err)
	}
	// Three quick master edits: change-log rows share a timestamp (tie-break test).
	raised := employee
	raised.GrossCentimes, raised.JobTitle = 900_000, "Chef comptable"
	if _, err := app.SaveEmployee(raised); err != nil {
		t.Fatal(err)
	}
	moved := raised
	moved.SiteID = "SITE-02"
	if _, err := app.SaveEmployee(moved); err != nil {
		t.Fatal(err)
	}
	moved.Phone = "0612345678"
	if _, err := app.SaveEmployee(moved); err != nil {
		t.Fatal(err)
	}
	return app, moved
}

func TestEmployeeTimelineCollectsEverySource(t *testing.T) {
	t.Parallel()
	app, employee := timelineFixture(t)
	page, err := app.GetEmployeeTimeline(EmployeeTimelineQuery{EmployeeID: employee.ID, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if page.NextCursor != "" || page.AmountsHidden {
		t.Fatalf("cursor %q, hidden %v", page.NextCursor, page.AmountsHidden)
	}
	count := map[string]int{}
	var payslip, advance, loan, transfer, change *TimelineItem
	for i := range page.Items {
		item := &page.Items[i]
		count[item.Kind]++
		switch {
		case item.Kind == "payslip" && item.Period == "2026-07":
			payslip = item
		case item.Kind == "advance" && item.Period == "2026-08":
			advance = item
		case item.Kind == "advance" && item.Period == "2026-09":
			loan = item
		case item.Kind == "transfer":
			transfer = item
		case item.Kind == "change" && change == nil:
			change = item
		}
	}
	want := map[string]int{"payslip": 4, "advance": 2, "leave": 1, "attendance": 2, "document": 1, "hire": 2, "change": 2, "transfer": 1}
	for kind, n := range want {
		if count[kind] != n {
			t.Errorf("%s: %d items, want %d (all: %v)", kind, count[kind], n, count)
		}
	}
	if payslip == nil || payslip.Payslip.Status != "closed" || payslip.Payslip.Result == nil || *payslip.Payslip.NetCentimes <= 0 {
		t.Fatalf("closed payslip = %+v", payslip)
	}
	if advance == nil || advance.Advance.AdvanceCentimes != 100_000 {
		t.Fatalf("advance = %+v", advance)
	}
	if loan == nil || len(loan.Advance.Deductions) != 1 || loan.Advance.Deductions[0].AmountCentimes != 30_000 {
		t.Fatalf("loan = %+v", loan)
	}
	if transfer == nil || len(transfer.Changes) != 1 || transfer.Changes[0].Before != "SITE-01" || transfer.Changes[0].After != "SITE-02" || transfer.Actor != "Admin Paie" {
		t.Fatalf("transfer = %+v", transfer)
	}
	if change == nil || change.Changes[0].Field != "phone" {
		t.Fatalf("newest change = %+v", change)
	}
	for i := 1; i < len(page.Items); i++ {
		if page.Items[i-1].At < page.Items[i].At && page.Items[i-1].Kind == page.Items[i].Kind && page.Items[i].Kind == "payslip" {
			t.Fatalf("payslips not newest first: %s before %s", page.Items[i-1].At, page.Items[i].At)
		}
	}

	only, err := app.GetEmployeeTimeline(EmployeeTimelineQuery{EmployeeID: employee.ID, Kinds: []string{"leave", "document"}, Limit: 1})
	if err != nil || len(only.Items) != 1 || only.NextCursor == "" {
		t.Fatalf("filtered first page = %+v, %v", only, err)
	}
	rest, err := app.GetEmployeeTimeline(EmployeeTimelineQuery{EmployeeID: employee.ID, Kinds: []string{"leave", "document"}, Cursor: only.NextCursor, Limit: 1})
	if err != nil || len(rest.Items) != 1 || rest.NextCursor != "" || rest.Items[0].Kind == only.Items[0].Kind {
		t.Fatalf("filtered second page = %+v, %v", rest, err)
	}
	if doc := pick(append(only.Items, rest.Items...), "document"); doc == nil || doc.Document.Input == nil || doc.Document.Kind != hrdocs.KindAttestationTravail {
		t.Fatalf("document item = %+v", doc)
	}
	if _, err := app.GetEmployeeTimeline(EmployeeTimelineQuery{EmployeeID: employee.ID, Cursor: "pas-un-curseur"}); err == nil {
		t.Fatal("invalid cursor accepted")
	}
	if _, err := app.GetEmployeeTimeline(EmployeeTimelineQuery{EmployeeID: "EMP-9999"}); err == nil {
		t.Fatal("unknown employee accepted")
	}
}

func pick(items []TimelineItem, kind string) *TimelineItem {
	for i := range items {
		if items[i].Kind == kind {
			return &items[i]
		}
	}
	return nil
}

func TestEmployeeTimelinePaginationHasNoGapsOrDuplicates(t *testing.T) {
	t.Parallel()
	app, employee := timelineFixture(t)
	full, err := app.GetEmployeeTimeline(EmployeeTimelineQuery{EmployeeID: employee.ID, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1, 2, 3, 7} {
		var ids []string
		cursor := ""
		for pages := 0; ; pages++ {
			if pages > 100 {
				t.Fatalf("size %d: pagination does not end", size)
			}
			page, err := app.GetEmployeeTimeline(EmployeeTimelineQuery{EmployeeID: employee.ID, Cursor: cursor, Limit: size})
			if err != nil {
				t.Fatal(err)
			}
			if len(page.Items) > size {
				t.Fatalf("size %d: page of %d", size, len(page.Items))
			}
			for _, item := range page.Items {
				ids = append(ids, item.ID)
			}
			if page.NextCursor == "" {
				break
			}
			cursor = page.NextCursor
		}
		if len(ids) != len(full.Items) {
			t.Fatalf("size %d: %d items, want %d", size, len(ids), len(full.Items))
		}
		for i, id := range ids {
			if id != full.Items[i].ID {
				t.Fatalf("size %d: item %d = %s, want %s", size, i, id, full.Items[i].ID)
			}
		}
	}
}

func TestEmployeeTimelineRedactsAmountsAndSites(t *testing.T) {
	t.Parallel()
	app, employee := timelineFixture(t)
	for _, input := range []auth.CreateInput{
		{Username: "att.only", DisplayName: "Pointage", Password: timelinePassword, Role: "manager", AllowedModules: []string{"attendance"}},
		{Username: "casa.rh", DisplayName: "RH Casa", Password: timelinePassword, Role: "manager", SiteIDs: []string{"CASA"}},
	} {
		if _, err := app.CreateUser(input); err != nil {
			t.Fatal(err)
		}
	}
	app.Logout()
	if _, err := app.Login("att.only", timelinePassword); err != nil {
		t.Fatal(err)
	}
	page, err := app.GetEmployeeTimeline(EmployeeTimelineQuery{EmployeeID: employee.ID, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if !page.AmountsHidden {
		t.Fatal("amounts not flagged hidden")
	}
	raw, _ := json.Marshal(page)
	text := string(raw)
	for _, leak := range []string{"900000", "800000", "100000", "30000", "AB123456", "123456784", "011780000012345678901296",
		"0612345678", `"result"`, `"netCentimes"`, `"grossCentimes":9`, `"input"`} {
		if strings.Contains(text, leak) {
			t.Errorf("attendance-only timeline leaks %s", leak)
		}
	}
	kinds := strings.Join(page.Kinds, ",")
	if strings.Contains(kinds, "advance") || strings.Contains(kinds, "document") {
		t.Errorf("attendance-only kinds = %s", kinds)
	}
	if pick(page.Items, "payslip") == nil || pick(page.Items, "attendance") == nil || pick(page.Items, "transfer") == nil {
		t.Errorf("attendance-only user should still see payslip dates, punches and transfers: %s", text)
	}
	for _, item := range page.Items {
		if item.Kind != "change" {
			continue
		}
		for _, change := range item.Changes {
			if change.Field == "jobTitle" && (change.Hidden || change.After != "Chef comptable") {
				t.Errorf("job title change should stay visible: %+v", change)
			}
			if change.Field == "grossCentimes" && (!change.Hidden || change.Before != "" || change.After != "") {
				t.Errorf("salary change not hidden: %+v", change)
			}
		}
	}
	// Requesting a forbidden kind returns nothing of it.
	forced, err := app.GetEmployeeTimeline(EmployeeTimelineQuery{EmployeeID: employee.ID, Kinds: []string{"advance", "document"}})
	if err != nil || len(forced.Items) != 0 {
		t.Fatalf("forbidden kinds = %+v, %v", forced.Items, err)
	}

	app.Logout()
	if _, err := app.Login("casa.rh", timelinePassword); err != nil {
		t.Fatal(err)
	}
	if _, err := app.GetEmployeeTimeline(EmployeeTimelineQuery{EmployeeID: employee.ID}); err == nil || !strings.Contains(err.Error(), "site") {
		t.Fatalf("other-site employee file error = %v", err)
	}
	app.Logout()
	if _, err := app.GetEmployeeTimeline(EmployeeTimelineQuery{EmployeeID: employee.ID}); err == nil {
		t.Fatal("anonymous timeline allowed")
	}
}

func TestEmployeeChangeLogWritesOnlyRealChanges(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: timelinePassword}); err != nil {
		t.Fatal(err)
	}
	employee := payroll.Employee{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456",
		CNSS: "123456784", RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000}
	other := employee
	other.ID, other.CNSS, other.RIB = "EMP-0002", "213456785", "011780000099998888777797"
	other.CIN = "BK654321"
	for _, e := range []payroll.Employee{employee, employee, other} { // second save is a no-op
		if _, err := app.SaveEmployee(e); err != nil {
			t.Fatal(err)
		}
	}
	duplicate := other
	duplicate.CIN = employee.CIN // refused: CIN already used
	if _, err := app.SaveEmployee(duplicate); err == nil {
		t.Fatal("duplicate CIN accepted")
	}
	history := func(id string) []TimelineItem {
		page, err := app.GetEmployeeTimeline(EmployeeTimelineQuery{EmployeeID: id, Kinds: []string{"hire", "change", "transfer"}, Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		return page.Items
	}
	if items := history("EMP-0001"); len(items) != 1 || items[0].Event != "create" || items[0].Actor != "Admin" {
		t.Fatalf("after create + no-op save: %+v", items)
	}
	if items := history("EMP-0002"); len(items) != 1 {
		t.Fatalf("failed save was journaled: %+v", items)
	}
}

func TestHRDocumentJournalDedupesTheSameDocument(t *testing.T) {
	t.Parallel()
	app, employee := timelineFixture(t)
	input := HRDocumentInput{Kind: hrdocs.KindAttestationTravail, EmployeeID: employee.ID, IssueDate: "2026-12-12", SignatoryName: "Karim"}
	if _, err := app.RenderHRDocumentPDF(input); err != nil { // same document as the fixture's
		t.Fatal(err)
	}
	input.IssueDate = "2026-12-13"
	if _, err := app.RenderHRDocumentPDF(input); err != nil {
		t.Fatal(err)
	}
	// Template previews are never journaled.
	if _, err := app.PreviewHRDocumentPDF(input, hrdocs.Template{ID: "modele_test", Title: "Essai", Body: "<p>Essai</p>"}); err != nil {
		t.Fatalf("preview: %v", err)
	}
	page, err := app.GetEmployeeTimeline(EmployeeTimelineQuery{EmployeeID: employee.ID, Kinds: []string{"document"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || page.Items[0].Document.Input.IssueDate != "2026-12-13" || page.Items[1].Document.Uses != 2 {
		t.Fatalf("documents = %+v", page.Items)
	}
	if page.Items[0].Document.Title == "" || page.Items[0].Actor != "Admin Paie" {
		t.Fatalf("document record = %+v", page.Items[0])
	}
}

func TestDeletedEmployeeHistoryIsNotInheritedByAReusedMatricule(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: timelinePassword}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SaveCompanySettings(store.CompanySettings{Name: "ATLAS SARL", City: "Rabat"}); err != nil {
		t.Fatal(err)
	}
	first := payroll.Employee{ID: "EMP-0007", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456",
		CNSS: "123456784", RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000, HireDate: "2019-03-01"}
	if _, err := app.SaveEmployee(first); err != nil {
		t.Fatal(err)
	}
	first.JobTitle = "Comptable"
	if _, err := app.SaveEmployee(first); err != nil {
		t.Fatal(err)
	}
	if _, err := app.RenderHRDocumentPDF(HRDocumentInput{Kind: hrdocs.KindAttestationTravail, EmployeeID: first.ID, IssueDate: "2026-12-12"}); err != nil {
		t.Fatal(err)
	}
	if err := app.DeleteEmployee(first.ID); err != nil {
		t.Fatal(err)
	}
	second := payroll.Employee{ID: "EMP-0007", FirstName: "Omar", LastName: "Haddad", CIN: "BK654321",
		CNSS: "213456785", RIB: "011780000099998888777797", DaysWorked: 26, GrossCentimes: 700_000}
	if _, err := app.SaveEmployee(second); err != nil {
		t.Fatal(err)
	}
	page, err := app.GetEmployeeTimeline(EmployeeTimelineQuery{EmployeeID: second.ID, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].Event != "create" {
		t.Fatalf("reused matricule inherits history: %+v", page.Items)
	}
}
