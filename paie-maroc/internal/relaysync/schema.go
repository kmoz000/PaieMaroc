package relaysync

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/deviceid"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/talents"
)

// Strict data model of the synchronised changes (TR-069 style: a fixed,
// versioned set of parameters per object). Every change kind has one Go
// type, the version of the model, and a validator applying the save rules
// of the record (never payroll.Validate tightened: what a save accepts here
// is accepted). A change is checked when it is queued (a malformed change is
// never published) and before it is applied (a faulty one is quarantined
// with a stable fault code, never applied, not even in part).
//
// Versions and interoperability. A change carries the model version it was
// written with (Change.SV) and, from version 2 on, the fields its newer
// version added (Change.Ext, field → version). The receiver decodes it
// strictly (an unknown field is a fault) except:
//   - a change without SV (0.5.x postes, before the strict model): unknown
//     fields are ignored, as before, but types and values are checked;
//   - a change of a newer version: the fields it lists in Ext are set aside,
//     the rest is decoded strictly; an unknown field it does not list means
//     a model this poste cannot read (SYNC_SCHEMA_TOO_NEW).

// SchemaVersion is the version of the data model written by this build.
const SchemaVersion = 5 // 2: doc_template.save (one template); half days and hourly pay (employeeAdded); 3: employee_document.save, blob.site_chunk; 4: daily pay and the prime d'ancienneté choice (employeeAdded, settingsAdded); 5: punch deletion (punch.correct with the « delete » action, no new field); also employee.renumber (« Réordonner les matricules ») and the renumber generation of every change (Change.RG)

// Fault codes (stable: logged, stored in the quarantine, shown to support).
const (
	FaultMalformed    = "SYNC_MALFORMED"      // not JSON, or not the expected shape
	FaultUnknownField = "SYNC_UNKNOWN_FIELD"  // a field outside the kind's model
	FaultMissingField = "SYNC_MISSING_FIELD"  // a required field absent or empty
	FaultInvalidValue = "SYNC_INVALID_VALUE"  // a value refused by the save rules
	FaultSchemaTooNew = "SYNC_SCHEMA_TOO_NEW" // written by a newer, unreadable model
	FaultUnknownKind  = "SYNC_UNKNOWN_KIND"   // no model for this kind
	// FaultApplyRefused: a conforming change this poste's data refused
	// (a rule of the store, a site or employee it does not know...).
	FaultApplyRefused = "SYNC_APPLY_REFUSED"
)

// Fault is a change refused by the data model. It names the field, never
// the value (payloads may hold personal data).
type Fault struct {
	Code   string
	Kind   string
	Entity string
	Field  string
	Detail string
	// Err: the refusal behind FaultApplyRefused (errors.Is still matches).
	Err error
}

func (fault *Fault) Unwrap() error { return fault.Err }

func (fault *Fault) Error() string {
	text := fault.Code + " " + fault.Kind
	if fault.Entity != "" {
		text += " " + fault.Entity
	}
	if fault.Field != "" {
		text += " (" + fault.Field + ")"
	}
	if fault.Detail != "" {
		text += ": " + fault.Detail
	}
	return text
}

// kindSchema is the model of one change kind.
type kindSchema struct {
	// newData returns a pointer to the kind's data type.
	newData func() any
	// validate checks the decoded data with the record's save rules.
	validate func(data any) error
	// added lists the fields added after version 1 (field → version).
	added map[string]int
}

// employeeAdded lists the payroll.Employee fields added after version 1
// (in employee.save, and in the "employee" record of period.employee.save):
// half days (navette) and hourly pay. A poste of an older model sets them
// aside (they are omitted when empty, so ordinary records are unchanged).
var employeeAdded = map[string]int{
	"halfDay": 2, "hourlyPaid": 2, "hourlyRateCentimes": 2, "hoursWorked": 2,
	"dailyPaid": 4, "dailyRateCentimes": 4, "seniorityMode": 4, "seniorityOff": 4, "cnssDays": 4,
}

// settingsAdded lists the CompanySettings fields added after version 1: the
// company's prime d'ancienneté default (absent = applied).
var settingsAdded = map[string]int{"seniorityBonusOff": 4}

// withAdded returns schema with the fields added after version 1.
func withAdded(schema kindSchema, added map[string]int) kindSchema {
	schema.added = added
	return schema
}

// AddedSince reports a field a model of version sv did not know: such a
// change cannot have emptied it (its absence is not a clear).
func AddedSince(kind, field string, sv int) bool {
	version, ok := schemas[kind].added[field]
	return ok && version > max(sv, 1)
}

func schemaOf[T any](validate func(*T) error) kindSchema {
	return kindSchema{
		newData: func() any { return new(T) },
		validate: func(data any) error {
			if validate == nil {
				return nil
			}
			return validate(data.(*T))
		},
	}
}

var (
	periodPattern = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)
	errRequired   = errors.New("requis")
)

// required returns a missing-field error for the first empty value.
func required(fields ...string) error {
	for i := 0; i+1 < len(fields); i += 2 {
		if strings.TrimSpace(fields[i+1]) == "" {
			return &fieldError{field: fields[i], err: errRequired}
		}
	}
	return nil
}

// fieldError ties a validation error to its field.
type fieldError struct {
	field string
	err   error
}

func (e *fieldError) Error() string { return e.field + ": " + e.err.Error() }
func (e *fieldError) Unwrap() error { return e.err }

func invalid(field, format string, args ...any) error {
	return &fieldError{field: field, err: fmt.Errorf(format, args...)}
}

func validPeriod(field, period string) error {
	if !periodPattern.MatchString(strings.TrimSpace(period)) {
		return invalid(field, "mois invalide (AAAA-MM)")
	}
	return nil
}

func validDate(field, value string) error {
	if _, err := time.Parse("2006-01-02", strings.TrimSpace(value)); err != nil {
		return invalid(field, "date invalide (AAAA-MM-JJ)")
	}
	return nil
}

// employeeIssues applies the checks a store save of an employee applies
// (payroll.Validate: what cannot be computed is refused, nothing more).
func employeeIssues(employee payroll.Employee) error {
	if err := required("id", employee.ID); err != nil {
		return err
	}
	if issues := payroll.Validate(employee); len(issues) > 0 {
		return invalid(issues[0].Field, "%s", issues[0].Message)
	}
	return nil
}

var schemas = map[string]kindSchema{
	KindSettingsSave: withAdded(schemaOf(func(settings *store.CompanySettings) error { return settings.Validate() }), settingsAdded),
	KindSiteSave: schemaOf(func(site *SiteData) error {
		// The colour is not checked: an unknown colour is ignored on apply.
		return store.ValidateSite(store.Site{ID: site.ID, Name: site.Name, Address: site.Address,
			CNSSAffiliate: site.CNSSAffiliate, RIB: site.RIB})
	}),
	KindSiteDelete: schemaOf(func(data *SiteDelete) error { return required("id", data.ID) }),
	KindSiteIdentitySave: schemaOf(func(data *SiteIdentityData) error {
		if err := required("siteId", data.SiteID); err != nil {
			return err
		}
		return store.ValidateSiteIdentity(data.Identity)
	}),
	KindEmployeeSave:   withAdded(schemaOf(func(data *EmployeeSaveData) error { return employeeIssues(data.Employee) }), employeeAdded),
	KindEmployeeDelete: schemaOf(func(data *EmployeeDelete) error { return required("id", data.ID) }),
	KindPeriodCreate: schemaOf(func(data *store.CreatePeriodInput) error {
		if err := validPeriod("period", data.Period); err != nil {
			return err
		}
		if data.CopyFrom != "" {
			return validPeriod("copyFrom", data.CopyFrom)
		}
		return nil
	}),
	KindPeriodEmployeeSave: withAdded(schemaOf(func(data *PeriodEmployee) error {
		if err := validPeriod("period", data.Period); err != nil {
			return err
		}
		return employeeIssues(data.Employee)
	}), employeeAdded),
	KindPeriodEmployeeRemove: schemaOf(func(data *PeriodEmployeeRemove) error {
		if err := validPeriod("period", data.Period); err != nil {
			return err
		}
		return required("employeeId", data.EmployeeID)
	}),
	KindNavetteSave: schemaOf(func(data *NavetteData) error {
		return store.ValidateNavetteEntries(data.Month, data.Entries)
	}),
	KindPeriodSnapshots: schemaOf(func(data *PeriodSnapshots) error {
		if err := required("closeId", data.CloseID); err != nil {
			return err
		}
		return validPeriod("period", data.Period)
	}),
	KindPeriodClose: schemaOf(func(data *PeriodClose) error {
		if err := required("closeId", data.CloseID); err != nil {
			return err
		}
		if data.Count < 0 {
			return invalid("count", "nombre négatif")
		}
		return validPeriod("period", data.Period)
	}),
	KindPeriodReopen: schemaOf(func(data *PeriodRef) error { return validPeriod("period", data.Period) }),
	KindPeriodDelete: schemaOf(func(data *PeriodRef) error { return validPeriod("period", data.Period) }),
	KindLeaveSave: schemaOf(func(data *store.LeaveSync) error {
		if err := store.ValidateLeaveSync(*data); err != nil {
			return err
		}
		if err := validDate("startDate", data.StartDate); err != nil {
			return err
		}
		if err := validDate("endDate", data.EndDate); err != nil {
			return err
		}
		if strings.TrimSpace(data.EndDate) < strings.TrimSpace(data.StartDate) {
			return invalid("endDate", "fin avant le début")
		}
		return nil
	}),
	KindLeaveDelete: schemaOf(func(data *LeaveDelete) error { return required("syncId", data.SyncID) }),
	KindPunchBatch: schemaOf(func(data *PunchBatch) error {
		for _, punch := range data.Punches {
			if err := required("punches.syncId", punch.SyncID); err != nil {
				return err
			}
		}
		return nil
	}),
	KindPunchCorrect:  schemaOf(func(data *PunchCorrection) error { return required("punch.syncId", data.Punch.SyncID) }),
	KindUserDirectory: schemaOf[UserDirectory](nil),
	KindUserCommand: schemaOf(func(data *store.UserCommand) error {
		return required("commandId", data.CommandID, "op", data.Op)
	}),
	KindMatriculeScheme:  schemaOf[store.MatriculeScheme](nil),
	KindInstallationCode: schemaOf(func(data *InstallationCode) error { return required("code", data.Code) }),
	KindLetterheadSave:   schemaOf(func(letterhead *hrdocs.Letterhead) error { return letterhead.Sanitized().Validate() }),
	KindDocTemplatesSave: schemaOf(func(data *[]hrdocs.Template) error {
		for _, template := range *data {
			if err := required("id", template.ID); err != nil {
				return err
			}
			if err := hrdocs.ValidateTemplate(template); err != nil {
				return err
			}
		}
		return nil
	}),
	KindDocTemplateSave: schemaOf(func(data *DocTemplateData) error {
		if err := required("id", data.ID); err != nil {
			return err
		}
		if data.Deleted {
			if data.Template != nil {
				return invalid("template", "modèle supprimé avec un contenu")
			}
			return nil
		}
		if data.Template == nil {
			return &Fault{Code: FaultMissingField, Field: "template"}
		}
		if data.Template.ID != data.ID {
			return invalid("id", "identifiant %q différent du modèle %q", data.ID, data.Template.ID)
		}
		return hrdocs.ValidateTemplate(*data.Template)
	}),
	KindBlobChunk: schemaOf(func(chunk *BlobChunk) error {
		if err := required("id", chunk.BlobID, "kind", chunk.Inner); err != nil {
			return err
		}
		if chunk.Inner != KindLetterheadSave && chunk.Inner != KindDocTemplatesSave && chunk.Inner != KindDocTemplateSave && chunk.Inner != KindSiteIdentitySave {
			return invalid("kind", "type de bloc %q non découpable", chunk.Inner)
		}
		if chunk.Total <= 0 || chunk.Seq < 0 || chunk.Seq >= chunk.Total {
			return invalid("seq", "tranche %d sur %d", chunk.Seq, chunk.Total)
		}
		return nil
	}),
	KindSiteBlobChunk: schemaOf(func(chunk *BlobChunk) error {
		if err := required("id", chunk.BlobID, "kind", chunk.Inner, "site", chunk.Site); err != nil {
			return err
		}
		if chunk.Inner != KindEmployeeDocumentSave {
			return invalid("kind", "type de bloc %q non découpable", chunk.Inner)
		}
		if normalizeSite(chunk.Site) == DomainCommon {
			return invalid("site", "bloc de site sans site")
		}
		if chunk.Total <= 0 || chunk.Seq < 0 || chunk.Seq >= chunk.Total {
			return invalid("seq", "tranche %d sur %d", chunk.Seq, chunk.Total)
		}
		return nil
	}),
	KindEmployeeDocumentSave: schemaOf(func(doc *store.EmployeeDocument) error {
		if err := required("id", doc.ID, "employeeId", doc.EmployeeID); err != nil {
			return err
		}
		if err := store.ValidateEmployeeDocument(*doc); err != nil {
			return invalid("content", "%s", err.Error())
		}
		return nil
	}),
	KindTalentSave: schemaOf(func(talent *talents.Talent) error {
		if err := required("id", talent.ID); err != nil {
			return err
		}
		if blocking := payroll.BlockingIssues(talents.ValidateForSave(*talent)); len(blocking) > 0 {
			return invalid(blocking[0].Field, "%s", blocking[0].Message)
		}
		return nil
	}),
	KindTalentDelete:           schemaOf(func(data *TalentDelete) error { return required("id", data.ID) }),
	KindTalentOnboardingSave:   schemaOf[talents.Onboarding](nil),
	KindTalentOnboardingDelete: schemaOf(func(data *TalentDelete) error { return required("id", data.ID) }),
	KindReminderMarkSave: schemaOf(func(mark *payroll.ReminderMark) error {
		return required("employeeId", mark.EmployeeID, "kind", mark.Kind)
	}),
	KindSessionClaim: schemaOf(func(claim *SessionClaim) error {
		if claim.At <= 0 {
			return invalid("at", "ouverture de session sans heure")
		}
		return nil // no account: a local sign-in, ignored on apply
	}),
	KindPeriodArchive: schemaOf(func(data *PeriodArchive) error {
		if err := required("closeId", data.CloseID); err != nil {
			return err
		}
		return validPeriod("period", data.Period)
	}),
	KindPeriodArchiveClose: schemaOf(func(data *PeriodCloseV2) error {
		if err := required("closeId", data.CloseID); err != nil {
			return err
		}
		return validPeriod("period", data.Period)
	}),
	KindDeviceAuthorize: schemaOf(func(grant *DeviceGrant) error {
		if _, err := deviceid.Parse(grant.DeviceID); err != nil {
			return invalid("deviceId", "identifiant de poste invalide")
		}
		if err := required("kid", grant.Kid); err != nil {
			return err
		}
		if grant.Status != "authorized" && grant.Status != "revoked" {
			return invalid("status", "statut inconnu")
		}
		if grant.Status == "authorized" {
			if !ValidRole(grant.Role) || grant.Role == RoleOwner {
				return invalid("role", "rôle invalide")
			}
			if grant.Kind != InstallClone && grant.Kind != InstallBranch {
				return invalid("kind", "type de poste invalide")
			}
		}
		return nil
	}),
	KindCNSSSituationSave: schemaOf(func(data *CNSSSituation) error {
		if err := validPeriod("period", data.Period); err != nil {
			return err
		}
		return required("cnss", data.CNSS)
	}),
}

// SchemaKinds lists the kinds of the data model (sorted).
func SchemaKinds() []string {
	kinds := make([]string, 0, len(schemas))
	for kind := range schemas {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	return kinds
}

// SchemaAddedFields returns the fields a kind gained after version 1, with
// the version that added them (stamped in Change.Ext of a newer change).
func SchemaAddedFields(kind string) map[string]int {
	return schemas[kind].added
}

// stampSchema writes the model version (and the newer fields) on a change
// queued here.
func stampSchema(change *Change) {
	change.SV = SchemaVersion
	if added := schemas[change.Kind].added; len(added) > 0 {
		change.Ext = map[string]int{}
		for field, version := range added {
			if version > 1 && version <= SchemaVersion {
				change.Ext[field] = version
			}
		}
		if len(change.Ext) == 0 {
			change.Ext = nil
		}
	}
}

// CheckChange decodes a change strictly with its kind's model and checks its
// values; nil when it conforms. A kind without a model is a fault: callers
// ignore kinds newer than this build before (ScopeOf "" ).
func CheckChange(change Change) *Fault {
	fault := &Fault{Kind: change.Kind, Entity: EntityOf(change)}
	schema, ok := schemas[change.Kind]
	if !ok {
		fault.Code = FaultUnknownKind
		return fault
	}
	data := bytes.TrimSpace(change.Data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		fault.Code, fault.Field = FaultMissingField, "data"
		return fault
	}
	strict := change.SV > 0
	if change.SV > SchemaVersion {
		// Newer model: set aside the fields it declares as added.
		var top map[string]json.RawMessage
		if json.Unmarshal(data, &top) == nil {
			for field, version := range change.Ext {
				if version > SchemaVersion {
					delete(top, field)
				}
			}
			// The record of a field-merged kind may sit in a container
			// (period.employee.save: "employee"): its added fields too.
			if container := fieldContainers[change.Kind]; container != "" {
				var inner map[string]json.RawMessage
				if raw, ok := top[container]; ok && json.Unmarshal(raw, &inner) == nil {
					for field, version := range change.Ext {
						if version > SchemaVersion {
							delete(inner, field)
						}
					}
					if again, err := json.Marshal(inner); err == nil {
						top[container] = again
					}
				}
			}
			if again, err := json.Marshal(top); err == nil {
				data = again
			}
		}
	}
	value := schema.newData()
	decoder := json.NewDecoder(bytes.NewReader(data))
	if strict {
		decoder.DisallowUnknownFields()
	}
	if err := decoder.Decode(value); err != nil {
		var typeErr *json.UnmarshalTypeError
		var syntaxErr *json.SyntaxError
		switch {
		case errors.As(err, &typeErr):
			fault.Code, fault.Field, fault.Detail = FaultInvalidValue, typeErr.Field, "type "+typeErr.Value+" au lieu de "+typeErr.Type.String()
		case errors.As(err, &syntaxErr), errors.Is(err, io.ErrUnexpectedEOF):
			fault.Code, fault.Detail = FaultMalformed, "JSON illisible"
		case strings.HasPrefix(err.Error(), "json: unknown field "):
			fault.Field = strings.Trim(strings.TrimPrefix(err.Error(), "json: unknown field "), `"`)
			fault.Code = FaultUnknownField
			if change.SV > SchemaVersion {
				fault.Code = FaultSchemaTooNew
				fault.Detail = fmt.Sprintf("modèle v%d, ce poste lit v%d", change.SV, SchemaVersion)
			}
		default:
			fault.Code, fault.Detail = FaultMalformed, err.Error()
		}
		return fault
	}
	if decoder.More() {
		fault.Code, fault.Detail = FaultMalformed, "données en trop après l'objet"
		return fault
	}
	if err := schema.validate(value); err != nil {
		fault.Code = FaultInvalidValue
		var fieldErr *fieldError
		if errors.As(err, &fieldErr) {
			fault.Field = fieldErr.field
			if errors.Is(fieldErr.err, errRequired) {
				fault.Code = FaultMissingField
			}
		} else if field, _, ok := strings.Cut(err.Error(), ":"); ok && !strings.ContainsAny(field, " '«") {
			fault.Field = field
		}
		fault.Detail = err.Error()
		return fault
	}
	return nil
}

// EntityOf returns the record id a change writes ("" when none), for logs
// and the quarantine.
func EntityOf(change Change) string {
	if keys := ClockKeys(change); len(keys) > 0 {
		return keys[0]
	}
	var ids struct {
		ID         string `json:"id"`
		SyncID     string `json:"syncId"`
		Period     string `json:"period"`
		EmployeeID string `json:"employeeId"`
		CommandID  string `json:"commandId"`
	}
	if json.Unmarshal(change.Data, &ids) != nil {
		return ""
	}
	for _, id := range []string{ids.ID, ids.SyncID, ids.CommandID} {
		if id != "" {
			return id
		}
	}
	if ids.Period != "" && ids.EmployeeID != "" {
		return ids.Period + ":" + ids.EmployeeID
	}
	return ids.Period
}
