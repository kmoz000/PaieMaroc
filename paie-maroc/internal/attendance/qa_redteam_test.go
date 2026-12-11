package attendance_test

// QA red-team tests. Each TestQA_F<n> proves finding F-<n> in $TMPDIR/qa/findings.md
// and is EXPECTED TO FAIL until the bug is fixed.

import (
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/attendance"
)

// F-39a: night shifts crossing midnight (hotel night staff, security) are split by calendar
// date: the entry day gets "Entrée sans sortie", the next day "Sortie sans entrée", 0 minutes.
func TestQA_F39_NightShiftAcrossMidnightCountsZero(t *testing.T) {
	punches := []attendance.Punch{
		{EmployeeID: "E1", OccurredAt: "2026-10-05T22:00:00+01:00", Direction: attendance.DirectionEntry},
		{EmployeeID: "E1", OccurredAt: "2026-10-06T06:00:00+01:00", Direction: attendance.DirectionExit},
	}
	rows := attendance.SummarizePeriod(punches, nil, attendance.DefaultWorkPolicy())
	if len(rows) != 1 || rows[0].WorkedMinutes != 480 || rows[0].DaysWorked != 1 {
		t.Fatalf("22:00→06:00 shift: %+v, want 480 worked minutes on 1 day", rows)
	}
}

// F-39b: the configured break (WorkPolicy.BreakMinutes, default 60) is never deducted, so a
// normal 08:00–17:00 day with a 1 h lunch counts 9 h worked and 100 min overtime.
func TestQA_F39_BreakNotDeducted(t *testing.T) {
	policy := attendance.DefaultWorkPolicy()
	day := attendance.SummarizeDay([]attendance.Punch{
		{EmployeeID: "E1", OccurredAt: "2026-10-05T08:00:00+01:00", Direction: attendance.DirectionEntry},
		{EmployeeID: "E1", OccurredAt: "2026-10-05T17:00:00+01:00", Direction: attendance.DirectionExit},
	}, policy, false)
	if day.WorkedMinutes != 540-policy.BreakMinutes {
		t.Fatalf("worked %d min (overtime %d) for 08:00–17:00 with a %d min break", day.WorkedMinutes, day.OvertimeMinutes, policy.BreakMinutes)
	}
}
