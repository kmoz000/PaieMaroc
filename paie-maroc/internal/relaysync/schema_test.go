package relaysync

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/deviceid"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// validSamples holds one conforming value per kind of the data model.
func validSamples() map[string]any {
	employee := baseEmployee()
	return map[string]any{
		KindSettingsSave:         store.CompanySettings{Name: "Valori SARL", City: "Agadir"},
		KindSiteSave:             SiteData{ID: "SITE-02", Name: "Agadir", Enabled: true},
		KindDeviceAuthorize:      DeviceGrant{DeviceID: deviceid.Derive("m"), Kid: strings.Repeat("a", 32), Role: RolePaie, Sites: "*", Kind: InstallClone, Status: "authorized", At: 1},
		KindSiteDelete:           SiteDelete{ID: "SITE-02"},
		KindSiteIdentitySave:     SiteIdentityData{SiteID: "SITE-02", Identity: store.SiteIdentity{LegalName: "Valori Agadir"}},
		KindEmployeeSave:         employee,
		KindEmployeeDelete:       EmployeeDelete{ID: "EMP-0001"},
		KindPeriodCreate:         store.CreatePeriodInput{Period: "2026-11", CopyFrom: "2026-10"},
		KindPeriodEmployeeSave:   PeriodEmployee{Period: "2026-10", Employee: employee},
		KindPeriodEmployeeRemove: PeriodEmployeeRemove{Period: "2026-10", EmployeeID: "EMP-0001"},
		KindNavetteSave: NavetteData{SiteID: "SITE-01", Month: "2026-10",
			Entries: []store.NavetteEntry{{SiteID: "SITE-01", Month: "2026-10", EmployeeID: "EMP-0001", Day: 3, Code: "CP"}}},
		KindPeriodSnapshots:        PeriodSnapshots{CloseID: "c1", Period: "2026-10", Snapshots: map[string]string{"EMP-0001": "x"}},
		KindPeriodClose:            PeriodClose{CloseID: "c1", Period: "2026-10", ClosedAt: "2026-11-01T00:00:00Z", Count: 1, Digest: "d"},
		KindPeriodReopen:           PeriodRef{Period: "2026-10"},
		KindPeriodDelete:           PeriodRef{Period: "2026-10"},
		KindLeaveSave:              store.LeaveSync{SyncID: "l1", EmployeeID: "EMP-0001", LeaveType: "conge_paye", StartDate: "2026-10-20", EndDate: "2026-10-21", Days: 2, Status: "approved"},
		KindLeaveDelete:            LeaveDelete{SyncID: "l1"},
		KindPunchBatch:             PunchBatch{Punches: []store.PunchSync{{SyncID: "p1", EmployeeID: "EMP-0001"}}},
		KindPunchCorrect:           PunchCorrection{Punch: store.PunchSync{SyncID: "p1", EmployeeID: "EMP-0001"}},
		KindUserDirectory:          UserDirectory{PublishedAt: "2026-10-01T00:00:00Z"},
		KindUserCommand:            store.UserCommand{CommandID: "cmd1", Op: "create", Username: "amina"},
		KindMatriculeScheme:        store.MatriculeScheme{},
		KindInstallationCode:       InstallationCode{Code: "AG"},
		KindLetterheadSave:         hrdocs.Letterhead{Tagline: "Paie & RH"},
		KindDocTemplatesSave:       []hrdocs.Template{{ID: "perso_1", Title: "Attestation", Body: "<p>Texte</p>", Format: "html"}},
		KindDocTemplateSave:        DocTemplateData{ID: "perso_1", Template: &hrdocs.Template{ID: "perso_1", Title: "Attestation", Body: "<p>Texte</p>", Format: "html"}},
		KindBlobChunk:              BlobChunk{BlobID: "b1", Inner: KindLetterheadSave, Site: "*", Seq: 0, Total: 2, Data: "eyJ0"},
		KindTalentDelete:           TalentDelete{ID: "t1", At: "2026-10-01T00:00:00Z"},
		KindTalentOnboardingDelete: TalentDelete{ID: "t1", At: "2026-10-01T00:00:00Z"},
		KindReminderMarkSave:       payroll.ReminderMark{EmployeeID: "EMP-0001", Kind: "medical", Year: 2026, DueDate: "2026-12-01"},
		KindSessionClaim:           SessionClaim{Account: "a1", Username: "amina", At: 1, Session: "s1"},
		KindPeriodArchive:          PeriodArchive{CloseID: "c1", Period: "2026-10", GZ: "H4sI"},
		KindPeriodArchiveClose:     PeriodCloseV2{CloseID: "c1", Period: "2026-10", ClosedAt: "2026-11-01T00:00:00Z"},
		KindCNSSSituationSave:      CNSSSituation{Period: "2026-10", CNSS: "123456789", Code: "SO"},
	}
}

func strictChange(t *testing.T, kind string, data any) Change {
	t.Helper()
	change, err := NewChange(kind, "SITE-01", data)
	if err != nil {
		t.Fatal(err)
	}
	change.SV = SchemaVersion
	return change
}

// Every kind the protocol knows has a model, and every model a kind.
func TestSchemaCoversEveryKind(t *testing.T) {
	for kind := range kindScope {
		if _, ok := schemas[kind]; !ok {
			t.Errorf("kind %s has no data model", kind)
		}
	}
	for kind := range schemas {
		if ScopeOf(kind) == "" {
			t.Errorf("model for unknown kind %s", kind)
		}
	}
}

// Round trip: the zero value of every model encodes and decodes strictly
// (no unknown field, no shape error), and the samples conform entirely.
func TestSchemaRoundTripEveryKind(t *testing.T) {
	samples := validSamples()
	for _, kind := range SchemaKinds() {
		raw, err := json.Marshal(schemas[kind].newData())
		if err != nil {
			t.Fatal(err)
		}
		fault := CheckChange(Change{Kind: kind, Site: "SITE-01", Data: raw, SV: SchemaVersion})
		if fault != nil && (fault.Code == FaultUnknownField || fault.Code == FaultMalformed) {
			t.Errorf("%s: zero value does not round-trip: %v", kind, fault)
		}
		sample, ok := samples[kind]
		if !ok {
			continue // talents: covered by the store tests
		}
		change := strictChange(t, kind, sample)
		if fault := CheckChange(change); fault != nil {
			t.Errorf("%s: valid sample refused: %v", kind, fault)
		}
		// Through the wire form (Change JSON) too.
		wired, _ := json.Marshal(change)
		var back Change
		if err := json.Unmarshal(wired, &back); err != nil || back.SV != SchemaVersion {
			t.Fatalf("%s: wire round trip %v (sv %d)", kind, err, back.SV)
		}
		if fault := CheckChange(back); fault != nil {
			t.Errorf("%s: wire round trip refused: %v", kind, fault)
		}
	}
}

func withField(t *testing.T, change Change, field string, value any) Change {
	t.Helper()
	var top map[string]any
	if err := json.Unmarshal(change.Data, &top); err != nil {
		t.Fatal(err)
	}
	if value == nil {
		delete(top, field)
	} else {
		top[field] = value
	}
	change.Data, _ = json.Marshal(top)
	return change
}

func TestSchemaFaults(t *testing.T) {
	leave := strictChange(t, KindLeaveSave, validSamples()[KindLeaveSave])
	site := strictChange(t, KindSiteSave, validSamples()[KindSiteSave])
	for _, tc := range []struct {
		name   string
		change Change
		code   string
		field  string
	}{
		{"unknown field", withField(t, leave, "salaryHidden", 1), FaultUnknownField, "salaryHidden"},
		{"missing sync id", withField(t, leave, "syncId", nil), FaultInvalidValue, ""},
		{"wrong type", withField(t, leave, "days", "deux"), FaultInvalidValue, "days"},
		{"out of range", withField(t, leave, "days", 900), FaultInvalidValue, "days"},
		{"bad enum", withField(t, leave, "leaveType", "vacances"), FaultInvalidValue, "leaveType"},
		{"bad date", withField(t, leave, "startDate", "20/10/2026"), FaultInvalidValue, "startDate"},
		{"end before start", withField(t, leave, "endDate", "2026-10-01"), FaultInvalidValue, "endDate"},
		{"site without name", withField(t, site, "name", ""), FaultInvalidValue, "name"},
		{"site bad RIB", withField(t, site, "rib", "123"), FaultInvalidValue, "rib"},
		{"not JSON", Change{Kind: KindLeaveSave, Data: json.RawMessage(`{"syncId":`), SV: 1}, FaultMalformed, ""},
		{"null data", Change{Kind: KindLeaveSave, Data: json.RawMessage(`null`), SV: 1}, FaultMissingField, "data"},
		{"unknown kind", Change{Kind: "salary.leak", Data: json.RawMessage(`{}`), SV: 1}, FaultUnknownKind, ""},
		{"period missing", strictChange(t, KindPeriodReopen, PeriodRef{}), FaultInvalidValue, "period"},
		{"delete without id", strictChange(t, KindEmployeeDelete, EmployeeDelete{}), FaultMissingField, "id"},
		{"navette bad day", strictChange(t, KindNavetteSave, NavetteData{SiteID: "SITE-01", Month: "2026-02",
			Entries: []store.NavetteEntry{{EmployeeID: "E1", Day: 30, Code: "P"}}}), FaultInvalidValue, "day"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fault := CheckChange(tc.change)
			if fault == nil {
				t.Fatal("accepted")
			}
			if fault.Code != tc.code || (tc.field != "" && fault.Field != tc.field) {
				t.Fatalf("fault %v, want %s on %q", fault, tc.code, tc.field)
			}
			// Never the value in the fault (personal data).
			if strings.Contains(fault.Error(), "deux") || strings.Contains(fault.Error(), "20/10/2026") {
				t.Fatalf("fault leaks the value: %v", fault)
			}
		})
	}
}

// 0.5.x postes (no SV) keep working: unknown fields are ignored, values
// still checked.
func TestSchemaLegacyChangesStayLenient(t *testing.T) {
	legacy := strictChange(t, KindLeaveSave, validSamples()[KindLeaveSave])
	legacy.SV = 0
	if fault := CheckChange(withField(t, legacy, "oldField", "x")); fault != nil {
		t.Fatalf("legacy change with a retired field refused: %v", fault)
	}
	if fault := CheckChange(withField(t, legacy, "days", -1)); fault == nil || fault.Code != FaultInvalidValue {
		t.Fatalf("legacy invalid value accepted: %v", fault)
	}
}

// A newer model's change: the fields it declares as added are set aside;
// an undeclared unknown field means a model this poste cannot read.
func TestSchemaNewerVersion(t *testing.T) {
	newer := strictChange(t, KindLeaveSave, validSamples()[KindLeaveSave])
	newer.SV = SchemaVersion + 1
	declared := withField(t, newer, "halfDay", true)
	declared.Ext = map[string]int{"halfDay": SchemaVersion + 1}
	if fault := CheckChange(declared); fault != nil {
		t.Fatalf("declared newer field refused: %v", fault)
	}
	undeclared := withField(t, newer, "halfDay", true)
	if fault := CheckChange(undeclared); fault == nil || fault.Code != FaultSchemaTooNew {
		t.Fatalf("undeclared newer field: %v", fault)
	}
}

// A malformed change is never published: Enqueue refuses it and queues
// the conforming ones.
func TestEnqueueRefusesNonConformingChanges(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	owner.engine.laxSchema = false
	good := strictChange(t, KindLeaveDelete, LeaveDelete{SyncID: "l1"})
	bad := strictChange(t, KindLeaveDelete, LeaveDelete{})
	if err := owner.engine.Enqueue(context.Background(), bad); err == nil {
		t.Fatal("malformed change queued")
	}
	if err := owner.engine.Enqueue(context.Background(), good, bad); err != nil {
		t.Fatal(err)
	}
	items, _ := owner.state.RelayOutbox(context.Background(), "", 10)
	if len(items) != 1 {
		t.Fatalf("%d queued, want only the conforming one", len(items))
	}
	var queued Change
	_ = json.Unmarshal(items[0].Change, &queued)
	if queued.SV != SchemaVersion {
		t.Fatalf("queued without the model version: %+v", queued)
	}
}

// A faulty change from another poste is quarantined and nothing of it is
// written; a change failing midway in the store leaves nothing behind.
func TestStrictApplyQuarantinesWithoutPartialApply(t *testing.T) {
	db := openStore(t)
	ctx := context.Background()
	author := Member{Kid: "kid-main", Label: "Siège", Role: RoleOwner, Sites: "*", Kind: InstallMain}
	applier := StoreApplier{Target: db}
	employee := baseEmployee()
	if err := applier.ApplyStrict(ctx, author, strictChange(t, KindEmployeeSave, employee)); err != nil {
		t.Fatalf("valid employee: %v", err)
	}
	// Unknown field: quarantined, the employee untouched.
	tampered := withField(t, strictChange(t, KindEmployeeSave, func() payroll.Employee {
		e := employee
		e.FirstName = "Pirate"
		return e
	}()), "bonusSecret", 1)
	tampered.At = 2_000_000_000_000
	err := applier.ApplyStrict(withEventMeta(ctx, Event{Seq: 42}), author, tampered)
	var fault *Fault
	if !errors.As(err, &fault) || fault.Code != FaultUnknownField {
		t.Fatalf("tampered change: %v", err)
	}
	if got, _ := db.GetEmployee(ctx, employee.ID); got.FirstName != employee.FirstName {
		t.Fatalf("quarantined change applied: %q", got.FirstName)
	}
	rows, err := db.ListQuarantinedChanges(ctx, 10)
	if err != nil || len(rows) != 1 || rows[0].FaultCode != FaultUnknownField || rows[0].EventSeq != 42 ||
		rows[0].AuthorKid != "kid-main" || rows[0].Field != "bonusSecret" {
		t.Fatalf("quarantine rows %+v (%v)", rows, err)
	}
	// Replayed (restart): counted once.
	_ = applier.ApplyStrict(withEventMeta(ctx, Event{Seq: 42}), author, tampered)
	if n, _ := db.CountQuarantinedChanges(ctx); n != 1 {
		t.Fatalf("quarantine count %d after a replay, want 1", n)
	}
	// A conforming change failing in the store (author outside the site):
	// its clocks and change-log row are rolled back with it.
	branch := Member{Kid: "kid-branch", Label: "Agadir", Role: RoleAdmin, Sites: "SITE-02", Kind: InstallBranch}
	moved := employee
	moved.FirstName = "Hors périmètre"
	outside := strictChange(t, KindEmployeeSave, moved)
	outside.At = 2_100_000_000_000
	if err := applier.ApplyStrict(ctx, branch, outside); err == nil {
		t.Fatal("change outside the author's sites applied")
	}
	clocks, _ := db.EntityClocks(ctx, []string{"emp:" + employee.ID})
	if clock := clocks["emp:"+employee.ID]; clock.At == outside.At {
		t.Fatalf("clock of a refused change kept: %+v", clock)
	}
}

// Concurrent strict applies of the same record converge on the newest
// write (transactions do not interleave half-writes).
func TestStrictApplyConcurrent(t *testing.T) {
	db := openStore(t)
	ctx := context.Background()
	author := Member{Kid: "kid-main", Label: "Siège", Role: RoleOwner, Sites: "*", Kind: InstallMain}
	applier := StoreApplier{Target: db}
	done := make(chan error, 20)
	for i := 0; i < 20; i++ {
		go func(i int) {
			e := baseEmployee()
			e.JobTitle = "Poste " + string(rune('A'+i))
			change := strictChange(t, KindEmployeeSave, e)
			change.At = int64(1_900_000_000_000 + i)
			done <- applier.ApplyStrict(ctx, author, change)
		}(i)
	}
	for i := 0; i < 20; i++ {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	got, err := db.GetEmployee(ctx, "EMP-0001")
	if err != nil || got.JobTitle != "Poste "+string(rune('A'+19)) {
		t.Fatalf("job title %q, want the newest (%v)", got.JobTitle, err)
	}
}
