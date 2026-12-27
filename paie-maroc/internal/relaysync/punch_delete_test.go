package relaysync

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/attendance"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// jsonKeys lists the keys of a JSON object and of its nested objects.
func jsonKeys(t *testing.T, raw []byte) []string {
	t.Helper()
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for key, value := range top {
		keys = append(keys, key)
		var inner map[string]json.RawMessage
		if json.Unmarshal(value, &inner) == nil {
			for field := range inner {
				keys = append(keys, key+"."+field)
			}
		}
	}
	sort.Strings(keys)
	return keys
}

// A punch deletion is a punch.correct carrying the « delete » history row:
// the same wire fields as a correction (a poste of model v4 decodes it
// strictly, records the reason and keeps the punch), and a poste of this
// model applies it as a deletion that a later batch does not undo.
func TestPunchDeleteSyncsAsCorrectionAndStaysDeleted(t *testing.T) {
	ctx := context.Background()
	ownerDB, twinDB := openStore(t), openStore(t)
	admin, err := ownerDB.CreateInitialAdmin(ctx, auth.CreateInput{Username: "admin", DisplayName: "Admin", Password: "mot de passe robuste"})
	if err != nil {
		t.Fatal(err)
	}
	employee := payroll.Employee{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456", CNSS: "123456784",
		RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000, SiteID: "SITE-01"}
	for _, db := range []*store.Store{ownerDB, twinDB} {
		if err := db.Upsert(ctx, employee); err != nil {
			t.Fatal(err)
		}
	}
	applier := StoreApplier{Target: twinDB}
	author := Member{Kid: "kid-owner", Label: "Siège", Role: RoleOwner, Sites: "*"}
	publish := func(id int64) Change {
		t.Helper()
		punch, record, err := ownerDB.PunchCorrectionForSync(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		change, err := NewChange(KindPunchCorrect, "SITE-01", PunchCorrection{Punch: punch, Change: record})
		if err != nil {
			t.Fatal(err)
		}
		stampSchema(&change)
		if err := applier.Apply(ctx, author, change); err != nil {
			t.Fatal(err)
		}
		return change
	}
	created, err := ownerDB.SaveAttendancePunch(ctx, admin.ID, attendance.PunchInput{EmployeeID: employee.ID,
		OccurredAt: "2026-12-10T09:00:00Z", Direction: attendance.DirectionEntry, Verification: attendance.VerificationManual})
	if err != nil {
		t.Fatal(err)
	}
	creation := publish(created.ID)
	if err := ownerDB.DeleteAttendancePunch(ctx, admin.ID, created.ID, "Doublon de saisie"); err != nil {
		t.Fatal(err)
	}
	deletion := publish(created.ID)
	if got, want := jsonKeys(t, deletion.Data), jsonKeys(t, creation.Data); !reflect.DeepEqual(got, want) {
		t.Fatalf("deletion wire fields %v, correction %v: an older poste would refuse it", got, want)
	}
	older := deletion
	older.SV, older.Ext = 4, nil
	if fault := CheckChange(older); fault != nil {
		t.Fatalf("deletion read with model v4: %v", fault)
	}

	page, err := twinDB.ListAttendancePunches(ctx, attendance.PunchFilter{From: "2026-12-10", To: "2026-12-10"})
	if err != nil || page.Total != 0 {
		t.Fatalf("twin journal after the deletion = %+v, %v", page, err)
	}
	var data PunchCorrection
	if err := json.Unmarshal(deletion.Data, &data); err != nil {
		t.Fatal(err)
	}
	batch, err := NewChange(KindPunchBatch, "SITE-01", PunchBatch{Punches: []store.PunchSync{data.Punch}})
	if err != nil {
		t.Fatal(err)
	}
	stampSchema(&batch)
	if err := applier.Apply(ctx, author, batch); err != nil {
		t.Fatal(err)
	}
	if page, _ := twinDB.ListAttendancePunches(ctx, attendance.PunchFilter{From: "2026-12-10", To: "2026-12-10"}); page.Total != 0 {
		t.Fatalf("a later batch brought the deleted punch back: %+v", page)
	}

	// December closed on the twin: a correction made meanwhile on the owner
	// is refused there and quarantined, nothing written.
	other, err := ownerDB.SaveAttendancePunch(ctx, admin.ID, attendance.PunchInput{EmployeeID: employee.ID,
		OccurredAt: "2026-12-11T09:00:00Z", Direction: attendance.DirectionEntry, Verification: attendance.VerificationManual})
	if err != nil {
		t.Fatal(err)
	}
	publish(other.ID)
	if _, err := twinDB.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-12"}); err != nil {
		t.Fatal(err)
	}
	if err := twinDB.ClosePeriod(ctx, "2026-12"); err != nil {
		t.Fatal(err)
	}
	if _, err := ownerDB.SaveAttendancePunch(ctx, admin.ID, attendance.PunchInput{ID: other.ID, EmployeeID: employee.ID,
		OccurredAt: "2026-12-11T09:00:00Z", Direction: attendance.DirectionExit, Verification: attendance.VerificationManual,
		Reason: "Sens inversé"}); err != nil {
		t.Fatal(err)
	}
	punch, record, err := ownerDB.PunchCorrectionForSync(ctx, other.ID)
	if err != nil {
		t.Fatal(err)
	}
	late, err := NewChange(KindPunchCorrect, "SITE-01", PunchCorrection{Punch: punch, Change: record})
	if err != nil {
		t.Fatal(err)
	}
	stampSchema(&late)
	var fault *Fault
	if err := applier.Apply(ctx, author, late); !errors.As(err, &fault) || fault.Code != FaultApplyRefused || !errors.Is(err, store.ErrPunchMonthClosed) {
		t.Fatalf("correction for a closed month: %v", err)
	}
	if page, _ := twinDB.ListAttendancePunches(ctx, attendance.PunchFilter{From: "2026-12-11", To: "2026-12-11"}); page.Total != 1 || page.Items[0].Direction != attendance.DirectionEntry {
		t.Fatalf("closed month changed by a late correction: %+v", page)
	}
}
