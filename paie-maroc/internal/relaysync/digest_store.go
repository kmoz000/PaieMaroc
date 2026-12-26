package relaysync

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// The digest source of a real database (StoreState): it enumerates the
// records a group seed would send (app_relay.go relaySeed) in the shape of
// their change data, and reads one back with its clocks for a repair.

// aeClock is a record clock (newest writer).
type aeClock = store.EntityClock

// digestRecord is a record held here, ready to compare and to send.
type digestRecord struct {
	entity, key, domain string
	hash                recordHash
	clock               aeClock // newest clock of the record (zero: none)
	// consistent: every field still holds the value its clock recorded (a
	// row edited outside the sync no longer does).
	consistent bool
	// changes carry the record with its original times (At, Fields), ready
	// to be queued as they are (see repair.go).
	changes []Change
}

// cachedRecord is one enumerated record.
type cachedRecord struct {
	entity, key, domain string
	data                any // hashed value (change data)
	emit                any // change data when it differs from data (site logo)
}

// recordCache holds the records of one round, loaded once per entity.
type recordCache struct {
	loaded  map[string]bool
	records map[string]cachedRecord
	empSite map[string]string
	drafts  []string
	// level is the field level records are hashed at (0: every field this
	// build knows), the round's (see aeFieldLevel).
	level int
}

// fieldLevel is the field level of the cache's hashes.
func (cache *recordCache) fieldLevel() int {
	if cache.level == 0 {
		return SchemaVersion
	}
	return cache.level
}

func newRecordCache() *recordCache {
	return &recordCache{loaded: map[string]bool{}, records: map[string]cachedRecord{}}
}

// walkDigest implements digestSource.
func (s StoreState) walkDigest(ctx context.Context, covers func(string) bool, visit digestVisit) error {
	cache := newRecordCache()
	for _, entity := range aeEntities {
		if err := s.loadEntity(ctx, cache, entity); err != nil {
			return err
		}
	}
	keys := make([]string, 0, len(cache.records))
	for key := range cache.records {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		record := cache.records[key]
		if !covers(record.domain) {
			continue
		}
		if err := visit(record.entity, record.key, record.domain, record.data); err != nil {
			return err
		}
	}
	return nil
}

// employeeSites loads the site of every employee (domains of leaves,
// navette rows).
func (s StoreState) employeeSites(ctx context.Context, cache *recordCache) error {
	return s.loadEntity(ctx, cache, aeEmployee)
}

// draftPeriods lists the draft months (their navette and pays are synced).
func (s StoreState) draftPeriods(ctx context.Context, cache *recordCache) ([]string, error) {
	if cache.loaded["#periods"] {
		return cache.drafts, nil
	}
	periods, err := s.Store.ListPeriods(ctx)
	if err != nil {
		return nil, err
	}
	for _, period := range periods {
		if period.Status == store.PeriodDraft {
			cache.drafts = append(cache.drafts, period.Period)
		}
	}
	cache.loaded["#periods"] = true
	return cache.drafts, nil
}

// loadEntity enumerates the records of one entity into the cache. Every
// read error is returned: a failed read never means « not held ».
func (s StoreState) loadEntity(ctx context.Context, cache *recordCache, entity string) error {
	if cache.loaded[entity] {
		return nil
	}
	db := s.Store
	add := func(key, domain string, data, emit any) {
		cache.records[key] = cachedRecord{entity: entity, key: key, domain: domain, data: data, emit: emit}
	}
	switch entity {
	case aeSettings:
		settings, err := db.GetCompanySettings(ctx)
		if err != nil {
			return err
		}
		if strings.TrimSpace(settings.Name) != "" {
			add("settings", DomainCommon, settings, nil)
		}
	case aeSite:
		sites, err := db.ListSites(ctx)
		if err != nil {
			return err
		}
		for _, site := range sites {
			data := SiteData{ID: site.ID, Name: site.Name, Address: site.Address, CNSSAffiliate: site.CNSSAffiliate,
				RIB: site.RIB, Enabled: site.Enabled, Color: site.Color}
			emit := data
			if site.Logo != "" {
				logo := site.Logo
				emit.Logo = &logo
			}
			add("site:"+site.ID, normalizeSite(site.ID), data, emit)
		}
	case aeSiteIdentity:
		identities, err := db.GetSiteIdentities(ctx)
		if err != nil {
			return err
		}
		for id, identity := range identities {
			site := normalizeSite(id)
			add("siteid:"+site, DomainCommon, SiteIdentityData{SiteID: site, Identity: identity}, nil)
		}
	case aeLetterhead:
		letterhead, err := db.GetLetterhead(ctx)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(letterhead, hrdocs.Letterhead{}) {
			add("letterhead", DomainCommon, letterhead, nil)
		}
	case aeTemplates:
		templates, err := db.SyncedDocumentTemplates(ctx)
		if err != nil {
			return err
		}
		for i := range templates {
			add(templateKey(templates[i].ID), DomainCommon, DocTemplateData{ID: templates[i].ID, Template: &templates[i]}, nil)
		}
	case aeEmployee:
		cache.empSite = map[string]string{}
		for cursor := ""; ; {
			page, err := db.List(ctx, cursor, "", 500)
			if err != nil {
				return err
			}
			for _, employee := range page.Items {
				site := normalizeSite(employee.SiteID)
				cache.empSite[employee.ID] = site
				add("emp:"+employee.ID, site, employee, nil)
			}
			if page.NextCursor == "" || page.NextCursor == cursor || len(page.Items) == 0 {
				break
			}
			cursor = page.NextCursor
		}
	case aeLeave:
		if err := s.employeeSites(ctx, cache); err != nil {
			return err
		}
		if err := db.WalkLeavesForSync(ctx, func(leave store.LeaveSync) error {
			add("leave:"+leave.SyncID, siteOr(cache.empSite[leave.EmployeeID]), leave, nil)
			return nil
		}); err != nil {
			return err
		}
	case aePeriodEmployee:
		drafts, err := s.draftPeriods(ctx, cache)
		if err != nil {
			return err
		}
		for _, period := range drafts {
			if err := db.WalkPeriodEmployees(ctx, period, func(employee payroll.Employee) error {
				add("pemp:"+period+":"+employee.ID, normalizeSite(employee.SiteID), PeriodEmployee{Period: period, Employee: employee}, nil)
				return nil
			}); err != nil {
				return err
			}
		}
	case aeNavette:
		if err := s.employeeSites(ctx, cache); err != nil {
			return err
		}
		drafts, err := s.draftPeriods(ctx, cache)
		if err != nil {
			return err
		}
		for _, period := range drafts {
			rows, err := db.ListNavette(ctx, "", period)
			if err != nil {
				return err
			}
			for _, row := range rows {
				site, known := cache.empSite[row.EmployeeID]
				if !known {
					site = normalizeSite(row.SiteID)
				}
				add("navrow:"+period+":"+row.EmployeeID, site, navetteCells(row.Days), navetteRow{site: site, days: row.Days})
			}
		}
	case aeEmployeeDoc:
		// Metadata only (the content is read when the record is sent): the
		// SHA-256 stands for the content. On the employee's current site; a
		// document of an employee not held here is not listed.
		if err := s.employeeSites(ctx, cache); err != nil {
			return err
		}
		docs, err := db.AllEmployeeDocuments(ctx)
		if err != nil {
			return err
		}
		for _, doc := range docs {
			site, known := cache.empSite[doc.EmployeeID]
			if !known {
				continue
			}
			add(aeEmployeeDoc+":"+doc.ID, site, doc, nil)
		}
	case aeCNSSSituation:
		rows, err := db.AllCNSSSituations(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			site, err := db.EmployeeSiteByCNSS(ctx, row.CNSS)
			if err != nil {
				return err
			}
			data := CNSSSituation{Period: row.Period, CNSS: row.CNSS, Code: row.Code}
			add("cnsssit:"+row.Period+":"+row.CNSS, siteOr(site), data, nil)
		}
	}
	cache.loaded[entity] = true
	return nil
}

func siteOr(site string) string { return normalizeSite(site) }

// navetteRow is the emission form of a navette row.
type navetteRow struct {
	site string
	days map[int]string
}

// navetteCells is the hashed value of a navette row: its filled cells.
func navetteCells(days map[int]string) map[string]string {
	cells := make(map[string]string, len(days))
	for day, code := range days {
		if code != "" {
			cells[strconv.Itoa(day)] = code
		}
	}
	return cells
}

// loadRecord implements digestSource: the record, its hash, its clocks and
// the changes that send it with its original times.
func (s StoreState) loadRecord(ctx context.Context, cache *recordCache, key string) (digestRecord, bool, error) {
	entity := entityOfKey(key)
	if aeEntityKind[entity] == "" {
		return digestRecord{}, false, nil
	}
	if err := s.loadEntity(ctx, cache, entity); err != nil {
		return digestRecord{}, false, err
	}
	cached, found := cache.records[key]
	if !found {
		return digestRecord{}, false, nil
	}
	hash, err := hashRecordAt(entity, cached.data, cache.fieldLevel())
	if err != nil {
		return digestRecord{}, false, err
	}
	record := digestRecord{entity: entity, key: key, domain: cached.domain, hash: hash, consistent: true}
	if entity == aeNavette {
		row := cached.emit.(navetteRow)
		if err := s.navetteChanges(ctx, &record, row); err != nil {
			return digestRecord{}, false, err
		}
		return record, true, nil
	}
	clock, hasClock, err := s.Store.NewestRecordClock(ctx, key)
	if err != nil {
		return digestRecord{}, false, err
	}
	if hasClock {
		record.clock = clock
	}
	kind := aeEntityKind[entity]
	data := cached.data
	if cached.emit != nil {
		data = cached.emit
	}
	site := cached.domain
	if IsCommonKind(kind) {
		site = DomainCommon
		if entity == aeSiteIdentity {
			site = strings.TrimPrefix(key, "siteid:")
		}
	}
	at := max(record.clock.At, 1) // never the event's time: no clock is older than any
	var fields map[string]int64
	if FieldMerged(kind) {
		raw, err := json.Marshal(data)
		if err != nil {
			return digestRecord{}, false, err
		}
		values, err := recordFields(kind, raw)
		if err != nil {
			return digestRecord{}, false, err
		}
		known, err := s.Store.RecordFieldClockList(ctx, key)
		if err != nil {
			return digestRecord{}, false, err
		}
		fields = map[string]int64{}
		for fieldKeyText, fieldClock := range known {
			field := strings.TrimPrefix(fieldKeyText, key+"#")
			value, present := values[field]
			if fieldClock.Hash != "" {
				switch {
				case present && fieldHash(value) != fieldClock.Hash:
					record.consistent = false
				case !present && fieldClock.Hash != absentHash && !keptWhenAbsent[kind][field]:
					record.consistent = false
				}
			}
			if fieldClock.At > 0 && (present || fieldClock.Hash == absentHash) {
				fields[field] = fieldClock.At
			}
		}
	}
	var changes []Change
	switch entity {
	case aeLetterhead, aeTemplates, aeSiteIdentity:
		changes, err = ChunkedChanges(kind, site, data)
	case aeEmployeeDoc:
		doc := data.(store.EmployeeDocument)
		if !doc.Deleted {
			if doc, err = s.Store.GetEmployeeDocument(ctx, doc.ID, true); err != nil {
				return digestRecord{}, false, err
			}
		}
		changes, err = EmployeeDocumentChanges(site, doc)
	default:
		var change Change
		change, err = NewChange(kind, site, data)
		changes = []Change{change}
	}
	if err != nil {
		return digestRecord{}, false, err
	}
	for i := range changes {
		changes[i].At = at
		changes[i].Fields = fields
	}
	record.changes = changes
	return record, true, nil
}

// navetteChanges reads the cell clocks of a navette row: the row's clock is
// its newest cell; the cells are sent grouped by their own time (a cell
// cleared since keeps its clock and is sent empty).
func (s StoreState) navetteChanges(ctx context.Context, record *digestRecord, row navetteRow) error {
	parts := strings.SplitN(record.key, ":", 3)
	if len(parts) != 3 {
		return nil
	}
	month, employee := parts[1], parts[2]
	keys := make([]string, 31)
	for day := 1; day <= 31; day++ {
		keys[day-1] = "nav:" + month + ":" + employee + ":" + strconv.Itoa(day)
	}
	clocks, err := s.Store.EntityClocks(ctx, keys)
	if err != nil {
		return err
	}
	byTime := map[int64][]store.NavetteEntry{}
	for day := 1; day <= 31; day++ {
		clock, clocked := clocks[keys[day-1]]
		code := row.days[day]
		if !clocked && code == "" {
			continue
		}
		at := int64(1)
		if clocked {
			at = max(clock.At, 1)
			if clock.Beats(record.clock) {
				record.clock = clock
			}
		}
		byTime[at] = append(byTime[at], store.NavetteEntry{SiteID: row.site, Month: month, EmployeeID: employee, Day: day, Code: code})
	}
	times := make([]int64, 0, len(byTime))
	for at := range byTime {
		times = append(times, at)
	}
	slices.Sort(times)
	for _, at := range times {
		// Half-day cells in their own change: an older poste refuses their
		// codes and must still apply the whole days (as App.navetteChanges).
		var whole, halves []store.NavetteEntry
		for _, entry := range byTime[at] {
			if store.IsHalfDayNavetteCode(entry.Code) {
				halves = append(halves, entry)
			} else {
				whole = append(whole, entry)
			}
		}
		for _, entries := range [][]store.NavetteEntry{whole, halves} {
			if len(entries) == 0 {
				continue
			}
			change, err := NewChange(KindNavetteSave, row.site, NavetteData{SiteID: row.site, Month: month, Entries: entries})
			if err != nil {
				return err
			}
			change.At = at
			record.changes = append(record.changes, change)
		}
	}
	return nil
}

// tombstone implements digestSource: the delete clock of a record that is
// not held here (employees, leaves; a cleared CNSS situation).
func (s StoreState) tombstone(ctx context.Context, key string) (aeClock, bool, error) {
	switch entityOfKey(key) {
	case aeEmployee, aeLeave, aeCNSSSituation:
	default:
		return aeClock{}, false, nil
	}
	clocks, err := s.Store.EntityClocks(ctx, []string{key})
	if err != nil {
		return aeClock{}, false, err
	}
	clock, found := clocks[key]
	return clock, found && clock.At > 0, nil
}

// absentChange is the change that removes a record on a domain: a delete,
// or an emptied CNSS situation. ok is false for entities without one.
func absentChange(key, domain string) (Change, bool) {
	var change Change
	var err error
	switch entityOfKey(key) {
	case aeEmployee:
		change, err = NewChange(KindEmployeeDelete, domain, EmployeeDelete{ID: strings.TrimPrefix(key, "emp:")})
	case aeLeave:
		change, err = NewChange(KindLeaveDelete, domain, LeaveDelete{SyncID: strings.TrimPrefix(key, "leave:")})
	case aeCNSSSituation:
		parts := strings.SplitN(key, ":", 3)
		if len(parts) != 3 {
			return Change{}, false
		}
		change, err = NewChange(KindCNSSSituationSave, domain, CNSSSituation{Period: parts[1], CNSS: parts[2]})
	default:
		return Change{}, false
	}
	return change, err == nil
}
