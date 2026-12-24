package relaysync

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/attendance"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/imgasset"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestPeriodCloseChangesAreChunkedUnderTheEventBudget(t *testing.T) {
	snapshots := map[string]string{}
	for i := 0; i < 300; i++ {
		id := "EMP-" + strings.Repeat("0", 3) + string(rune('A'+i%26)) + string(rune('A'+i/26))
		snapshots[id] = `{"id":"` + id + `","note":"` + strings.Repeat("x", 900) + `"}`
	}
	changes, err := PeriodCloseChanges(store.PeriodCloseData{Period: "2026-10", ClosedAt: "2026-11-01 10:00:00", Snapshots: snapshots})
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) < 3 || changes[len(changes)-1].Kind != KindPeriodClose {
		t.Fatalf("expected several chunks then the close marker, got %d", len(changes))
	}
	seen := 0
	for _, change := range changes[:len(changes)-1] {
		raw, _ := json.Marshal(change)
		if len(raw) > 160<<10 {
			t.Fatalf("chunk of %d bytes exceeds the event budget", len(raw))
		}
		var data PeriodSnapshots
		if err := json.Unmarshal(change.Data, &data); err != nil || change.Kind != KindPeriodSnapshots {
			t.Fatal(change.Kind, err)
		}
		seen += len(data.Snapshots)
	}
	var marker PeriodClose
	_ = json.Unmarshal(changes[len(changes)-1].Data, &marker)
	if seen != 300 || marker.Count != 300 || marker.Digest != store.SnapshotDigest(snapshots) {
		t.Fatalf("seen %d, marker %+v", seen, marker)
	}
}

// Month close/reopen/delete, site delete, leaves, punches and corrections go
// through the chain between two real databases and converge.
func TestStoreToStoreSyncOfLaterEntities(t *testing.T) {
	ctx := context.Background()
	relay := newFakeRelay(t)
	ownerDB, twinDB := openStore(t), openStore(t)
	options := func(db *store.Store) Options {
		return Options{Protocol: 1, ConfigPath: ConfigPath(t.TempDir()), State: StoreState{db}, Applier: StoreApplier{Target: db}}
	}
	owner, err := CreateGroup(ctx, options(ownerDB), relay.server.URL, "Société", "Siège")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := owner.IssueToken(ctx, "", RoleAdmin, nil, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	twin, err := JoinGroup(ctx, options(twinDB), token, "Jumeau")
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	enqueue := func(kind, site string, data any) {
		t.Helper()
		change, err := NewChange(kind, site, data)
		if err != nil {
			t.Fatal(err)
		}
		if err := owner.Enqueue(ctx, change); err != nil {
			t.Fatal(err)
		}
	}
	sync := func() {
		t.Helper()
		if err := owner.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if err := twin.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if status := twin.Status(ctx); status.Skipped != 0 || status.LastError != "" {
			t.Fatalf("twin apply errors: %+v", status)
		}
	}
	employees := []payroll.Employee{
		{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456", CNSS: "123456784",
			RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000, SiteID: "SITE-01"},
	}
	for _, employee := range employees {
		if err := ownerDB.Upsert(ctx, employee); err != nil {
			t.Fatal(err)
		}
		enqueue(KindEmployeeSave, employee.SiteID, employee)
	}
	if _, err := ownerDB.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-11"}); err != nil {
		t.Fatal(err)
	}
	enqueue(KindPeriodCreate, "*", store.CreatePeriodInput{Period: "2026-11"})
	sync()

	// The twin's master record drifts locally (not published): a close
	// recomputed there would differ, the synced snapshots must not.
	drift := employees[0]
	drift.GrossCentimes = 999_900
	if err := twinDB.Upsert(ctx, drift); err != nil {
		t.Fatal(err)
	}
	if err := ownerDB.ClosePeriod(ctx, "2026-11"); err != nil {
		t.Fatal(err)
	}
	closed, err := ownerDB.PeriodCloseSnapshots(ctx, "2026-11")
	if err != nil {
		t.Fatal(err)
	}
	changes, err := PeriodCloseChanges(closed)
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.Enqueue(ctx, changes...); err != nil {
		t.Fatal(err)
	}
	sync()
	twinClosed, err := twinDB.PeriodCloseSnapshots(ctx, "2026-11")
	if err != nil {
		t.Fatal(err)
	}
	if store.SnapshotDigest(twinClosed.Snapshots) != store.SnapshotDigest(closed.Snapshots) || twinClosed.ClosedAt != closed.ClosedAt {
		t.Fatalf("closed month differs:\nowner %v\ntwin  %v", closed, twinClosed)
	}
	ownerPeriod, _ := ownerDB.GetPeriod(ctx, "2026-11")
	twinPeriod, _ := twinDB.GetPeriod(ctx, "2026-11")
	if ownerPeriod.GrossCentimes != twinPeriod.GrossCentimes || twinPeriod.Status != store.PeriodClosed {
		t.Fatalf("totals differ: owner %+v twin %+v", ownerPeriod, twinPeriod)
	}

	// Reopen (twice: idempotent), then delete.
	if err := ownerDB.ReopenPeriod(ctx, "2026-11"); err != nil {
		t.Fatal(err)
	}
	enqueue(KindPeriodReopen, "*", PeriodRef{Period: "2026-11"})
	enqueue(KindPeriodReopen, "*", PeriodRef{Period: "2026-11"})
	sync()
	if period, _ := twinDB.GetPeriod(ctx, "2026-11"); period.Status != store.PeriodDraft {
		t.Fatalf("twin month not reopened: %+v", period)
	}
	if err := ownerDB.DeletePeriod(ctx, "2026-11"); err != nil {
		t.Fatal(err)
	}
	enqueue(KindPeriodDelete, "*", PeriodRef{Period: "2026-11"})
	enqueue(KindPeriodDelete, "*", PeriodRef{Period: "2026-11"})
	sync()
	if _, err := twinDB.GetPeriod(ctx, "2026-11"); err == nil {
		t.Fatal("twin month not deleted")
	}

	// Sites.
	if _, err := ownerDB.SaveSite(ctx, store.Site{ID: "SITE-03", Name: "Agadir", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	enqueue(KindSiteSave, "SITE-03", SiteData{ID: "SITE-03", Name: "Agadir", Enabled: true, Color: "#5B3FA6"})
	sync()
	if site, err := twinDB.SiteByID(ctx, "SITE-03"); err != nil || site.Color != "#5B3FA6" {
		t.Fatalf("site colour not synced: %+v %v", site, err)
	}
	// X	// twin keeps its colour and ignores what it does not know.
	enqueue(KindSiteSave, "SITE-03", json.RawMessage(`{"id":"SITE-03","name":"Agadir Port","enabled":true}`))
	sync()
	if site, err := twinDB.SiteByID(ctx, "SITE-03"); err != nil || site.Color != "#5B3FA6" || site.Name != "Agadir Port" {
		t.Fatalf("old-client site save: %+v %v", site, err)
	}
	// Pictures ride on site.save / employee.save: a pointer sets ("" removes),
	// no field (older clients, ordinary saves) keeps the twin's picture.
	logo, photo := testLogoAndPhoto(t)
	enqueue(KindSiteSave, "SITE-03", SiteData{ID: "SITE-03", Name: "Agadir Port", Enabled: true, Logo: &logo})
	sync()
	if site, _ := twinDB.SiteByID(ctx, "SITE-03"); site.Logo != logo {
		t.Fatal("site logo not synced")
	}
	enqueue(KindSiteSave, "SITE-03", SiteData{ID: "SITE-03", Name: "Agadir", Enabled: true})
	sync()
	if site, _ := twinDB.SiteByID(ctx, "SITE-03"); site.Logo != logo || site.Name != "Agadir" {
		t.Fatal("site save without logo dropped it")
	}
	none := ""
	enqueue(KindSiteSave, "SITE-03", SiteData{ID: "SITE-03", Name: "Agadir", Enabled: true, Logo: &none})
	sync()
	if site, _ := twinDB.SiteByID(ctx, "SITE-03"); site.Logo != "" {
		t.Fatal("site logo not removed")
	}
	nadia := employees[0]
	enqueue(KindEmployeeSave, nadia.SiteID, EmployeeSaveData{Employee: nadia, Photo: &photo})
	sync()
	if got, _ := twinDB.GetEmployeePhoto(ctx, "EMP-0001"); got != photo {
		t.Fatal("employee photo not synced")
	}
	enqueue(KindEmployeeSave, nadia.SiteID, nadia)
	sync()
	if got, _ := twinDB.GetEmployeePhoto(ctx, "EMP-0001"); got != photo {
		t.Fatal("employee save without photo dropped it")
	}
	enqueue(KindEmployeeSave, nadia.SiteID, EmployeeSaveData{Employee: nadia, Photo: &none})
	sync()
	if got, _ := twinDB.GetEmployeePhoto(ctx, "EMP-0001"); got != "" {
		t.Fatal("employee photo not removed")
	}
	if err := ownerDB.DeleteSite(ctx, "SITE-03"); err != nil {
		t.Fatal(err)
	}
	enqueue(KindSiteDelete, "SITE-03", SiteDelete{ID: "SITE-03"})
	sync()
	if _, err := twinDB.SiteByID(ctx, "SITE-03"); err == nil {
		t.Fatal("twin site not deleted")
	}

	// Leaves: create, update, delete by group-wide id.
	record, err := ownerDB.SaveLeave(ctx, store.LeaveInput{EmployeeID: "EMP-0001", LeaveType: "conge_paye", StartDate: "2026-12-01", EndDate: "2026-12-03", Days: 3})
	if err != nil {
		t.Fatal(err)
	}
	leave, _ := ownerDB.LeaveForSync(ctx, record.ID)
	enqueue(KindLeaveSave, "SITE-01", leave)
	sync()
	if got, err := twinDB.LeaveBySyncID(ctx, leave.SyncID); err != nil || got != leave {
		t.Fatalf("leave not synced: %+v %v", got, err)
	}
	if _, err := ownerDB.SaveLeave(ctx, store.LeaveInput{ID: record.ID, EmployeeID: "EMP-0001", LeaveType: "maladie", StartDate: "2026-12-01", EndDate: "2026-12-02", Days: 2}); err != nil {
		t.Fatal(err)
	}
	leave, _ = ownerDB.LeaveForSync(ctx, record.ID)
	enqueue(KindLeaveSave, "SITE-01", leave)
	sync()
	if got, _ := twinDB.LeaveBySyncID(ctx, leave.SyncID); got != leave {
		t.Fatalf("leave update not synced: %+v", got)
	}
	enqueue(KindLeaveDelete, "SITE-01", LeaveDelete{SyncID: leave.SyncID})
	sync()
	if _, err := twinDB.LeaveBySyncID(ctx, leave.SyncID); err == nil {
		t.Fatal("twin leave not deleted")
	}

	// Punches from a device, published twice (idempotent).
	device, err := ownerDB.SaveAttendanceDevice(ctx, attendance.Device{Name: "Entrée", Model: "MB10-VL", Protocol: attendance.ProtocolStandalone,
		SerialNumber: "CQZ7232460012", Host: "192.168.1.201", Port: 4370, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := ownerDB.LinkAttendanceEmployee(ctx, device.ID, "EMP-0001", "1"); err != nil {
		t.Fatal(err)
	}
	session, err := ownerDB.BeginAttendanceImport(ctx, device.ID)
	if err != nil {
		t.Fatal(err)
	}
	var raw []attendance.RawPunch
	for i := 0; i < 900; i++ {
		raw = append(raw, attendance.RawPunch{ExternalID: string(rune('a'+i%26)) + time.Duration(i).String(), DeviceUserID: "1",
			OccurredAt: time.Date(2026, 12, 1+i%28, 8, i%60, 0, 0, time.UTC), Direction: attendance.DirectionEntry, Verification: attendance.VerificationCard})
	}
	if _, err := session.ImportBatch(ctx, raw); err != nil {
		t.Fatal(err)
	}
	ids := session.TakeImported()
	if len(ids) != 900 || !strings.HasPrefix(ids[0], "d-") {
		t.Fatalf("imported ids %d %v", len(ids), ids[:1])
	}
	punches, err := ownerDB.PunchesForSync(ctx, ids)
	if err != nil {
		t.Fatal(err)
	}
	batches, err := PunchChanges(punches)
	if err != nil || len(batches) != 3 {
		t.Fatalf("punch batches %d %v", len(batches), err)
	}
	for round := 0; round < 2; round++ {
		if err := owner.Enqueue(ctx, batches...); err != nil {
			t.Fatal(err)
		}
		sync()
	}
	page, err := twinDB.ListAttendancePunches(ctx, attendance.PunchFilter{From: "2026-12-01", To: "2026-12-31", Limit: 1})
	if err != nil || page.Total != 900 {
		t.Fatalf("twin punches %+v %v", page.Total, err)
	}

	// A correction carries its audit record, attributed to the author.
	admin, err := ownerDB.CreateInitialAdmin(ctx, auth.CreateInput{Username: "admin", DisplayName: "Admin Paie", Password: "mot de passe robuste"})
	if err != nil {
		t.Fatal(err)
	}
	first, err := ownerDB.ListAttendancePunches(ctx, attendance.PunchFilter{From: "2026-12-01", To: "2026-12-31", Limit: 1})
	if err != nil || len(first.Items) != 1 {
		t.Fatal(err)
	}
	target := first.Items[0]
	corrected, err := ownerDB.SaveAttendancePunch(ctx, admin.ID, attendance.PunchInput{ID: target.ID, EmployeeID: "EMP-0001",
		OccurredAt: "2026-12-05T09:15:00Z", Direction: attendance.DirectionExit, Verification: attendance.VerificationManual, Reason: "Oubli de badge"})
	if err != nil {
		t.Fatal(err)
	}
	punch, change, err := ownerDB.PunchCorrectionForSync(ctx, corrected.ID)
	if err != nil || change.SyncID == "" {
		t.Fatal(change, err)
	}
	enqueue(KindPunchCorrect, "SITE-01", PunchCorrection{Punch: punch, Change: change})
	sync()
	twinPunches, err := twinDB.PunchesForSync(ctx, []string{punch.SyncID})
	if err != nil || len(twinPunches) != 1 || twinPunches[0].OccurredAt != "2026-12-05T09:15:00Z" || !twinPunches[0].Edited {
		t.Fatalf("correction not applied: %+v %v", twinPunches, err)
	}
	twinPage, _ := twinDB.ListAttendancePunches(ctx, attendance.PunchFilter{From: "2026-12-05", To: "2026-12-05", Limit: 200})
	var twinID int64
	for _, item := range twinPage.Items {
		if item.OccurredAt == "2026-12-05T09:15:00Z" && item.Edited {
			twinID = item.ID
		}
	}
	history, err := twinDB.ListAttendancePunchChanges(ctx, twinID)
	if err != nil || len(history) != 1 || history[0].Reason != "Oubli de badge" || !strings.Contains(history[0].ChangedBy, "Admin Paie") {
		t.Fatalf("twin audit trail %+v %v", history, err)
	}

	// A remote site delete never orphans the twin's employees: the twin keeps
	// the site and its employee and reports the refusal as a sync error.
	if _, err := ownerDB.SaveSite(ctx, store.Site{ID: "SITE-04", Name: "Fès", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	enqueue(KindSiteSave, "SITE-04", SiteData{ID: "SITE-04", Name: "Fès", Enabled: true})
	sync()
	local := payroll.Employee{ID: "EMP-0040", FirstName: "Rachid", LastName: "Amrani", CIN: "AB654321", CNSS: "",
		RIB: "011780000099999999999903", DaysWorked: 26, GrossCentimes: 700_000, SiteID: "SITE-04"}
	if err := twinDB.Upsert(ctx, local); err != nil {
		t.Fatal(err)
	}
	if err := ownerDB.DeleteSite(ctx, "SITE-04"); err != nil {
		t.Fatal(err)
	}
	enqueue(KindSiteDelete, "SITE-04", SiteDelete{ID: "SITE-04"})
	if err := owner.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if err := twin.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	// Refused by the twin's data: quarantined with its code, not a silent skip.
	quarantined, err := twinDB.ListQuarantinedChanges(ctx, 10)
	if err != nil || len(quarantined) != 1 || quarantined[0].FaultCode != FaultApplyRefused ||
		!strings.Contains(quarantined[0].Detail, "Ce site a encore 1 salarié(s)") {
		t.Fatalf("refused remote site delete not quarantined: %+v %v", quarantined, err)
	}
	if _, err := twinDB.SiteByID(ctx, "SITE-04"); err != nil {
		t.Fatalf("twin site deleted under its employee: %v", err)
	}
	if got, err := twinDB.GetEmployee(ctx, "EMP-0040"); err != nil || got.SiteID != "SITE-04" {
		t.Fatalf("twin employee %+v %v", got, err)
	}
}

func testLogoAndPhoto(t *testing.T) (string, string) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 300, 300))
	for i := range img.Pix {
		img.Pix[i] = uint8(i * 13)
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, img); err != nil {
		t.Fatal(err)
	}
	logo, err := imgasset.SiteLogo(raw.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	photo, err := imgasset.EmployeePhoto(raw.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(logo), base64.StdEncoding.EncodeToString(photo)
}
