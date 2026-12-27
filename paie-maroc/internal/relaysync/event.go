package relaysync

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Roles.
const (
	RoleOwner   = "owner"
	RoleAdmin   = "admin"
	RolePaie    = "paie"
	RoleLecteur = "lecteur"
)

// Scopes.
const (
	ScopeSettings   = "settings"
	ScopePayroll    = "payroll"
	ScopeAttendance = "attendance"
)

// Change kinds.
const (
	KindSettingsSave       = "settings.save"
	KindSiteSave           = "site.save"
	KindEmployeeSave       = "employee.save"
	KindEmployeeDelete     = "employee.delete"
	KindPeriodCreate       = "period.create"
	KindPeriodEmployeeSave = "period_employee.save"
	KindNavetteSave        = "navette.save"
	// Added with protocol content v1 (same scopes; older clients skip them).
	KindSiteDelete      = "site.delete"
	KindPeriodSnapshots = "period.snapshots"
	KindPeriodClose     = "period.close"
	KindPeriodReopen    = "period.reopen"
	KindPeriodDelete    = "period.delete"
	KindLeaveSave       = "leave.save"
	KindLeaveDelete     = "leave.delete"
	KindPunchBatch      = "punch.batch"
	KindPunchCorrect    = "punch.correct"
	// Cross-site user administration (existing scopes: no relay change).
	// user.directory: every instance publishes its accounts (payroll scope so
	// that « paie » instances can publish too); user.command: an order of
	// the group owner's administrator to one instance (settings scope,
	// accepted from the owner only, see StoreApplier).
	KindUserDirectory = "user.directory"
	KindUserCommand   = "user.command"
	// Matricules across sites and payroll exits (older clients skip them):
	// period_employee.remove: « Retirer de ce mois » (draft month only);
	// matricule_scheme.save: the numbering scheme, set by the main site
	// (owner) only, without any installation code;
	// installation.code: the code an installation adds to its matricules
	// (first claim in chain order wins).
	KindPeriodEmployeeRemove = "period_employee.remove"
	KindMatriculeScheme      = "matricule_scheme.save"
	KindInstallationCode     = "installation.code"
	// Document models shared by the whole company (one global set each, like
	// settings.save): the letterhead (antête) and the document templates.
	// Older clients skip them.
	KindLetterheadSave   = "letterhead.save"
	KindDocTemplatesSave = "doc_templates.save"
	// doc_template.save (schema version 2): one template, merged per
	// template (last writer wins on « tpl:<id> »), Deleted as a tombstone.
	// New postes emit it; the whole-set doc_templates.save of 0.5.x postes
	// is merged per template too and never removes a template.
	KindDocTemplateSave = "doc_template.save"
	// blob.chunk carries one slice of an over-size global-config change (a
	// letterhead with a logo, a large template set) that exceeds the per-event
	// budget; the receiver reassembles the slices into the inner change. Older
	// clients skip it (they then miss only over-size config, never corrupt).
	KindBlobChunk = "blob.chunk"
	// Talents & stagiaires and their onboarding checklist, site-scoped by the
	// talent's site like employee.* (older clients skip them). Conflicts are
	// resolved by last-writer-wins on the origin UTC updatedAt, rank then kid
	// on a tie; the conversion is a sticky latch (see store/talent_sync.go).
	KindTalentSave             = "talent.save"
	KindTalentDelete           = "talent.delete"
	KindTalentOnboardingSave   = "talent_onboarding.save"
	KindTalentOnboardingDelete = "talent_onboarding.delete"
	// Annual reminders « Fait » / « Reporter » of one occurrence, site-scoped
	// by the employee's site (older clients skip it). Last-writer-wins on the
	// origin UTC updatedAt, rank then kid on a tie (store/reminder_marks.go).
	KindReminderMarkSave = "reminder_mark.save"
	// A site's own legal identity and letterhead (Sites › identité, with its
	// logo): keyed by the site, in the common domain so every poste shows the
	// same site picker logos and documents. Site-gated on write; chunked like
	// the letterhead when the logo exceeds one event. Older clients skip it.
	KindSiteIdentitySave = "site_identity.save"
	// One session per user across the group: a sign-in publishes
	// session.claim {username, at, session}; every other poste ends its own
	// session of that username opened before at, and revokes that account's
	// « Rester connecté » tokens issued before it. Common domain (every
	// member, branches included); older clients skip it.
	KindSessionClaim = "session.claim"
	// Closed months for the postes joining later (group seed, invitations):
	// period.archive carries gzip-compressed frozen pays of one site (site
	// domain), staged like period.snapshots; period.archive_close closes the
	// month with them unless it is already closed here (a closed month stays
	// as it is). Older clients skip both.
	KindPeriodArchive      = "period.archive"
	KindPeriodArchiveClose = "period.archive_close"
)

// KindCNSSSituationSave (V3.10) carries the e-BDS situation chosen for a
// préétabli employee left out of the payroll ({period, cnss, code}; "" code
// clears it), on the employee's site domain. Last writer wins per period and
// CNSS number. Older clients ignore it.
const KindCNSSSituationSave = "cnss_situation.save"

// KindDeviceAuthorize records in the group a poste authorised (or revoked)
// by its device ID (V3.11): the allowlist every main-site admin manages.
// Written by the owner or an all-sites admin.
const KindDeviceAuthorize = "device.authorize"

// KindEmployeeDocumentSave (schema version 3) carries one document of an
// employee (fiche collaborateur › Documents), on the employee's site domain:
// last writer wins per document id (« empdoc:<id> »), Deleted as a tombstone,
// Content (base64) absent for a rename. Over one event it travels as
// blob.site_chunk slices. Older clients skip it (unknown kind).
const KindEmployeeDocumentSave = "employee_document.save"

// KindSiteBlobChunk is blob.chunk for a site-domain change (an employee
// document): sealed with the key of its site, never the common key every
// branch holds, and written by the payroll scope. Older clients skip it
// (unknown kind: no error, no quarantine).
const KindSiteBlobChunk = "blob.site_chunk"

// IsChunkKind reports a slice of a chunked change (blob.chunk, blob.site_chunk).
func IsChunkKind(kind string) bool { return kind == KindBlobChunk || kind == KindSiteBlobChunk }

// MaxCiphertext is the relay's per-event ciphertext limit.
const MaxCiphertext = 256 << 10

var kindScope = map[string]string{
	KindSettingsSave:       ScopeSettings,
	KindSiteSave:           ScopeSettings,
	KindEmployeeSave:       ScopePayroll,
	KindEmployeeDelete:     ScopePayroll,
	KindPeriodCreate:       ScopePayroll,
	KindPeriodEmployeeSave: ScopePayroll,
	KindNavetteSave:        ScopeAttendance,
	KindSiteDelete:         ScopeSettings,
	KindPeriodSnapshots:    ScopePayroll,
	KindPeriodClose:        ScopePayroll,
	KindPeriodReopen:       ScopePayroll,
	KindPeriodDelete:       ScopePayroll,
	KindLeaveSave:          ScopePayroll,
	KindLeaveDelete:        ScopePayroll,
	KindPunchBatch:         ScopeAttendance,
	KindPunchCorrect:       ScopeAttendance,
	KindUserDirectory:      ScopePayroll,
	KindUserCommand:        ScopeSettings,

	KindPeriodEmployeeRemove: ScopePayroll,
	KindMatriculeScheme:      ScopeSettings,
	KindInstallationCode:     ScopePayroll,
	KindLetterheadSave:       ScopeSettings,
	KindDocTemplatesSave:     ScopeSettings,
	KindDocTemplateSave:      ScopeSettings,
	KindBlobChunk:            ScopeSettings,

	KindTalentSave:             ScopePayroll,
	KindTalentDelete:           ScopePayroll,
	KindTalentOnboardingSave:   ScopePayroll,
	KindTalentOnboardingDelete: ScopePayroll,

	KindReminderMarkSave: ScopePayroll,

	KindSiteIdentitySave: ScopeSettings,

	KindCNSSSituationSave: ScopePayroll,
	KindDeviceAuthorize:   ScopeSettings,

	KindSessionClaim:       ScopePayroll,
	KindPeriodArchive:      ScopePayroll,
	KindPeriodArchiveClose: ScopePayroll,

	KindEmployeeDocumentSave: ScopePayroll,
	KindSiteBlobChunk:        ScopePayroll,
}

// globalConfigKinds are company-wide config kinds that any owner/admin may set
// regardless of their site claim — one shared global set, last save wins. A
// site-scoped admin may write these even though their claim does not cover "*".
var globalConfigKinds = map[string]bool{
	KindLetterheadSave: true, KindDocTemplatesSave: true, KindDocTemplateSave: true, KindBlobChunk: true,
}

// IsGlobalConfigKind reports whether a kind is a company-wide config kind a
// site-scoped admin may still write.
func IsGlobalConfigKind(kind string) bool { return globalConfigKinds[kind] }

// ScopeOf returns the scope of a change kind ("" when unknown).
func ScopeOf(kind string) string { return kindScope[kind] }

// RoleAllows reports whether a role may write a scope.
func RoleAllows(role, scope string) bool {
	switch scope {
	case ScopeSettings:
		return role == RoleOwner || role == RoleAdmin
	case ScopePayroll, ScopeAttendance:
		return role == RoleOwner || role == RoleAdmin || role == RolePaie
	}
	return false
}

// ValidRole reports whether role is known.
func ValidRole(role string) bool {
	return role == RoleOwner || role == RoleAdmin || role == RolePaie || role == RoleLecteur
}

// Event is the wire form of a chain entry.
type Event struct {
	Seq    int64  `json:"seq"`
	Prev   string `json:"prev"`
	Author string `json:"author,omitempty"`
	TS     int64  `json:"ts"`
	Epoch  int64  `json:"epoch"`
	Scope  string `json:"scope"`
	// Domain is the key domain of a v2 event ("*" or a site id; V2.4).
	Domain string `json:"domain,omitempty"`
	CT     string `json:"ct"`
	Sig    string `json:"sig"`
	Hash   string `json:"hash,omitempty"`
	// BID is the sender's payload id, the same on every retry of one batch:
	// the relay's dedupe key (not signed; never trusted for anything else).
	BID string `json:"bid,omitempty"`
}

// Head is the tip of the chain.
type Head struct {
	Seq  int64  `json:"seq"`
	Hash string `json:"hash"`
}

// Change is one idempotent upsert/delete.
type Change struct {
	Kind string          `json:"kind"`
	Site string          `json:"site"`
	Data json.RawMessage `json:"data"`
	// At is the UTC time the change was made at its origin (Unix ms), set
	// when it is queued: a change queued while sync was off keeps the time of
	// the edit. Receivers resolve conflicts on it (last writer wins, see
	// clock.go). Older clients neither send nor read it (chain order).
	At int64 `json:"at,omitempty"`
	// Fields lists, for a record saved as a whole (FieldMerged kinds), the
	// fields that changed at the origin versus its previous value, each with
	// its origin time; Data still carries the whole record (older clients
	// apply it as before). Present, even empty, means field-level merge: the
	// receiver applies each field newer than its own clock of that field.
	// Absent (older clients): whole-record last writer wins on At.
	Fields map[string]int64 `json:"fields,omitempty"`
	// SV is the version of the data model the change was written with
	// (schema.go); absent from 0.5.x postes (lenient decoding). Older
	// receivers ignore it.
	SV int `json:"sv,omitempty"`
	// Ext lists the fields of Data added by a model newer than version 1
	// (field → version): a receiver of an older model sets them aside.
	Ext map[string]int `json:"ext,omitempty"`
	// RG is the renumber generation of the change's site when it was
	// written (the site's last « Réordonner les matricules » applied at its
	// origin, "" before any): a receiver further along maps the matricules
	// it names (renumber.go). Absent before model v5.
	RG string `json:"rg,omitempty"`
	// Edited (local, never sent) lists the fields the user changed in the
	// form of a field-merged save; nil: unknown, every field whose value
	// differs from the last one known here counts as changed.
	Edited []string `json:"-"`
}

// MarshalJSON keeps an empty but present Fields ("fields":{}: a save that
// changed nothing must not fall back to a whole-record overwrite).
func (change Change) MarshalJSON() ([]byte, error) {
	type plain Change
	out := struct {
		plain
		Fields *map[string]int64 `json:"fields,omitempty"`
	}{plain: plain(change)}
	if change.Fields != nil {
		out.Fields = &change.Fields
	}
	return json.Marshal(out)
}

// BlobChunk is one slice of an over-size global-config change (KindBlobChunk).
// Slices of one BlobID arrive in chain order (Seq 0..Total-1); the receiver
// concatenates Data (base64 of the inner change's JSON) and applies the
// reconstructed Change{Kind: Inner, Site: Site, Data: <joined>}.
type BlobChunk struct {
	BlobID string `json:"id"`
	Inner  string `json:"kind"`
	Site   string `json:"site"`
	Seq    int    `json:"seq"`
	Total  int    `json:"total"`
	Data   string `json:"data"`
}

// Payload is the decrypted content of an event.
type Payload struct {
	V       int      `json:"v"`
	ID      string   `json:"id"`
	Changes []Change `json:"changes"`
}

// SealEvent encrypts and signs a payload at the given chain position.
func SealEvent(identity *Identity, room string, head Head, ts, epoch int64, key []byte, scope string, plaintext []byte) (Event, error) {
	seq := head.Seq + 1
	author := identity.Kid()
	ct, err := Seal(key, plaintext, eventAAD(room, seq, author, epoch, scope))
	if err != nil {
		return Event{}, err
	}
	if len(ct) > MaxCiphertext {
		return Event{}, errors.New("relaysync: événement trop volumineux")
	}
	canonical := CanonicalEvent(room, seq, head.Hash, author, ts, epoch, scope, ct)
	sig := identity.Sign(canonical)
	return Event{
		Seq: seq, Prev: head.Hash, Author: author, TS: ts, Epoch: epoch, Scope: scope,
		CT: B64(ct), Sig: B64(sig), Hash: EventHash(canonical, sig),
	}, nil
}

// Installation kinds of a v2 room (V2.1).
const (
	InstallMain   = "main"
	InstallClone  = "clone"
	InstallBranch = "branch"
)

// DomainCommon is the key domain of the data shared by the whole group (V2.3).
const DomainCommon = "*"

// DomainAll is the key domain held only by all-sites members (main site and
// its clones, all-sites admins): it seals the full-database backups, which a
// branch site must not read (V2.10).
const DomainAll = "@all"

// MainSite is the main site, never part of a branch claim.
const MainSite = "SITE-01"

// commonKinds are the change kinds of the common domain "*" (V2.4); every
// other kind belongs to the domain of its site.
var commonKinds = map[string]bool{
	KindSettingsSave: true, KindMatriculeScheme: true, KindInstallationCode: true, KindPeriodCreate: true,
	KindPeriodReopen: true, KindPeriodDelete: true, KindPeriodClose: true, KindUserDirectory: true, KindUserCommand: true,
	KindLetterheadSave: true, KindDocTemplatesSave: true, KindDocTemplateSave: true, KindBlobChunk: true, KindSiteIdentitySave: true,
	KindSessionClaim: true, KindPeriodArchiveClose: true,
}

// IsCommonKind reports whether a change kind belongs to the common domain.
func IsCommonKind(kind string) bool { return commonKinds[kind] }

// DomainOf returns the v2 key domain of a change: "*" for common kinds, the
// change's site otherwise. A site kind marked "*" (all sites) has no valid
// domain (""): it must never be sealed with the common key that every
// branch holds.
func DomainOf(change Change) string {
	if commonKinds[change.Kind] {
		return DomainCommon
	}
	if site := normalizeSite(change.Site); site != DomainCommon {
		return site
	}
	return ""
}

// ClaimCoversDomain reports whether a claim's sites cover a key domain ("*"
// is covered by every member).
func ClaimCoversDomain(sites, domain string) bool {
	if domain == DomainAll {
		return sites == "*"
	}
	return domain == DomainCommon || (domain != "" && SitesCover(sites, domain))
}

// SealEventV2 encrypts and signs a v2 payload with the key of its domain.
func SealEventV2(identity *Identity, room string, head Head, ts, epoch int64, key []byte, scope, domain string, plaintext []byte) (Event, error) {
	seq := head.Seq + 1
	author := identity.Kid()
	ct, err := Seal(key, plaintext, eventAADV2(room, seq, author, epoch, scope, domain))
	if err != nil {
		return Event{}, err
	}
	if len(ct) > MaxCiphertext {
		return Event{}, errors.New("relaysync: événement trop volumineux")
	}
	canonical := CanonicalEventV2(room, seq, head.Hash, author, ts, epoch, scope, domain, ct)
	sig := identity.Sign(canonical)
	return Event{
		Seq: seq, Prev: head.Hash, Author: author, TS: ts, Epoch: epoch, Scope: scope, Domain: domain,
		CT: B64(ct), Sig: B64(sig), Hash: EventHash(canonical, sig),
	}, nil
}

// canonicalOf is the signed form of an event in a room of the given protocol.
func canonicalOf(room string, protocol int, event Event, ct []byte) string {
	if protocol == ProtocolV2 {
		return CanonicalEventV2(room, event.Seq, event.Prev, event.Author, event.TS, event.Epoch, event.Scope, event.Domain, ct)
	}
	return CanonicalEvent(room, event.Seq, event.Prev, event.Author, event.TS, event.Epoch, event.Scope, ct)
}

// VerifyEvent checks an event's hash and signature against the author's key.
func VerifyEvent(room string, event Event, authorSigPub []byte) error {
	return verifyEvent(room, 1, event, authorSigPub)
}

// VerifyEventV2 checks a v2 event (domain bound in the signature).
func VerifyEventV2(room string, event Event, authorSigPub []byte) error {
	return verifyEvent(room, ProtocolV2, event, authorSigPub)
}

func verifyEvent(room string, protocol int, event Event, authorSigPub []byte) error {
	if protocol == ProtocolV2 && event.Domain == "" {
		return errors.New("relaysync: événement sans domaine de clé")
	}
	ct, err := UnB64(event.CT)
	if err != nil {
		return errors.New("relaysync: chiffré mal encodé")
	}
	sig, err := UnB64(event.Sig)
	if err != nil {
		return errors.New("relaysync: signature mal encodée")
	}
	canonical := canonicalOf(room, protocol, event, ct)
	if EventHash(canonical, sig) != event.Hash {
		return errChainBroken
	}
	if KidOf(authorSigPub) != event.Author || !Verify(authorSigPub, canonical, sig) {
		return errors.New("relaysync: signature d'événement invalide")
	}
	return nil
}

// errChainBroken means the relay served a history that does not link.
var errChainBroken = errors.New("relaysync: chaîne d'événements rompue")

// errUnverifiable stops the sync on an event whose author has no verifiable
// claim (skipping it would let clients diverge silently).
var errUnverifiable = errors.New("relaysync: auteur d'événement non vérifiable")

// VerifyLink checks that event extends head.
func VerifyLink(head Head, event Event) error {
	if event.Seq != head.Seq+1 || event.Prev != head.Hash {
		return fmt.Errorf("%w (attendu seq %d)", errChainBroken, head.Seq+1)
	}
	return nil
}

// OpenEvent decrypts an event payload.
func OpenEvent(room string, event Event, key []byte) (Payload, error) {
	return openEvent(room, 1, event, key)
}

// OpenEventV2 decrypts a v2 event payload (aad2 binds the domain).
func OpenEventV2(room string, event Event, key []byte) (Payload, error) {
	return openEvent(room, ProtocolV2, event, key)
}

func openEvent(room string, protocol int, event Event, key []byte) (Payload, error) {
	ct, err := UnB64(event.CT)
	if err != nil {
		return Payload{}, err
	}
	aad := eventAAD(room, event.Seq, event.Author, event.Epoch, event.Scope)
	if protocol == ProtocolV2 {
		aad = eventAADV2(room, event.Seq, event.Author, event.Epoch, event.Scope, event.Domain)
	}
	plaintext, err := Open(key, ct, aad)
	if err != nil {
		return Payload{}, errors.New("relaysync: déchiffrement impossible")
	}
	var payload Payload
	if err := json.Unmarshal(plaintext, &payload); err != nil {
		return Payload{}, fmt.Errorf("relaysync: contenu illisible: %w", err)
	}
	if payload.V != 1 {
		return Payload{}, errors.New("relaysync: version de contenu inconnue")
	}
	return payload, nil
}

// SitesString renders a site list for claims: "*" or sorted comma-joined ids.
func SitesString(sites []string) string {
	clean := make([]string, 0, len(sites))
	for _, site := range sites {
		site = strings.ToUpper(strings.TrimSpace(site))
		if site == "*" || site == "ALL" {
			return "*"
		}
		if site != "" && !slices.Contains(clean, site) {
			clean = append(clean, site)
		}
	}
	if len(clean) == 0 {
		return "*"
	}
	slices.Sort(clean)
	return strings.Join(clean, ",")
}

// SitesCover reports whether a claim's sites include site ("" means SITE-01).
func SitesCover(sites, site string) bool {
	if sites == "*" {
		return true
	}
	site = strings.ToUpper(strings.TrimSpace(site))
	if site == "" {
		site = "SITE-01"
	}
	if site == "*" {
		return false
	}
	return slices.Contains(strings.Split(sites, ","), site)
}

// SitesSubset reports whether every site of inner is in outer.
func SitesSubset(inner, outer string) bool {
	if outer == "*" {
		return true
	}
	if inner == "*" {
		return false
	}
	for _, site := range strings.Split(inner, ",") {
		if !SitesCover(outer, site) {
			return false
		}
	}
	return true
}
