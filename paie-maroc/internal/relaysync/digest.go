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
	raw, err := json.Marshal(data)
	if err != nil {
		return recordHash{}, err
	}
	canonical, err := canonicalRecord(entity, raw)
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
	tree     map[string]map[string]*entityDigest // domain → entity
	records  int
}

// digestVisit receives one record during a walk.
type digestVisit func(entity, key, domain string, hash recordHash) error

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

// computeDigest walks the source and builds the digest tree.
func computeDigest(ctx context.Context, source digestSource, seq int64, covers func(string) bool, now time.Time) (*digestSet, error) {
	set := &digestSet{seq: seq, computed: now, tree: map[string]map[string]*entityDigest{}}
	seen := map[string]bool{}
	err := source.walkDigest(ctx, covers, func(entity, key, domain string, hash recordHash) error {
		if !covers(domain) || seen[domain+"\x00"+key] {
			return nil
		}
		seen[domain+"\x00"+key] = true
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
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, byEntity := range set.tree {
		for _, digest := range byEntity {
			digest.seal()
		}
	}
	return set, nil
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
