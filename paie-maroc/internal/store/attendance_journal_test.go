package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/attendance"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestAttendanceJournalImportIsIdempotentAndReconcilesLinks(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	if err := database.Upsert(ctx, validEmployee("EMP-001", "168764720")); err != nil {
		t.Fatal(err)
	}
	device, err := database.SaveAttendanceDevice(ctx, attendance.Device{
		Name: "Entrée", Model: "MB10-VL", Protocol: attendance.ProtocolStandalone,
		Host: "192.168.1.201", Port: 4370, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 10, 8, 30, 0, 0, time.Local)
	raw := []attendance.RawPunch{{
		ExternalID: "42|2026-10-10T08:30:00", DeviceUserID: "42", OccurredAt: at,
		Direction: attendance.DirectionEntry, Verification: attendance.VerificationFace,
	}}
	first, err := database.ImportAttendancePunches(ctx, device.ID, raw)
	if err != nil || first.Imported != 1 || first.Unlinked != 1 {
		t.Fatalf("first import = %+v, %v", first, err)
	}
	second, err := database.ImportAttendancePunches(ctx, device.ID, raw)
	if err != nil || second.Imported != 0 || second.Ignored != 1 {
		t.Fatalf("second import = %+v, %v", second, err)
	}
	cursor, err := database.LastAttendanceSync(ctx, device.ID)
	if err != nil || !cursor.Equal(at) {
		t.Fatalf("duplicate import moved cursor: %v, %v", cursor, err)
	}
	if err := database.LinkAttendanceEmployee(ctx, device.ID, "EMP-001", "42"); err != nil {
		t.Fatal(err)
	}
	page, err := database.ListAttendancePunches(ctx, attendance.PunchFilter{From: "2026-10-01", To: "2026-10-31", Limit: 50})
	if err != nil || page.Total != 1 || page.Unlinked != 0 || page.Items[0].EmployeeID != "EMP-001" {
		t.Fatalf("page = %+v, %v", page, err)
	}
}

func TestAttendanceStreamingSessionAdvancesCursorOnlyWhenCompleted(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	device, err := database.SaveAttendanceDevice(ctx, attendance.Device{
		Name: "Entrée", Model: "MB10-VL", Protocol: attendance.ProtocolStandalone,
		Host: "192.168.1.201", Port: 4370, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	initial := time.Date(2026, 10, 10, 8, 0, 0, 0, time.Local)
	if _, err := database.ImportAttendancePunches(ctx, device.ID, []attendance.RawPunch{{
		ExternalID: "1", DeviceUserID: "1", OccurredAt: initial,
		Direction: attendance.DirectionEntry, Verification: attendance.VerificationCard,
	}}); err != nil {
		t.Fatal(err)
	}

	session, err := database.BeginAttendanceImport(ctx, device.ID)
	if err != nil {
		t.Fatal(err)
	}
	later := initial.Add(time.Hour)
	result, err := session.ImportBatch(ctx, []attendance.RawPunch{{
		ExternalID: "2", DeviceUserID: "2", OccurredAt: later,
		Direction: attendance.DirectionExit, Verification: attendance.VerificationFingerprint,
	}})
	if err != nil || result.Imported != 1 {
		t.Fatalf("batch result = %+v, %v", result, err)
	}
	cursor, err := database.LastAttendanceSync(ctx, device.ID)
	if err != nil || !cursor.Equal(initial) {
		t.Fatalf("partial import moved cursor: %v, %v", cursor, err)
	}
	if err := database.CompleteAttendanceSync(ctx, device.ID, later); err != nil {
		t.Fatal(err)
	}
	cursor, err = database.LastAttendanceSync(ctx, device.ID)
	if err != nil || !cursor.Equal(later) {
		t.Fatalf("completed cursor = %v, %v", cursor, err)
	}
}

func TestAttendanceJournalUsesStableKeysetPagination(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	device, err := database.SaveAttendanceDevice(ctx, attendance.Device{
		Name: "Entrée", Model: "MB10-VL", Protocol: attendance.ProtocolStandalone,
		Host: "192.168.1.201", Port: 4370, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	raw := []attendance.RawPunch{
		{ExternalID: "1", DeviceUserID: "1", OccurredAt: time.Date(2026, 10, 10, 8, 0, 0, 0, time.Local), Direction: attendance.DirectionEntry, Verification: attendance.VerificationCard},
		{ExternalID: "2", DeviceUserID: "1", OccurredAt: time.Date(2026, 10, 10, 12, 0, 0, 0, time.Local), Direction: attendance.DirectionExit, Verification: attendance.VerificationCard},
		{ExternalID: "3", DeviceUserID: "1", OccurredAt: time.Date(2026, 10, 10, 13, 0, 0, 0, time.Local), Direction: attendance.DirectionEntry, Verification: attendance.VerificationCard},
	}
	if _, err := database.ImportAttendancePunches(ctx, device.ID, raw); err != nil {
		t.Fatal(err)
	}
	first, err := database.ListAttendancePunches(ctx, attendance.PunchFilter{From: "2026-10-01", To: "2026-10-31", Limit: 2})
	if err != nil || len(first.Items) != 2 || first.Total != 3 || first.NextCursor == 0 {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	second, err := database.ListAttendancePunches(ctx, attendance.PunchFilter{From: "2026-10-01", To: "2026-10-31", Limit: 2, Cursor: first.NextCursor})
	if err != nil || len(second.Items) != 1 || second.Total != -1 || second.NextCursor != 0 {
		t.Fatalf("second page = %+v, %v", second, err)
	}
	if first.Items[1].ID <= second.Items[0].ID {
		t.Fatalf("pagination order is not strictly descending: first=%d second=%d", first.Items[1].ID, second.Items[0].ID)
	}
}

func TestAttendanceCorrectionCreatesAuditHistory(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	admin, err := database.CreateInitialAdmin(ctx, auth.CreateInput{
		Username: "admin", DisplayName: "Admin Paie", Password: "mot de passe robuste",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Upsert(ctx, validEmployee("EMP-001", "168764720")); err != nil {
		t.Fatal(err)
	}
	created, err := database.SaveAttendancePunch(ctx, admin.ID, attendance.PunchInput{
		EmployeeID: "EMP-001", OccurredAt: "2026-10-10T08:30:00+01:00",
		Direction: attendance.DirectionEntry, Verification: attendance.VerificationManual,
		Note: "Feuille de présence",
	})
	if err != nil {
		t.Fatal(err)
	}
	corrected, err := database.SaveAttendancePunch(ctx, admin.ID, attendance.PunchInput{
		ID: created.ID, EmployeeID: "EMP-001", OccurredAt: "2026-10-10T08:20:00+01:00",
		Direction: attendance.DirectionEntry, Verification: attendance.VerificationManual,
		Note: "Heure contrôlée", Reason: "Correction validée par le responsable",
	})
	if err != nil || !corrected.Edited {
		t.Fatalf("corrected = %+v, %v", corrected, err)
	}
	changes, err := database.ListAttendancePunchChanges(ctx, created.ID)
	if err != nil || len(changes) != 2 || changes[0].Action != "edit" || changes[0].ChangedBy != "Admin Paie" {
		t.Fatalf("changes = %+v, %v", changes, err)
	}
}

func TestAttendanceHolidaysMaterializeFixedCalendarAndAllowCompanyDay(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	holidays, err := database.ListAttendanceHolidays(ctx, "2026-11")
	if err != nil || len(holidays) != 2 || holidays[0].PremiumBasisPoints != 10000 {
		t.Fatalf("fixed holidays = %+v, %v", holidays, err)
	}
	if err := database.SaveAttendanceHoliday(ctx, attendance.Holiday{
		Date: "2026-11-27", Name: "Inventaire annuel", Kind: "company", Paid: true,
		PremiumBasisPoints: 7500, Status: "confirmed", Source: "Décision interne DRH",
	}); err != nil {
		t.Fatal(err)
	}
	holidays, err = database.ListAttendanceHolidays(ctx, "2026-11")
	if err != nil || len(holidays) != 3 || holidays[2].PremiumBasisPoints != 7500 {
		t.Fatalf("custom holidays = %+v, %v", holidays, err)
	}
}

func TestAttendancePunchDeleteKeepsHistoryAndSyncsAsVoid(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	owner, twin := openStore(t), openStore(t)
	admin, err := owner.CreateInitialAdmin(ctx, auth.CreateInput{
		Username: "admin", DisplayName: "Admin Paie", Password: "mot de passe robuste",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, database := range []*store.Store{owner, twin} {
		if err := database.Upsert(ctx, validEmployee("EMP-001", "168764720")); err != nil {
			t.Fatal(err)
		}
	}
	punch := attendance.PunchInput{EmployeeID: "EMP-001", OccurredAt: "2026-12-10T09:00:00Z",
		Direction: attendance.DirectionEntry, Verification: attendance.VerificationManual}
	first, err := owner.SaveAttendancePunch(ctx, admin.ID, punch)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := owner.SaveAttendancePunch(ctx, admin.ID, punch)
	if err != nil {
		t.Fatal(err)
	}
	// The twin holds the duplicate as received from the group.
	created, change, err := owner.PunchCorrectionForSync(ctx, duplicate.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := twin.ApplyRemotePunchCorrection(ctx, created, change, "Siège"); err != nil {
		t.Fatal(err)
	}

	if err := owner.DeleteAttendancePunch(ctx, admin.ID, duplicate.ID, "abc"); err == nil {
		t.Fatal("a reason under 5 characters must be refused")
	}
	if err := owner.DeleteAttendancePunch(ctx, admin.ID, duplicate.ID, "Doublon de saisie"); err != nil {
		t.Fatal(err)
	}
	if err := owner.DeleteAttendancePunch(ctx, admin.ID, duplicate.ID, "Doublon de saisie"); err == nil {
		t.Fatal("a deleted punch cannot be deleted twice")
	}
	page, err := owner.ListAttendancePunches(ctx, attendance.PunchFilter{From: "2026-12-10", To: "2026-12-10"})
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != first.ID {
		t.Fatalf("journal after delete = %+v, %v", page, err)
	}
	changes, err := owner.ListAttendancePunchChanges(ctx, duplicate.ID)
	if err != nil || len(changes) != 2 || changes[0].Action != "delete" || changes[0].Reason != "Doublon de saisie" {
		t.Fatalf("history = %+v, %v", changes, err)
	}
	if _, err := owner.SaveAttendancePunch(ctx, admin.ID, attendance.PunchInput{ID: duplicate.ID, EmployeeID: "EMP-001",
		OccurredAt: punch.OccurredAt, Direction: attendance.DirectionExit, Verification: attendance.VerificationManual,
		Reason: "Correction après coup"}); err == nil {
		t.Fatal("a deleted punch cannot be corrected")
	}

	// Another poste applies the deletion; a later batch never brings it back.
	voided, change, err := owner.PunchCorrectionForSync(ctx, duplicate.ID)
	if err != nil || change.Action != "delete" {
		t.Fatalf("sync record = %+v, %v", change, err)
	}
	if err := twin.ApplyRemotePunchCorrection(ctx, voided, change, "Siège"); err != nil {
		t.Fatal(err)
	}
	if err := twin.ApplyRemotePunches(ctx, []store.PunchSync{voided}); err != nil {
		t.Fatal(err)
	}
	twinPage, err := twin.ListAttendancePunches(ctx, attendance.PunchFilter{From: "2026-12-10", To: "2026-12-10"})
	if err != nil || twinPage.Total != 0 {
		t.Fatalf("twin journal after delete = %+v, %v", twinPage, err)
	}
	var walked int
	if err := twin.WalkPunchesForSync(ctx, "2026-12-01", func(store.PunchSync) error { walked++; return nil }); err != nil || walked != 0 {
		t.Fatalf("snapshot carries the deleted punch: %d, %v", walked, err)
	}
}

func TestAttendancePunchDeleteOfDevicePunchNeverComesBack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openStore(t)
	admin, err := database.CreateInitialAdmin(ctx, auth.CreateInput{
		Username: "admin", DisplayName: "Admin Paie", Password: "mot de passe robuste",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Upsert(ctx, validEmployee("EMP-001", "168764720")); err != nil {
		t.Fatal(err)
	}
	device, err := database.SaveAttendanceDevice(ctx, attendance.Device{
		Name: "Entrée", Model: "MB10-VL", Protocol: attendance.ProtocolStandalone,
		Host: "192.168.1.201", Port: 4370, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.LinkAttendanceEmployee(ctx, device.ID, "EMP-001", "42"); err != nil {
		t.Fatal(err)
	}
	raw := []attendance.RawPunch{{ExternalID: "42|2026-12-10T09:00:00", DeviceUserID: "42",
		OccurredAt: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC), Direction: attendance.DirectionEntry,
		Verification: attendance.VerificationFingerprint}}
	if _, err := database.ImportAttendancePunches(ctx, device.ID, raw); err != nil {
		t.Fatal(err)
	}
	filter := attendance.PunchFilter{From: "2026-12-01", To: "2026-12-31"}
	page, err := database.ListAttendancePunches(ctx, filter)
	if err != nil || len(page.Items) != 1 || page.Items[0].Source != "device" {
		t.Fatalf("page = %+v, %v", page, err)
	}
	id := page.Items[0].ID
	if err := database.DeleteAttendancePunch(ctx, admin.ID, id, "Pointage en double"); err != nil {
		t.Fatalf("device punch delete = %v", err)
	}
	// A device re-read and a batch from the group leave it deleted.
	again, err := database.ImportAttendancePunches(ctx, device.ID, raw)
	if err != nil || again.Imported != 0 {
		t.Fatalf("re-read = %+v, %v", again, err)
	}
	voided, _, err := database.PunchCorrectionForSync(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.ApplyRemotePunches(ctx, []store.PunchSync{voided}); err != nil {
		t.Fatal(err)
	}
	if page, _ := database.ListAttendancePunches(ctx, filter); page.Total != 0 {
		t.Fatalf("deleted device punch came back: %+v", page)
	}
	// « Afficher supprimés »: listed with who, when and why; exports never.
	filter.ShowDeleted = true
	shown, err := database.ListAttendancePunches(ctx, filter)
	if err != nil || len(shown.Items) != 1 || !shown.Items[0].Deleted || shown.Items[0].DeletedBy != "Admin Paie" ||
		shown.Items[0].DeleteReason != "Pointage en double" || shown.Items[0].DeletedAt == "" {
		t.Fatalf("shown deleted = %+v, %v", shown, err)
	}
	walked := 0
	if err := database.WalkAttendancePunches(ctx, filter, func(attendance.Punch) error { walked++; return nil }); err != nil || walked != 0 {
		t.Fatalf("export walks deleted punches: %d, %v", walked, err)
	}
}

// Closed month: no correction nor deletion, locally or from the group.
func TestAttendancePunchClosedMonthRefusesCorrectionAndDeletion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	owner, twin := openStore(t), openStore(t)
	admin, err := owner.CreateInitialAdmin(ctx, auth.CreateInput{
		Username: "admin", DisplayName: "Admin Paie", Password: "mot de passe robuste",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, database := range []*store.Store{owner, twin} {
		if err := database.Upsert(ctx, validEmployee("EMP-001", "168764720")); err != nil {
			t.Fatal(err)
		}
	}
	input := attendance.PunchInput{EmployeeID: "EMP-001", OccurredAt: "2026-11-10T09:00:00Z",
		Direction: attendance.DirectionEntry, Verification: attendance.VerificationManual}
	punch, err := owner.SaveAttendancePunch(ctx, admin.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	created, change, err := owner.PunchCorrectionForSync(ctx, punch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := twin.ApplyRemotePunchCorrection(ctx, created, change, "Siège"); err != nil {
		t.Fatal(err)
	}
	// The owner corrects then deletes while November is open; the twin
	// closes November before receiving them.
	edit := input
	edit.ID, edit.Direction, edit.Reason = punch.ID, attendance.DirectionExit, "Sens inversé"
	if _, err := owner.SaveAttendancePunch(ctx, admin.ID, edit); err != nil {
		t.Fatal(err)
	}
	edited, editChange, _ := owner.PunchCorrectionForSync(ctx, punch.ID)
	if err := owner.DeleteAttendancePunch(ctx, admin.ID, punch.ID, "Doublon de saisie"); err != nil {
		t.Fatal(err)
	}
	deleted, deleteChange, _ := owner.PunchCorrectionForSync(ctx, punch.ID)
	other, err := owner.SaveAttendancePunch(ctx, admin.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	for _, database := range []*store.Store{owner, twin} {
		if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-11"}); err != nil {
			t.Fatal(err)
		}
		if err := database.ClosePeriod(ctx, "2026-11"); err != nil {
			t.Fatal(err)
		}
	}
	if err := twin.ApplyRemotePunchCorrection(ctx, edited, editChange, "Siège"); !errors.Is(err, store.ErrPunchMonthClosed) {
		t.Fatalf("correction for a closed month applied: %v", err)
	}
	if err := twin.ApplyRemotePunchCorrection(ctx, deleted, deleteChange, "Siège"); !errors.Is(err, store.ErrPunchMonthClosed) {
		t.Fatalf("deletion for a closed month applied: %v", err)
	}
	page, err := twin.ListAttendancePunches(ctx, attendance.PunchFilter{From: "2026-11-01", To: "2026-11-30"})
	if err != nil || page.Total != 1 || page.Items[0].Direction != attendance.DirectionEntry {
		t.Fatalf("twin closed month changed: %+v, %v", page, err)
	}
	if err := owner.DeleteAttendancePunch(ctx, admin.ID, other.ID, "Doublon de saisie"); !errors.Is(err, store.ErrPunchMonthClosed) {
		t.Fatalf("local delete in a closed month: %v", err)
	}
	edit.ID = other.ID
	if _, err := owner.SaveAttendancePunch(ctx, admin.ID, edit); !errors.Is(err, store.ErrPunchMonthClosed) {
		t.Fatalf("local correction in a closed month: %v", err)
	}
	// Moving a December punch into the closed month is refused too.
	december, err := owner.SaveAttendancePunch(ctx, admin.ID, attendance.PunchInput{EmployeeID: "EMP-001",
		OccurredAt: "2026-12-02T09:00:00Z", Direction: attendance.DirectionEntry, Verification: attendance.VerificationManual})
	if err != nil {
		t.Fatal(err)
	}
	move := edit
	move.ID = december.ID
	if _, err := owner.SaveAttendancePunch(ctx, admin.ID, move); !errors.Is(err, store.ErrPunchMonthClosed) {
		t.Fatalf("correction into a closed month: %v", err)
	}
}

// New punches of a closed month: a manual add (local or from the group) is
// refused; clock reads are stored held, noticed, and counted once after the
// month is reopened (device re-read and group batch included).
func TestAttendanceClosedMonthHoldsClockPunchesAndRefusesManual(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	owner, twin := openStore(t), openStore(t)
	admin, err := owner.CreateInitialAdmin(ctx, auth.CreateInput{
		Username: "admin", DisplayName: "Admin Paie", Password: "mot de passe robuste",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, database := range []*store.Store{owner, twin} {
		if err := database.Upsert(ctx, validEmployee("EMP-001", "168764720")); err != nil {
			t.Fatal(err)
		}
	}
	manual := attendance.PunchInput{EmployeeID: "EMP-001", OccurredAt: "2026-11-10T09:00:00Z",
		Direction: attendance.DirectionEntry, Verification: attendance.VerificationManual}
	open, err := owner.SaveAttendancePunch(ctx, admin.ID, manual)
	if err != nil {
		t.Fatal(err)
	}
	created, createChange, _ := owner.PunchCorrectionForSync(ctx, open.ID)
	for _, database := range []*store.Store{owner, twin} {
		if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-11"}); err != nil {
			t.Fatal(err)
		}
		if err := database.ClosePeriod(ctx, "2026-11"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := owner.SaveAttendancePunch(ctx, admin.ID, manual); !errors.Is(err, store.ErrPunchMonthClosed) {
		t.Fatalf("manual add in a closed month: %v", err)
	}
	if err := twin.ApplyRemotePunchCorrection(ctx, created, createChange, "Siège"); !errors.Is(err, store.ErrPunchMonthClosed) {
		t.Fatalf("manual add from the group in a closed month: %v", err)
	}

	device, err := owner.SaveAttendanceDevice(ctx, attendance.Device{Name: "Entrée", Model: "MB10-VL",
		Protocol: attendance.ProtocolStandalone, Host: "192.168.1.201", Port: 4370, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.LinkAttendanceEmployee(ctx, device.ID, "EMP-001", "42"); err != nil {
		t.Fatal(err)
	}
	raw := []attendance.RawPunch{{ExternalID: "42|2026-11-12T08:00:00", DeviceUserID: "42",
		OccurredAt: time.Date(2026, 11, 12, 8, 0, 0, 0, time.UTC), Direction: attendance.DirectionEntry,
		Verification: attendance.VerificationFingerprint}}
	if result, err := owner.ImportAttendancePunches(ctx, device.ID, raw); err != nil || result.Imported != 1 {
		t.Fatalf("clock read of a closed month = %+v, %v", result, err)
	}
	november := attendance.PunchFilter{From: "2026-11-01", To: "2026-11-30"}
	count := func(database *store.Store) int64 {
		t.Helper()
		page, err := database.ListAttendancePunches(ctx, november)
		if err != nil {
			t.Fatal(err)
		}
		return page.Total
	}
	if got := count(owner); got != 1 {
		t.Fatalf("held clock punch counted in the closed month: %d", got)
	}
	notices, err := owner.DataNotices(ctx, store.DataNoticeQuery{Periods: true})
	if err != nil {
		t.Fatal(err)
	}
	noticed := false
	for _, notice := range notices.General {
		for _, field := range notice.Fields {
			noticed = noticed || (notice.EntityID == "2026-11" && field.Field == "attendanceHeld" && strings.HasPrefix(field.Message, "1 pointage"))
		}
	}
	if !noticed {
		t.Fatalf("no notice for the held punch: %+v", notices.General)
	}
	// The group receives it held too.
	ids, err := owner.PunchSyncIDsForDeviceUser(ctx, device.ID, "42")
	if err != nil {
		t.Fatal(err)
	}
	batch, err := owner.PunchesForSync(ctx, ids)
	if err != nil || len(batch) != 1 {
		t.Fatalf("batch = %+v, %v", batch, err)
	}
	if err := twin.ApplyRemotePunches(ctx, batch); err != nil {
		t.Fatal(err)
	}
	if got := count(twin); got != 0 {
		t.Fatalf("twin counted a punch of its closed month: %d", got)
	}
	// Reopened: counted once, a re-read and a batch replay add nothing.
	for _, database := range []*store.Store{owner, twin} {
		if err := database.ReopenPeriod(ctx, "2026-11"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := owner.ImportAttendancePunches(ctx, device.ID, raw); err != nil {
		t.Fatal(err)
	}
	if err := twin.ApplyRemotePunches(ctx, batch); err != nil {
		t.Fatal(err)
	}
	if got := count(owner); got != 2 {
		t.Fatalf("owner after reopen: %d punches, want 2", got)
	}
	if got := count(twin); got != 1 {
		t.Fatalf("twin after reopen: %d punches, want 1", got)
	}
}
