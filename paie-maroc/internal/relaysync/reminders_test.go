package relaysync

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// reminder_mark.save: payload, scope, site check and last-writer-wins apply.
func TestReminderMarkSyncPayloadAndApply(t *testing.T) {
	ctx := context.Background()
	mark := payroll.ReminderMark{EmployeeID: "EMP-7", Kind: payroll.ReminderSalaryReview, Year: 2026,
		DueDate: "2026-12-30", DoneOn: "2026-12-18", UpdatedAt: "2026-12-18 09:00:00"}
	change, err := ReminderMarkChange(mark, "SITE-01")
	if err != nil {
		t.Fatal(err)
	}
	if change.Kind != "reminder_mark.save" || change.Site != "SITE-01" || ScopeOf(change.Kind) != ScopePayroll || DomainOf(change) != "SITE-01" {
		t.Fatalf("change: %+v scope %q domain %q", change, ScopeOf(change.Kind), DomainOf(change))
	}
	var payload map[string]any
	if err := json.Unmarshal(change.Data, &payload); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]any{"employeeId": "EMP-7", "kind": "salary_review", "year": float64(2026),
		"dueDate": "2026-12-30", "doneOn": "2026-12-18", "updatedAt": "2026-12-18 09:00:00"} {
		if payload[key] != want {
			t.Fatalf("payload %s = %v, want %v (%s)", key, payload[key], want, change.Data)
		}
	}
	if id, summary := DescribeChange(change); id != "EMP-7" || summary == "" {
		t.Fatalf("describe: %q %q", id, summary)
	}

	db := openStore(t)
	applier := talentApplier(db, "kid-self")
	// A branch limited to SITE-02 cannot mark a SITE-01 occurrence.
	if err := applier.Apply(ctx, branchAuthor, change); !errors.Is(err, errOutsideSites) {
		t.Fatalf("outside site accepted: %v", err)
	}
	if err := applier.Apply(ctx, cloneAuthor, change); err != nil {
		t.Fatal(err)
	}
	older := mark
	older.DoneOn, older.UpdatedAt = "", "2026-12-18 08:00:00"
	if err := applier.Apply(ctx, mainAuthor, talentChange(t, KindReminderMarkSave, "SITE-01", older)); err != nil {
		t.Fatal(err)
	}
	stored, err := db.GetReminderMark(ctx, "EMP-7", payroll.ReminderSalaryReview, 2026)
	if err != nil || stored.DoneOn != "2026-12-18" || stored.UpdatedAt != "2026-12-18 09:00:00" {
		t.Fatalf("stored: %+v %v", stored, err)
	}
}
