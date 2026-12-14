package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"strconv"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// EmployeeTimelineQuery selects one page of an employee's history.
type EmployeeTimelineQuery struct {
	EmployeeID string   `json:"employeeId"`
	Kinds      []string `json:"kinds"` // empty = every kind the user may see
	Cursor     string   `json:"cursor"`
	Limit      int      `json:"limit"`
}

// EmployeeTimeline is the employee file: identity (redacted like the
// employee list) and one page of history, newest first.
type EmployeeTimeline struct {
	Employee payroll.Employee `json:"employee"`
	// AmountsHidden: the user has no payroll-data module; every amount is
	// left out (not zero) and identity numbers are blank.
	AmountsHidden bool           `json:"amountsHidden"`
	Kinds         []string       `json:"kinds"` // kinds this user may see
	Items         []TimelineItem `json:"items"`
	NextCursor    string         `json:"nextCursor"`
}

// TimelineItem is one event of the employee file. Only the block matching
// Kind is set.
type TimelineItem struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	At     string `json:"at"`
	Period string `json:"period,omitempty"`
	Actor  string `json:"actor,omitempty"`

	Payslip    *TimelinePayslip    `json:"payslip,omitempty"`
	Advance    *TimelineAdvance    `json:"advance,omitempty"`
	Document   *TimelineDocument   `json:"document,omitempty"`
	Leave      *TimelineLeave      `json:"leave,omitempty"`
	Attendance *TimelineAttendance `json:"attendance,omitempty"`
	Changes    []TimelineChange    `json:"changes,omitempty"`
	// Event distinguishes the "hire" kind: "hire" (hire date), "create"
	// (record created) or "exit" (exit date, with Reason).
	Event  string `json:"event,omitempty"`
	Reason string `json:"reason,omitempty"`
}

type TimelinePayslip struct {
	Status string `json:"status"`
	// Amounts and Result are nil when amounts are hidden.
	GrossCentimes *int64          `json:"grossCentimes,omitempty"`
	NetCentimes   *int64          `json:"netCentimes,omitempty"`
	Result        *payroll.Result `json:"result,omitempty"`
	Error         string          `json:"error,omitempty"`
}

type TimelineAdvance struct {
	AdvanceCentimes int64             `json:"advanceCentimes"`
	Deductions      []payroll.PayItem `json:"deductions"`
}

type TimelineDocument struct {
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	LastAction string `json:"lastAction"`
	Uses       int64  `json:"uses"`
	// Input regenerates the same document (RenderHRDocumentPDF); only sent
	// to users of the Documents RH module.
	Input *HRDocumentInput `json:"input,omitempty"`
}

type TimelineLeave struct {
	Type      string  `json:"type"`
	StartDate string  `json:"startDate"`
	EndDate   string  `json:"endDate"`
	Days      float64 `json:"days"`
	Status    string  `json:"status"`
	Note      string  `json:"note,omitempty"`
}

type TimelineAttendance struct {
	Source    string           `json:"source"` // punches or navette
	Count     int64            `json:"count"`
	Corrected int64            `json:"corrected,omitempty"`
	First     string           `json:"first,omitempty"`
	Last      string           `json:"last,omitempty"`
	Codes     map[string]int64 `json:"codes,omitempty"`
}

type TimelineChange struct {
	Field  string `json:"field"`
	Before string `json:"before"`
	After  string `json:"after"`
	Hidden bool   `json:"hidden,omitempty"`
}

const (
	timelineDefaultLimit = 30
	timelineMaxLimit     = 100
)

// changeFieldsWithoutData are the change-log fields whose values a user
// without a payroll-data module may see (same whitelist as redactEmployees).
var changeFieldsWithoutData = map[string]bool{
	"firstName": true, "lastName": true, "hireDate": true, "jobTitle": true,
	"siteId": true, "department": true, "contractType": true, "restDay": true,
	"category": true, "costCenter": true, "exitDate": true, "payrollMonth": true,
}

// timelineKindsFor lists the history kinds a user may see; each follows the
// module its own screen requires.
func timelineKindsFor(user auth.User) []string {
	data := hasAnyModule(user, modulesEmployeeData)
	allowed := map[string]bool{
		store.TimelinePayslip:    true, // amounts only with data access
		store.TimelineAdvance:    data,
		store.TimelineDocument:   data,
		store.TimelineLeave:      hasAnyModule(user, modulesLeaves),
		store.TimelineAttendance: hasAnyModule(user, modulesAttendance),
		store.TimelineHire:       true,
		store.TimelineChange:     true, // values of sensitive fields hidden without data access
		store.TimelineTransfer:   true,
	}
	var kinds []string
	for _, kind := range store.TimelineKinds {
		if allowed[kind] {
			kinds = append(kinds, kind)
		}
	}
	return kinds
}

// GetEmployeeTimeline returns the employee file: identity and one page of
// payslips, HR documents, leaves, attendance, advances, hire and changes.
func (app *App) GetEmployeeTimeline(query EmployeeTimelineQuery) (EmployeeTimeline, error) {
	user, err := app.requireAuthenticated()
	if err != nil {
		return EmployeeTimeline{}, err
	}
	// Read the employee ourselves: a transient error must not skip the site check.
	employee, err := app.store.GetEmployee(app.ctx, strings.TrimSpace(query.EmployeeID))
	if err != nil {
		return EmployeeTimeline{}, err
	}
	if !siteAllowed(user, employee.SiteID) {
		return EmployeeTimeline{}, errSiteRestricted
	}
	data := hasAnyModule(user, modulesEmployeeData)
	visible := timelineKindsFor(user)
	kinds := visible
	if len(query.Kinds) > 0 {
		requested := map[string]bool{}
		for _, kind := range query.Kinds {
			requested[kind] = true
		}
		kinds = nil
		for _, kind := range visible {
			if requested[kind] {
				kinds = append(kinds, kind)
			}
		}
	}
	limit := query.Limit
	if limit <= 0 {
		limit = timelineDefaultLimit
	}
	if limit > timelineMaxLimit {
		limit = timelineMaxLimit
	}
	var cursor *store.TimelineCursor
	if query.Cursor != "" {
		decoded, err := decodeTimelineCursor(query.Cursor)
		if err != nil {
			return EmployeeTimeline{}, err
		}
		cursor = &decoded
	}
	result := EmployeeTimeline{
		Employee:      redactEmployees(user, store.Page{Items: []payroll.Employee{employee}}).Items[0],
		AmountsHidden: !data,
		Kinds:         visible,
		Items:         []TimelineItem{},
	}
	if len(kinds) == 0 {
		return result, nil
	}
	rows, err := app.store.EmployeeTimeline(app.ctx, employee.ID, kinds, cursor, limit)
	if err != nil {
		return EmployeeTimeline{}, err
	}
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[limit-1]
		result.NextCursor = encodeTimelineCursor(store.TimelineCursor{Key: last.Key, Kind: last.Kind, Ref: last.Ref})
	}
	hrdocsUser := hasAnyModule(user, modulesHRDocs)
	for _, row := range rows {
		result.Items = append(result.Items, app.timelineItem(row, employee.ID, data, hrdocsUser))
	}
	return result, nil
}

func (app *App) timelineItem(row store.TimelineRow, employeeID string, data, hrdocsUser bool) TimelineItem {
	item := TimelineItem{ID: row.Kind + ":" + row.Ref, Kind: row.Kind, At: row.At}
	switch row.Kind {
	case store.TimelinePayslip:
		item.Period = row.Ref
		slip := &TimelinePayslip{Status: row.A}
		if data {
			gross := row.N1
			slip.GrossCentimes = &gross
			if employee, err := app.store.GetPeriodEmployee(app.ctx, row.Ref, employeeID); err != nil {
				slip.Error = err.Error()
			} else if calculated, err := payroll.Calculate(employee); err != nil {
				slip.Error = err.Error()
			} else {
				net := calculated.NetPay
				slip.NetCentimes, slip.Result = &net, &calculated
				gross = calculated.Employee.GrossCentimes
			}
		}
		item.Payslip = slip
	case store.TimelineAdvance:
		item.Period = row.Ref
		advance := &TimelineAdvance{AdvanceCentimes: row.N1, Deductions: []payroll.PayItem{}}
		// Same precedence as the payslip: the frozen snapshot of a closed month wins.
		var employee payroll.Employee
		if strings.TrimSpace(row.B) != "" && json.Unmarshal([]byte(row.B), &employee) == nil {
			advance.AdvanceCentimes = employee.AdvanceCentimes
		} else {
			var variables struct {
				Items []payroll.PayItem `json:"items"`
			}
			_ = json.Unmarshal([]byte(row.A), &variables)
			employee.Items = variables.Items
		}
		for _, payItem := range employee.Items {
			if payItem.Kind == payroll.ItemDeduction {
				advance.Deductions = append(advance.Deductions, payItem)
			}
		}
		item.Advance = advance
	case store.TimelineDocument:
		document := &TimelineDocument{Kind: row.A, Title: row.B, LastAction: row.C, Uses: row.N1}
		if hrdocsUser {
			var input HRDocumentInput
			if json.Unmarshal([]byte(row.D), &input) == nil && input.EmployeeID == employeeID {
				document.Input = &input
			}
		}
		item.Document, item.Actor = document, row.E
	case store.TimelineLeave:
		item.Leave = &TimelineLeave{Type: row.A, StartDate: row.At, EndDate: row.B, Days: row.F1, Status: row.C, Note: row.D}
	case store.TimelineAttendance:
		item.Period = row.At
		attendance := &TimelineAttendance{Count: row.N1}
		if strings.HasPrefix(row.Ref, "n:") {
			attendance.Source = "navette"
			attendance.Codes = map[string]int64{}
			for _, part := range strings.Split(row.A, ",") {
				code, count, ok := strings.Cut(part, ":")
				if !ok {
					continue
				}
				if n, err := strconv.ParseInt(count, 10, 64); err == nil {
					attendance.Codes[code] = n
				}
			}
		} else {
			attendance.Source, attendance.Corrected, attendance.First, attendance.Last = "punches", row.N2, row.A, row.B
		}
		item.Attendance = attendance
	case store.TimelineHire:
		item.Event = "hire"
		switch row.Ref {
		case "hire":
		case "exit":
			item.Event, item.Reason = "exit", row.A
		default:
			item.Event, item.Actor = "create", row.E
		}
	case store.TimelineChange, store.TimelineTransfer:
		var changes []store.FieldChange
		_ = json.Unmarshal([]byte(row.A), &changes)
		item.Actor = row.E
		item.Changes = make([]TimelineChange, 0, len(changes))
		for _, change := range changes {
			entry := TimelineChange{Field: change.Field, Before: change.Before, After: change.After}
			if !data && !changeFieldsWithoutData[change.Field] {
				entry.Before, entry.After, entry.Hidden = "", "", true
			}
			item.Changes = append(item.Changes, entry)
		}
	}
	return item
}

func encodeTimelineCursor(cursor store.TimelineCursor) string {
	return base64.RawURLEncoding.EncodeToString([]byte(cursor.Key + "\x1f" + cursor.Kind + "\x1f" + cursor.Ref))
}

func decodeTimelineCursor(value string) (store.TimelineCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	parts := strings.Split(string(raw), "\x1f")
	if err != nil || len(parts) != 3 || len(parts[0]) != 19 {
		return store.TimelineCursor{}, errors.New("curseur d'historique invalide")
	}
	return store.TimelineCursor{Key: parts[0], Kind: parts[1], Ref: parts[2]}, nil
}

// actorContext tags the app context with the signed-in user for the journals.
func (app *App) actorContext(user auth.User) context.Context {
	return store.WithActor(app.ctx, user.ID, user.DisplayName)
}

// recordHRDocument journals a document produced for an employee. A journal
// failure never fails the document itself: it is logged.
func (app *App) recordHRDocument(input HRDocumentInput, title, action string) {
	ctx := app.ctx
	if user, err := app.currentUser(); err == nil {
		ctx = app.actorContext(user)
	}
	raw, err := json.Marshal(input)
	if err == nil {
		err = app.store.RecordHRDocument(ctx, store.HRDocumentRecord{
			EmployeeID: input.EmployeeID, Kind: input.Kind, Title: title, InputJSON: string(raw), Action: action,
		})
	}
	if err != nil {
		log.Printf("documents RH: journal non écrit (%s, %s): %v", input.Kind, action, err)
	}
}
