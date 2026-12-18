package relaysync

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// ReminderTarget is the part of *store.Store that applies the annual reminder
// marks (reminder_mark.save). A Target without it records the change as not
// applicable.
type ReminderTarget interface {
	ApplyRemoteReminderMark(ctx context.Context, mark payroll.ReminderMark, writer, self store.SyncWriter) (bool, error)
}

// ReminderMarkChange builds the reminder_mark.save change of a stored mark
// (its updatedAt is the origin time) on the employee's site.
func ReminderMarkChange(mark payroll.ReminderMark, site string) (Change, error) {
	return NewChange(KindReminderMarkSave, site, mark)
}

// applyReminderMark checks the author covers the employee's local site (an
// unknown employee: the change's site) and applies the mark, last writer wins.
func (applier StoreApplier) applyReminderMark(ctx context.Context, author Member, change Change) error {
	target, ok := applier.Target.(ReminderTarget)
	if !ok {
		return fmt.Errorf("type de modification non pris en charge: %s", change.Kind)
	}
	var mark payroll.ReminderMark
	if err := json.Unmarshal(change.Data, &mark); err != nil {
		return err
	}
	site := change.Site
	if employee, err := applier.Target.GetEmployee(ctx, mark.EmployeeID); err == nil {
		site = employee.SiteID
	}
	if !SitesCover(author.Sites, normalizeSite(site)) {
		return fmt.Errorf("%w (%s)", errOutsideSites, site)
	}
	_, err := target.ApplyRemoteReminderMark(ctx, mark, memberWriter(author), applier.selfWriter())
	return err
}
