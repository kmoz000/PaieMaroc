package relaysync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Last-writer-wins on the origin time of each change (PROTOCOL.md §8, « at »).
//
// Records saved as a whole (employees, month employees, settings, sites,
// site identities, the letterhead, leaves) are merged field by field: the
// sender lists in Change.Fields the fields whose value differs from the last
// value it knew (hash kept in the field's clock row), each with its time; the
// receiver overlays on its own record only the fields newer than its clock of
// that field (or of the record's delete), so two postes editing different
// fields of one record both keep their edit. A change without Fields (older
// clients) counts as every field at its time. Deletes keep a record clock
// that beats older field edits; a field edit newer than the delete brings
// the record back, as a newer whole save did before.
//
// Every change is stamped with the UTC time it was queued (Change.At). For
// the kinds below the receiver keeps, per record, the newest writer applied
// (store.EntityClock) and drops a change older than it, so an edit queued
// while sync was off and sent later never overwrites a newer edit made
// meanwhile. Ties: rank (main site first), then kid. Navette cells are
// clocked one by one. Talents and annual reminders keep their own
// updatedAt rule; the other kinds (months, punches, accounts…) keep chain
// order. A change without a time (older clients) uses its event's time.

// ClockTarget keeps the record clocks (implemented by *store.Store).
type ClockTarget interface {
	EntityClocks(ctx context.Context, keys []string) (map[string]store.EntityClock, error)
	AdvanceEntityClocks(ctx context.Context, keys []string, clock store.EntityClock) error
}

// ClockState is the optional part of a StateStore recording the clocks of
// local edits when they are queued.
type ClockState interface {
	ClockTarget
}

// FieldClockTarget keeps the field clocks of records saved as a whole
// (field-level merge) and finds the newest clock of a record (deletes).
type FieldClockTarget interface {
	RecordFieldClocks(ctx context.Context, fields []store.FieldClock) error
	NewestRecordClock(ctx context.Context, record string) (store.EntityClock, bool, error)
}

// ClockKeys returns the records a change writes, for the clocked kinds (nil
// otherwise). A navette change returns one key per cell, in entry order.
func ClockKeys(change Change) []string {
	var ids struct {
		ID       string `json:"id"`
		SyncID   string `json:"syncId"`
		SiteID   string `json:"siteId"`
		Period   string `json:"period"`
		Employee struct {
			ID string `json:"id"`
		} `json:"employee"`
	}
	switch change.Kind {
	case KindSettingsSave:
		return []string{"settings"}
	case KindLetterheadSave:
		return []string{"letterhead"}
	case KindDocTemplatesSave:
		// A 0.5.x whole set: merged per template (lww keeps the newer ones).
		var templates []struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(change.Data, &templates) != nil {
			return nil
		}
		keys := make([]string, 0, len(templates))
		for _, template := range templates {
			if template.ID != "" {
				keys = append(keys, templateKey(template.ID))
			}
		}
		return keys
	case KindDocTemplateSave:
		var data DocTemplateData
		if json.Unmarshal(change.Data, &data) != nil || data.ID == "" {
			return nil
		}
		return []string{templateKey(data.ID)}
	case KindDeviceAuthorize:
		var grant DeviceGrant
		if json.Unmarshal(change.Data, &grant) != nil {
			return nil
		}
		return oneKey("device:", grant.DeviceID)
	case KindNavetteSave:
		var data NavetteData
		if json.Unmarshal(change.Data, &data) != nil {
			return nil
		}
		keys := make([]string, len(data.Entries))
		for i, entry := range data.Entries {
			month := entry.Month
			if month == "" {
				month = data.Month
			}
			keys[i] = "nav:" + month + ":" + entry.EmployeeID + ":" + strconv.Itoa(entry.Day)
		}
		return keys
	}
	if json.Unmarshal(change.Data, &ids) != nil {
		return nil
	}
	switch change.Kind {
	case KindSiteSave:
		return oneKey("site:", ids.ID)
	case KindSiteIdentitySave:
		return oneKey("siteid:", normalizeSite(ids.SiteID))
	case KindEmployeeSave, KindEmployeeDelete:
		return oneKey("emp:", ids.ID)
	case KindPeriodEmployeeSave:
		if ids.Period == "" {
			return nil
		}
		return oneKey("pemp:"+ids.Period+":", ids.Employee.ID)
	case KindLeaveSave, KindLeaveDelete:
		return oneKey("leave:", ids.SyncID)
	case KindEmployeeDocumentSave:
		return oneKey(aeEmployeeDoc+":", ids.ID)
	case KindCNSSSituationSave:
		var data CNSSSituation
		if json.Unmarshal(change.Data, &data) != nil || data.Period == "" {
			return nil
		}
		return oneKey("cnsssit:"+data.Period+":", data.CNSS)
	}
	return nil
}

func oneKey(prefix, id string) []string {
	if id == "" {
		return nil
	}
	return []string{prefix + id}
}

// changeTime is the origin time of a change: its own stamp, else the time of
// the event carrying it (0 when neither is known: no clock check).
func changeTime(ctx context.Context, change Change) int64 {
	if change.At > 0 {
		return change.At
	}
	if meta, ok := ctx.Value(eventMetaKey{}).(eventMeta); ok {
		return meta.ts
	}
	return 0
}

func authorClock(author Member, at int64) store.EntityClock {
	return store.EntityClock{At: at, Rank: WriterRank(author.Kind, author.Role), Kid: author.Kid}
}

// fieldContainers maps the field-merged kinds to the object holding the
// record's fields in their data ("" = the data itself).
var fieldContainers = map[string]string{
	KindEmployeeSave:       "",
	KindPeriodEmployeeSave: "employee",
	KindSettingsSave:       "",
	KindSiteSave:           "",
	KindSiteIdentitySave:   "identity",
	KindLetterheadSave:     "",
	KindLeaveSave:          "",
}

// FieldMerged reports a kind merged field by field.
func FieldMerged(kind string) bool {
	_, ok := fieldContainers[kind]
	return ok
}

func isDeleteKind(kind string) bool {
	return kind == KindEmployeeDelete || kind == KindLeaveDelete
}

func fieldKey(record, field string) string { return record + "#" + field }

// absentHash is the value hash of a field emptied in its record: omitted
// from the JSON (omitempty), it is listed in Change.Fields all the same.
const absentHash = "absent"

// keptWhenAbsent lists the fields whose absence keeps the local value (an
// optional picture, the site colour): never counted as emptied.
var keptWhenAbsent = map[string]map[string]bool{
	KindEmployeeSave: {"photo": true},
	KindSiteSave:     {"logo": true, "color": true},
}

// fieldClockLister lists the stored field clocks of a record (keys
// "<record>#<field>"): a save without the edited fields finds there the
// fields it no longer holds.
type fieldClockLister interface {
	RecordFieldClockList(ctx context.Context, record string) (map[string]store.EntityClock, error)
}

// recordFields splits a field-merged change's record into its top-level fields.
func recordFields(kind string, data json.RawMessage) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	container := fieldContainers[kind]
	if container == "" {
		err := json.Unmarshal(data, &fields)
		return fields, err
	}
	var outer map[string]json.RawMessage
	if err := json.Unmarshal(data, &outer); err != nil {
		return nil, err
	}
	if raw, ok := outer[container]; ok && string(raw) != "null" {
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, err
		}
	}
	if fields == nil {
		fields = map[string]json.RawMessage{}
	}
	return fields, nil
}

// withFields puts a record's fields back into the change's data.
func withFields(kind string, data json.RawMessage, fields map[string]json.RawMessage) (json.RawMessage, error) {
	container := fieldContainers[kind]
	if container == "" {
		return json.Marshal(fields)
	}
	var outer map[string]json.RawMessage
	if err := json.Unmarshal(data, &outer); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	outer[container] = raw
	return json.Marshal(outer)
}

// fieldHash is a stable digest of a field value (key order and spacing do
// not matter).
func fieldHash(raw json.RawMessage) string {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	canonical := []byte(raw)
	if decoder.Decode(&value) == nil {
		if again, err := json.Marshal(value); err == nil {
			canonical = again
		}
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:16])
}

// FieldSource reads this poste's own copy of the field-merged records
// (implemented by *store.Store).
type FieldSource interface {
	GetPeriodEmployee(ctx context.Context, period, id string) (payroll.Employee, error)
	GetCompanySettings(ctx context.Context) (store.CompanySettings, error)
	GetSiteIdentity(ctx context.Context, siteID string) (store.SiteIdentity, error)
	GetLetterhead(ctx context.Context) (hrdocs.Letterhead, error)
}

var errNoFieldSource = errors.New("pas de lecture locale pour la fusion par champ")

// localRecord returns this poste's record written by a field-merged change,
// in the same shape as the change's record; false when it does not hold it.
func localRecord(ctx context.Context, target Target, change Change) (map[string]json.RawMessage, bool, error) {
	var ids struct {
		ID       string `json:"id"`
		SyncID   string `json:"syncId"`
		SiteID   string `json:"siteId"`
		Period   string `json:"period"`
		Employee struct {
			ID string `json:"id"`
		} `json:"employee"`
	}
	if err := json.Unmarshal(change.Data, &ids); err != nil {
		return nil, false, err
	}
	source, hasSource := target.(FieldSource)
	var value any
	switch change.Kind {
	case KindEmployeeSave:
		employee, err := target.GetEmployee(ctx, ids.ID)
		if err != nil {
			return nil, false, nil
		}
		value = employee
	case KindPeriodEmployeeSave:
		if !hasSource {
			return nil, false, errNoFieldSource
		}
		employee, err := source.GetPeriodEmployee(ctx, ids.Period, ids.Employee.ID)
		if err != nil {
			return nil, false, nil
		}
		value = employee
	case KindSettingsSave:
		if !hasSource {
			return nil, false, errNoFieldSource
		}
		settings, err := source.GetCompanySettings(ctx)
		if err != nil {
			return nil, false, err
		}
		value = settings
	case KindSiteSave:
		site, err := target.SiteByID(ctx, ids.ID)
		if err != nil {
			return nil, false, nil
		}
		value = SiteData{ID: site.ID, Name: site.Name, Address: site.Address, CNSSAffiliate: site.CNSSAffiliate,
			RIB: site.RIB, Enabled: site.Enabled, Color: site.Color}
	case KindSiteIdentitySave:
		if !hasSource {
			return nil, false, errNoFieldSource
		}
		identity, err := source.GetSiteIdentity(ctx, ids.SiteID)
		if err != nil {
			return nil, false, err
		}
		value = identity
	case KindLetterheadSave:
		if !hasSource {
			return nil, false, errNoFieldSource
		}
		letterhead, err := source.GetLetterhead(ctx)
		if err != nil {
			return nil, false, err
		}
		value = letterhead
	case KindLeaveSave:
		extended, ok := target.(ExtendedTarget)
		if !ok {
			return nil, false, errNoFieldSource
		}
		leave, err := extended.LeaveBySyncID(ctx, ids.SyncID)
		if err != nil {
			return nil, false, nil
		}
		value = leave
	default:
		return nil, false, errNoFieldSource
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, false, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, false, err
	}
	return fields, true, nil
}

// recordExists reports whether a delete left its record in place (an
// employee.delete of a move, received where the employee is on its new site).
func recordExists(ctx context.Context, target Target, change Change) bool {
	switch change.Kind {
	case KindEmployeeDelete:
		var data EmployeeDelete
		if json.Unmarshal(change.Data, &data) != nil {
			return false
		}
		_, err := target.GetEmployee(ctx, data.ID)
		return err == nil
	case KindLeaveDelete:
		var data LeaveDelete
		extended, ok := target.(ExtendedTarget)
		if !ok || json.Unmarshal(change.Data, &data) != nil {
			return false
		}
		_, err := extended.LeaveBySyncID(ctx, data.SyncID)
		return err == nil
	}
	return false
}

// recordHolder tells whether a delete left its record in place here.
type recordHolder interface {
	HoldsRecord(ctx context.Context, change Change) bool
}

// lww filters a received change against the stored clocks. It returns the
// change to apply (a navette change keeps only its winning cells, a
// field-merged change becomes this poste's record with the winning fields),
// what to record once it is applied, and false when nothing of it is newer.
func (applier StoreApplier) lww(ctx context.Context, author Member, change Change) (Change, func(context.Context) error, bool, error) {
	clocks, ok := applier.Target.(ClockTarget)
	at := changeTime(ctx, change)
	keys := ClockKeys(change)
	if !ok || at <= 0 || len(keys) == 0 {
		return change, nil, true, nil
	}
	incoming := authorClock(author, at)
	fieldClocks, hasFields := applier.Target.(FieldClockTarget)
	if hasFields && FieldMerged(change.Kind) {
		return applier.mergeFields(ctx, author, change, at, keys[0], clocks, fieldClocks)
	}
	if hasFields && isDeleteKind(change.Kind) {
		newest, found, err := fieldClocks.NewestRecordClock(ctx, keys[0])
		if err != nil {
			return change, nil, false, err
		}
		if found && !incoming.Beats(newest) {
			return change, nil, false, nil // edited after this delete was made: the edit wins
		}
		commit := func(ctx context.Context) error {
			if recordExists(ctx, applier.Target, change) {
				return nil // not deleted here (moved employee): no tombstone
			}
			return clocks.AdvanceEntityClocks(ctx, keys, incoming)
		}
		return change, commit, true, nil
	}
	stored, err := clocks.EntityClocks(ctx, keys)
	if err != nil {
		return change, nil, false, err
	}
	advance := func(keys []string) func(context.Context) error {
		return func(ctx context.Context) error { return clocks.AdvanceEntityClocks(ctx, keys, incoming) }
	}
	if change.Kind == KindDocTemplatesSave {
		return applier.lwwTemplateSet(ctx, change, stored, incoming, advance)
	}
	if change.Kind != KindNavetteSave {
		for _, key := range keys {
			if current, found := stored[key]; found && !incoming.Beats(current) {
				if change.Kind == KindDocTemplateSave {
					// Superseded on arrival: still a version known here, so
					// a 0.5.32 poste re-sending it later is not a new edit.
					if err := noteTemplateVersion(ctx, applier.Target, change); err != nil {
						return change, nil, false, err
					}
				}
				return change, nil, false, nil // a newer write is already here
			}
		}
		return change, advance(keys), true, nil
	}
	var data NavetteData
	if err := json.Unmarshal(change.Data, &data); err != nil {
		return change, nil, false, err
	}
	kept := data.Entries[:0:0]
	var keptKeys []string
	for i, entry := range data.Entries {
		if current, found := stored[keys[i]]; found && !incoming.Beats(current) {
			continue
		}
		kept = append(kept, entry)
		keptKeys = append(keptKeys, keys[i])
	}
	if len(kept) == 0 {
		return change, nil, false, nil
	}
	if len(kept) != len(data.Entries) {
		data.Entries = kept
		raw, err := json.Marshal(data)
		if err != nil {
			return change, nil, false, err
		}
		change.Data = raw
	}
	return change, advance(keptKeys), true, nil
}

// mergeFields keeps the fields of a field-merged change newer than this
// poste's clock of each field (and of the record's delete) and overlays them
// on this poste's own record. A record not held here is taken whole when the
// change is newer than its delete (if any).
func (applier StoreApplier) mergeFields(ctx context.Context, author Member, change Change, at int64, record string,
	clocks ClockTarget, fieldClocks FieldClockTarget) (Change, func(context.Context) error, bool, error) {
	incomingFields, err := recordFields(change.Kind, change.Data)
	if err != nil {
		return change, nil, false, err
	}
	local, exists, err := localRecord(ctx, applier.Target, change)
	if errors.Is(err, errNoFieldSource) {
		exists, err = false, nil // no local read: whole record, as before
	}
	if err != nil {
		return change, nil, false, err
	}
	times := change.Fields
	if times == nil { // older client: the fields of its record at the change's time
		times = make(map[string]int64, len(incomingFields))
		for field := range incomingFields {
			times[field] = at
		}
		// A field absent from its data is NOT taken as emptied: an older
		// version does not know the fields added since (a 0.5.29 save would
		// wipe them on every newer poste). An older poste emptying an
		// omitempty field is the lesser loss (the value stays here).
	}
	// Nor does a change of an older model clear a field added after it: that
	// poste lists as emptied the fields it received but cannot hold (half
	// days, hourly pay), which would wipe them here.
	for field := range times {
		if _, present := incomingFields[field]; !present && AddedSince(change.Kind, field, change.SV) {
			kept := make(map[string]int64, len(times))
			for name, t := range times {
				if _, present := incomingFields[name]; present || !AddedSince(change.Kind, name, change.SV) {
					kept[name] = t
				}
			}
			times = kept
			break
		}
	}
	keys := []string{record}
	for field := range incomingFields {
		keys = append(keys, fieldKey(record, field))
	}
	for field := range times {
		if _, present := incomingFields[field]; !present {
			keys = append(keys, fieldKey(record, field))
		}
	}
	stored, err := clocks.EntityClocks(ctx, keys)
	if err != nil {
		return change, nil, false, err
	}
	tomb, deleted := stored[record]
	var written []store.FieldClock
	if !exists {
		if deleted && !authorClock(author, at).Beats(tomb) {
			return change, nil, false, nil // deleted here after this edit
		}
		for field, raw := range incomingFields {
			clock := store.EntityClock{}
			if t, listed := times[field]; listed && t > 0 {
				clock = authorClock(author, t)
			}
			clock.Hash = fieldHash(raw)
			written = append(written, store.FieldClock{Key: fieldKey(record, field), Clock: clock})
		}
		for field, t := range times {
			if _, present := incomingFields[field]; !present && t > 0 {
				clock := authorClock(author, t)
				clock.Hash = absentHash
				written = append(written, store.FieldClock{Key: fieldKey(record, field), Clock: clock})
			}
		}
	} else {
		merged := local
		for field, t := range times {
			if t <= 0 {
				continue
			}
			raw, present := incomingFields[field]
			clock := authorClock(author, t)
			if current, found := stored[fieldKey(record, field)]; found && !clock.Beats(current) {
				continue
			}
			if deleted && !clock.Beats(tomb) {
				continue
			}
			if present {
				merged[field] = raw
				clock.Hash = fieldHash(raw)
			} else {
				// Listed but absent (omitempty): emptied at its origin.
				delete(merged, field)
				clock.Hash = absentHash
			}
			written = append(written, store.FieldClock{Key: fieldKey(record, field), Clock: clock})
		}
		if len(written) == 0 {
			return change, nil, false, nil // every field is newer here
		}
		if change.Data, err = withFields(change.Kind, change.Data, merged); err != nil {
			return change, nil, false, err
		}
	}
	commit := func(ctx context.Context) error { return fieldClocks.RecordFieldClocks(ctx, written) }
	return change, commit, true, nil
}

// stampLocal sets the origin time of locally queued changes and records the
// clocks of their records with this installation as writer. A local edit
// always follows what this poste has already applied: its time is moved past
// the stored clock when this poste's clock is behind (skew between postes).
// A field-merged change gets the fields that changed versus the last value
// known here (Fields); a letterhead or site identity cut into blob.chunk
// slices is stamped whole, every slice carrying its time and fields.
func stampLocal(ctx context.Context, state StateStore, self Member, now int64, changes []Change) error {
	for i := range changes {
		if changes[i].At == 0 {
			changes[i].At = now
		}
	}
	clocks, ok := state.(ClockState)
	if !ok {
		return nil
	}
	fieldClocks, hasFields := state.(FieldClockTarget)
	// Work list: the changes, a reassembled blob standing for its slices.
	type item struct {
		change Change
		slices []int
	}
	var work []item
	blobs := map[string]*item{}
	parts := map[string][]string{}
	for i, change := range changes {
		if !IsChunkKind(change.Kind) {
			work = append(work, item{change: change, slices: []int{i}})
			continue
		}
		var chunk BlobChunk
		if json.Unmarshal(change.Data, &chunk) != nil || chunk.Total <= 0 {
			continue
		}
		blob := blobs[chunk.BlobID]
		if blob == nil {
			blob = &item{change: Change{Kind: chunk.Inner, Site: change.Site, At: change.At, Edited: change.Edited}}
			blobs[chunk.BlobID] = blob
			parts[chunk.BlobID] = make([]string, chunk.Total)
		}
		if chunk.Seq >= 0 && chunk.Seq < len(parts[chunk.BlobID]) {
			parts[chunk.BlobID][chunk.Seq] = chunk.Data
		}
		blob.slices = append(blob.slices, i)
	}
	for id, blob := range blobs {
		joined := strings.Join(parts[id], "")
		raw, err := UnB64(joined)
		if err != nil || slices.Contains(parts[id], "") {
			continue // incomplete here: the slices keep their own time
		}
		blob.change.Data = raw
		work = append(work, *blob)
	}
	var all []string
	for _, w := range work {
		keys := ClockKeys(w.change)
		all = append(all, keys...)
		if hasFields && FieldMerged(w.change.Kind) && len(keys) == 1 {
			if fields, err := recordFields(w.change.Kind, w.change.Data); err == nil {
				for field := range fields {
					all = append(all, fieldKey(keys[0], field))
				}
			}
			for _, field := range w.change.Edited {
				all = append(all, fieldKey(keys[0], field))
			}
		}
	}
	if len(all) == 0 {
		return nil
	}
	stored, err := clocks.EntityClocks(ctx, all)
	if err != nil {
		return err
	}
	byTime := map[int64][]string{}
	var order []int64
	var written []store.FieldClock
	past := func(at int64, clock store.EntityClock, found bool) int64 {
		if found && clock.At >= at {
			return clock.At + 1
		}
		return at
	}
	for _, w := range work {
		change := w.change
		keys := ClockKeys(change)
		if len(keys) == 0 {
			continue
		}
		var fields map[string]int64
		switch {
		case change.Kind == KindDocTemplatesSave:
			// The legacy whole set sent for 0.5.32 postes only (0.5.33 ones
			// apply the per-template changes): newer than every template it
			// carries, but it advances no clock here, so it never hides a
			// concurrent per-template edit still on its way.
			for _, key := range keys {
				current, found := stored[key]
				change.At = past(change.At, current, found)
			}
		case hasFields && FieldMerged(change.Kind) && len(keys) == 1:
			record := keys[0]
			values, err := recordFields(change.Kind, change.Data)
			if err != nil {
				return err
			}
			tomb, deleted := stored[record]
			origin := change.At // the edit's time (now, or kept from the origin)
			change.At = past(change.At, tomb, deleted)
			fields = map[string]int64{}
			var edited map[string]bool
			if change.Edited != nil {
				edited = make(map[string]bool, len(change.Edited))
				for _, field := range change.Edited {
					edited[field] = true
				}
			}
			for field, raw := range values {
				key := fieldKey(record, field)
				hash := fieldHash(raw)
				current, found := stored[key]
				if edited != nil && !edited[field] {
					// Not changed in the form: never claimed. Its value is
					// recorded as known (time unknown) when nothing was.
					if !found {
						clock := store.EntityClock{Hash: hash}
						stored[key] = clock
						written = append(written, store.FieldClock{Key: key, Clock: clock})
					}
					continue
				}
				if edited == nil && found && current.Hash == hash {
					continue // unchanged since the last value known here
				}
				at := past(past(origin, current, found), tomb, deleted)
				fields[field] = at
				change.At = max(change.At, at)
				clock := authorClock(self, at)
				clock.Hash = hash
				stored[key] = clock
				written = append(written, store.FieldClock{Key: key, Clock: clock})
			}
			// Fields emptied (omitempty: absent from the data) are changes too:
			// the edited ones, or without Edited every field known here.
			var cleared []string
			if edited != nil {
				for field := range edited {
					if _, present := values[field]; !present && !keptWhenAbsent[change.Kind][field] {
						cleared = append(cleared, field)
					}
				}
			} else if lister, ok := state.(fieldClockLister); ok {
				known, err := lister.RecordFieldClockList(ctx, record)
				if err != nil {
					return err
				}
				for key, clock := range known {
					field, ok := strings.CutPrefix(key, record+"#")
					if _, present := values[field]; ok && !present && clock.Hash != absentHash && !keptWhenAbsent[change.Kind][field] {
						stored[key] = clock
						cleared = append(cleared, field)
					}
				}
			}
			sort.Strings(cleared)
			for _, field := range cleared {
				key := fieldKey(record, field)
				current, found := stored[key]
				at := past(past(origin, current, found), tomb, deleted)
				fields[field] = at
				change.At = max(change.At, at)
				clock := authorClock(self, at)
				clock.Hash = absentHash
				stored[key] = clock
				written = append(written, store.FieldClock{Key: key, Clock: clock})
			}
		case hasFields && isDeleteKind(change.Kind):
			if holder, ok := state.(recordHolder); ok && holder.HoldsRecord(ctx, change) {
				break // a move's delete of the old site's copy: the record lives on here
			}
			newest, found, err := fieldClocks.NewestRecordClock(ctx, keys[0])
			if err != nil {
				return err
			}
			change.At = past(change.At, newest, found)
			change.At = past(change.At, stored[keys[0]], stored[keys[0]].At > 0)
			stored[keys[0]] = authorClock(self, change.At)
			if _, seen := byTime[change.At]; !seen {
				order = append(order, change.At)
			}
			byTime[change.At] = append(byTime[change.At], keys...)
		default:
			for _, key := range keys {
				current, found := stored[key]
				change.At = past(change.At, current, found)
			}
			for _, key := range keys {
				stored[key] = authorClock(self, change.At)
			}
			if _, seen := byTime[change.At]; !seen {
				order = append(order, change.At)
			}
			byTime[change.At] = append(byTime[change.At], keys...)
		}
		for _, i := range w.slices {
			changes[i].At = change.At
			changes[i].Fields = fields
		}
	}
	for _, at := range order {
		if err := clocks.AdvanceEntityClocks(ctx, byTime[at], authorClock(self, at)); err != nil {
			return err
		}
	}
	if hasFields && len(written) > 0 {
		return fieldClocks.RecordFieldClocks(ctx, written)
	}
	return nil
}

// templateKey is the clock record of one document template (a custom one or
// the override of a built-in, keyed by its id).
func templateKey(id string) string { return "tpl:" + id }

// noteTemplateVersion records the template a doc_template.save carries as a
// version known here (no-op for a removal).
func noteTemplateVersion(ctx context.Context, target Target, change Change) error {
	docs, ok := target.(TemplateStateTarget)
	if !ok {
		return nil
	}
	var data DocTemplateData
	if json.Unmarshal(change.Data, &data) != nil || data.Template == nil {
		return nil
	}
	return docs.NoteTemplateVersion(ctx, data.ID, hrdocs.TemplateHash(*data.Template))
}

// lwwTemplateSet keeps, of a whole template set, the templates this poste
// should take. A set from a 0.5.33+ poste (sv >= 2) is the legacy copy sent
// for 0.5.32 postes: its templates arrive one by one, the set is ignored. A
// 0.5.32 poste re-sends its whole set with a fresh clock on each save, so a
// template of it is a new edit only when its content is a version this poste
// has never held nor been sent (current, older, deleted, or superseded on
// arrival): the same rule on every poste, whatever the delivery order. It
// then wins on its clock as usual. A template deleted here before its
// versions were kept stays deleted. Merged, a set never removes a template.
func (applier StoreApplier) lwwTemplateSet(ctx context.Context, change Change, stored map[string]store.EntityClock,
	incoming store.EntityClock, advance func([]string) func(context.Context) error) (Change, func(context.Context) error, bool, error) {
	if change.SV >= 2 {
		return change, nil, false, nil
	}
	var templates []json.RawMessage
	if err := json.Unmarshal(change.Data, &templates); err != nil {
		return change, nil, false, err
	}
	docs, _ := applier.Target.(TemplateStateTarget)
	kept := templates[:0:0]
	var keptKeys []string
	for _, raw := range templates {
		var template hrdocs.Template
		if json.Unmarshal(raw, &template) != nil || template.ID == "" {
			continue
		}
		key := templateKey(template.ID)
		current, found := stored[key]
		if found && !incoming.Beats(current) {
			continue
		}
		if docs != nil {
			mine, held, err := docs.SyncedDocumentTemplate(ctx, template.ID)
			if err != nil {
				return change, nil, false, err
			}
			if held && hrdocs.TemplateHash(mine) == hrdocs.TemplateHash(template) {
				continue // the same here already
			}
			known, err := docs.TemplateVersions(ctx, template.ID)
			if err != nil {
				return change, nil, false, err
			}
			if slices.Contains(known, hrdocs.TemplateHash(template)) {
				continue // a version already held or sent here: not a new edit
			}
			if !held && found && len(known) == 0 {
				continue // deleted here, its versions unknown: kept deleted
			}
		}
		kept = append(kept, raw)
		keptKeys = append(keptKeys, key)
	}
	if len(kept) == 0 {
		return change, nil, false, nil
	}
	raw, err := json.Marshal(kept)
	if err != nil {
		return change, nil, false, err
	}
	change.Data = raw
	return change, advance(keptKeys), true, nil
}
