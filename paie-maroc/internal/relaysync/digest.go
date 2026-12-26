package relaysync

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"math/big"
	"sort"
	"strings"
	"time"
)

// Anti-entropy digests (PROTOCOL.md « anti-entropy »): every poste hashes
// the synced records it holds over a canonical encoding, so two postes at
// the same chain position can tell, with a few hashes, whether they hold
// the same data and, if not, which records differ.
//
// Records are grouped by key domain ("*" or a site), entity and bucket (the
// first byte of SHA-256 of the record key: 256 buckets). A bucket hashes its
// sorted (key, value hash) pairs; an entity hashes its 256 bucket hashes.
// Clocks are not part of the digest: the same value applied on two postes
// keeps different clock rows (author, bumped times) and must still match.

// digestVersion changes whenever the canonical encoding changes: postes of
// different versions never compare (no endless repairs). An entity added
// later is not a new version: it is compared only with peers that announce
// it in their summary (aeSummary.SV, see aeEntityFrom), so a group mixing
// versions keeps repairing every entity both sides know (0.5.33 included).
const digestVersion = 1

// aeEntityFrom is the schema version (Change.SV) from which a poste digests
// an entity added after the first digest; a peer announcing an older one
// (0.5.33 announces none) is never compared on it.
var aeEntityFrom = map[string]int{aeEmployeeDoc: 3}

// aeComparable reports an entity compared with a peer of schema version sv.
func aeComparable(entity string, sv int) bool { return sv >= aeEntityFrom[entity] }

// Field levels: a field added to a kind after the first digest (schema
// added maps, e.g. dailyPaid in v4) is dropped by an older poste on apply,
// so it is hashed only between postes that both keep it. A digest is
// computed at a field level (a schema version): the fields added after it
// are left out of every record's hash.
//
// aeBaseSV is the field level of the summary roots every poste reads ("d"):
// postes before field-level digests (0.5.33: sv 2, 0.5.34: sv 3) hash no
// field added after v3. The roots at the higher levels this poste knows
// travel beside them (aeSummary.Levels), for updated peers only.
const aeBaseSV = 3

// aeFieldLevel is the field level a pair compares at: the older side's
// (a peer announcing none, 0.5.33, is at the base level).
func aeFieldLevel(peerSV, ownSV int) int {
	return min(max(peerSV, aeBaseSV), max(ownSV, aeBaseSV))
}

// aeLevels lists the field levels a poste of schema version sv digests at
// (the base level first).
func aeLevels(sv int) []int {
	levels := []int{aeBaseSV}
	for level := aeBaseSV + 1; level <= sv; level++ {
		levels = append(levels, level)
	}
	return levels
}

// digestBuckets is the number of buckets of an entity.
const digestBuckets = 256

// Entities (the key prefix of their records, see ClockKeys).
const (
	aeSettings       = "settings"
	aeSite           = "site"
	aeSiteIdentity   = "siteid"
	aeLetterhead     = "letterhead"
	aeTemplates      = "tpl" // one record per template (doc_template.save)
	aeEmployee       = "emp"
	aePeriodEmployee = "pemp"
	aeLeave          = "leave"
	aeNavette        = "navrow" // one record per (draft month, employee): its cells
	aeCNSSSituation  = "cnsssit"
	// One record per employee document (metadata; content by its SHA-256).
	// Sorts after "emp": a repair sends an employee before its documents.
	aeEmployeeDoc = "empdoc"
)

// aeEntities lists the entities covered by the digest. Not covered (their
// own rules or chain order, no record clock): talents and their onboarding,
// reminder marks, punches, month lifecycle and closed months, numbering,
// user directories and employee photos.
var aeEntities = []string{aeSettings, aeSite, aeSiteIdentity, aeLetterhead, aeTemplates,
	aeEmployee, aePeriodEmployee, aeLeave, aeNavette, aeCNSSSituation, aeEmployeeDoc}

// aeEntityKind is the change kind that carries a record of each entity.
var aeEntityKind = map[string]string{
	aeSettings: KindSettingsSave, aeSite: KindSiteSave, aeSiteIdentity: KindSiteIdentitySave,
	aeLetterhead: KindLetterheadSave, aeTemplates: KindDocTemplateSave, aeEmployee: KindEmployeeSave,
	aePeriodEmployee: KindPeriodEmployeeSave, aeLeave: KindLeaveSave, aeNavette: KindNavetteSave,
	aeCNSSSituation: KindCNSSSituationSave, aeEmployeeDoc: KindEmployeeDocumentSave,
}

// aeLocalFields are local-only fields left out of a record's hash (top
// level of the record, inside its field container for month employees).
var aeLocalFields = map[string]map[string]bool{
	// The picker logo is optional on the wire (absent keeps the local one).
	aeSite: {"logo": true},
	// The resolved prime d'ancienneté (each poste resolves it with its own
	// company setting): the fiche's choice (seniorityMode) is compared.
	aeEmployee:       {"seniorityOff": true},
	aePeriodEmployee: {"seniorityOff": true},
}

// entityOfKey returns the entity of a record key.
func entityOfKey(key string) string {
	entity, _, _ := strings.Cut(key, ":")
	return entity
}

// bucketOf returns the bucket of a record key.
func bucketOf(key string) int {
	sum := sha256.Sum256([]byte(key))
	return int(sum[0])
}

// recordHash is the hash of a record's canonical value.
type recordHash [16]byte

// hashRecord hashes the data of an entity's record (the change data it is
// sent with) over its canonical encoding.
func hashRecord(entity string, data any) (recordHash, error) {
	return hashRecordAt(entity, data, SchemaVersion)
}

// hashRecordAt hashes a record at a field level (fields added after it left
// out).
func hashRecordAt(entity string, data any, level int) (recordHash, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return recordHash{}, err
	}
	canonical, err := canonicalRecordAt(entity, raw, level)
	if err != nil {
		return recordHash{}, err
	}
	sum := sha256.Sum256(canonical)
	var out recordHash
	copy(out[:], sum[:16])
	return out, nil
}

// canonicalRecord encodes a record's JSON canonically: keys sorted, numbers
// in their shortest exact form, RFC 3339 times in UTC, empty values (null,
// "", 0, false, [], {}) dropped like omitempty, local-only fields dropped.
func canonicalRecord(entity string, raw []byte) ([]byte, error) {
	return canonicalRecordAt(entity, raw, SchemaVersion)
}

// canonicalRecordAt is canonicalRecord at a field level: the fields of the
// entity's kind added after level are dropped too.
func canonicalRecordAt(entity string, raw []byte, level int) ([]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	if object, ok := value.(map[string]any); ok {
		drop := aeLocalFields[entity]
		target := object
		if container := fieldContainers[aeEntityKind[entity]]; container != "" {
			if inner, ok := object[container].(map[string]any); ok {
				target = inner
			}
		}
		for field := range drop {
			delete(target, field)
		}
		for field, version := range schemas[aeEntityKind[entity]].added {
			if version > level {
				delete(target, field)
			}
		}
	}
	normal, keep := canonicalValue(value)
	if !keep {
		normal = nil
	}
	return json.Marshal(normal)
}

// canonicalValue normalises one JSON value; false when it is empty.
func canonicalValue(value any) (any, bool) {
	switch typed := value.(type) {
	case nil:
		return nil, false
	case bool:
		return true, typed
	case string:
		if typed == "" {
			return nil, false
		}
		if len(typed) >= 20 && strings.Contains(typed, "T") {
			if at, err := time.Parse(time.RFC3339Nano, typed); err == nil {
				return at.UTC().Format(time.RFC3339Nano), true
			}
		}
		return typed, true
	case json.Number:
		number, ok := new(big.Rat).SetString(string(typed))
		if !ok {
			return string(typed), true
		}
		if number.Sign() == 0 {
			return nil, false
		}
		if number.IsInt() {
			return json.Number(number.Num().String()), true
		}
		text := number.FloatString(12)
		text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
		return json.Number(text), true
	case []any:
		out := make([]any, len(typed))
		empty := true
		for i, item := range typed {
			normal, keep := canonicalValue(item)
			if keep {
				out[i], empty = normal, false
			}
		}
		if empty {
			return nil, false
		}
		return out, true
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			if normal, keep := canonicalValue(item); keep {
				out[key] = normal
			}
		}
		if len(out) == 0 {
			return nil, false
		}
		return out, true
	}
	return value, true
}

// digestEntry is one record of a bucket.
type digestEntry struct {
	key  string
	hash recordHash
}

// entityDigest is the digest of one entity in one domain.
type entityDigest struct {
	buckets [digestBuckets][]digestEntry
	hashes  [digestBuckets][8]byte
	root    [32]byte
}

// digestSet is the digest of every domain this poste holds, at one chain
// position.
type digestSet struct {
	seq      int64
	computed time.Time
	level    int                                 // field level (see aeFieldLevel)
	tree     map[string]map[string]*entityDigest // domain → entity
	records  int
}

// digestVisit receives one record during a walk: data is its hashed value
// (the change data it is sent with).
type digestVisit func(entity, key, domain string, data any) error

// digestSource enumerates and reads back the synced records (implemented by
// StoreState, see digest_store.go).
type digestSource interface {
	// walkDigest visits every synced record of the domains covered.
	walkDigest(ctx context.Context, covers func(domain string) bool, visit digestVisit) error
	// loadRecord reads one record for comparison and repair; false when it
	// is not held here.
	loadRecord(ctx context.Context, cache *recordCache, key string) (digestRecord, bool, error)
	// tombstone returns the delete clock kept for a record not held here.
	tombstone(ctx context.Context, key string) (aeClock, bool, error)
}

// computeDigest walks the source and builds the digest tree (every field
// this build knows).
func computeDigest(ctx context.Context, source digestSource, seq int64, covers func(string) bool, now time.Time) (*digestSet, error) {
	sets, err := computeDigests(ctx, source, seq, covers, now, []int{SchemaVersion})
	if err != nil {
		return nil, err
	}
	return sets[SchemaVersion], nil
}

// computeDigests walks the source once and builds the digest tree at each
// field level.
func computeDigests(ctx context.Context, source digestSource, seq int64, covers func(string) bool, now time.Time, levels []int) (map[int]*digestSet, error) {
	sets := map[int]*digestSet{}
	for _, level := range levels {
		sets[level] = &digestSet{seq: seq, computed: now, level: level, tree: map[string]map[string]*entityDigest{}}
	}
	seen := map[string]bool{}
	err := source.walkDigest(ctx, covers, func(entity, key, domain string, data any) error {
		if !covers(domain) || seen[domain+"\x00"+key] {
			return nil
		}
		seen[domain+"\x00"+key] = true
		for _, set := range sets {
			hash, err := hashRecordAt(entity, data, set.level)
			if err != nil {
				return err
			}
			byEntity := set.tree[domain]
			if byEntity == nil {
				byEntity = map[string]*entityDigest{}
				set.tree[domain] = byEntity
			}
			digest := byEntity[entity]
			if digest == nil {
				digest = &entityDigest{}
				byEntity[entity] = digest
			}
			bucket := bucketOf(key)
			digest.buckets[bucket] = append(digest.buckets[bucket], digestEntry{key: key, hash: hash})
			set.records++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, set := range sets {
		for _, byEntity := range set.tree {
			for _, digest := range byEntity {
				digest.seal()
			}
		}
	}
	return sets, nil
}

// seal sorts the buckets and computes their hashes and the root.
func (digest *entityDigest) seal() {
	root := sha256.New()
	for i := range digest.buckets {
		entries := digest.buckets[i]
		sort.Slice(entries, func(a, b int) bool { return entries[a].key < entries[b].key })
		if len(entries) > 0 {
			sum := sha256.New()
			for _, entry := range entries {
				sum.Write([]byte(entry.key))
				sum.Write([]byte{0})
				sum.Write(entry.hash[:])
			}
			copy(digest.hashes[i][:], sum.Sum(nil))
		}
		root.Write(digest.hashes[i][:])
	}
	copy(digest.root[:], root.Sum(nil))
}

// entity returns the digest of an entity in a domain (an empty one when
// nothing is held).
func (set *digestSet) entity(domain, entity string) *entityDigest {
	if digest := set.tree[domain][entity]; digest != nil {
		return digest
	}
	empty := &entityDigest{}
	empty.seal()
	return empty
}

// bucketVector encodes the bucket hashes of an entity.
func (digest *entityDigest) bucketVector() string {
	out := make([]byte, 0, digestBuckets*8)
	for i := range digest.hashes {
		out = append(out, digest.hashes[i][:]...)
	}
	return B64(out)
}

// differingBuckets compares a remote bucket vector with the local hashes.
func (digest *entityDigest) differingBuckets(vector string) ([]int, bool) {
	raw, err := UnB64(vector)
	if err != nil || len(raw) != digestBuckets*8 {
		return nil, false
	}
	var out []int
	for i := range digest.hashes {
		if !bytes.Equal(raw[i*8:i*8+8], digest.hashes[i][:]) {
			out = append(out, i)
		}
	}
	return out, true
}

// rootMAC keys an entity root with the domain key, so that only the
// members holding that domain can compare it (a branch never learns
// anything about another site's data).
func rootMAC(wire uint64, key []byte, domain, entity string, root [32]byte) string {
	mac := hmac.New(sha256.New, key)
	var version [8]byte
	binary.BigEndian.PutUint64(version[:], wire)
	mac.Write([]byte("PAIE-AE-ROOT\n"))
	mac.Write(version[:])
	mac.Write([]byte(domain + "\n" + entity + "\n"))
	mac.Write(root[:])
	return B64(mac.Sum(nil)[:12])
}
