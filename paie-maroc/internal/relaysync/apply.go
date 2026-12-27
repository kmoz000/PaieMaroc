package relaysync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Target is the part of *store.Store the applier writes to.
type Target interface {
	SaveCompanySettings(ctx context.Context, settings store.CompanySettings) (store.CompanySettings, error)
	SiteByID(ctx context.Context, id string) (store.Site, error)
	SaveSite(ctx context.Context, site store.Site) (store.Site, error)
	GetEmployee(ctx context.Context, id string) (payroll.Employee, error)
	Upsert(ctx context.Context, employee payroll.Employee) error
	Delete(ctx context.Context, id string) error
	GetPeriod(ctx context.Context, period string) (store.Period, error)
	CreatePeriod(ctx context.Context, input store.CreatePeriodInput) (store.Period, error)
	SavePeriodEmployee(ctx context.Context, period string, employee payroll.Employee) error
	SaveNavetteBulk(ctx context.Context, siteID, month string, entries []store.NavetteEntry) (int, error)
}

// ExtendedTarget is the part of *store.Store used by the change kinds added
// after the first release (month close/reopen/delete, site delete, leaves,
// punches). A Target without it records those changes as not applicable.
type ExtendedTarget interface {
	DeleteSite(ctx context.Context, id string) error
	StagePeriodSnapshots(ctx context.Context, closeID, period string, snapshots map[string]string) error
	ApplyPeriodClose(ctx context.Context, closeID, period, closedAt string, count int, digest string) error
	ApplyPeriodReopen(ctx context.Context, period string) error
	ApplyPeriodDelete(ctx context.Context, period string) error
	LeaveBySyncID(ctx context.Context, syncID string) (store.LeaveSync, error)
	ApplyRemoteLeave(ctx context.Context, leave store.LeaveSync) error
	DeleteLeaveBySyncID(ctx context.Context, syncID string) error
	PunchesForSync(ctx context.Context, syncIDs []string) ([]store.PunchSync, error)
	ApplyRemotePunches(ctx context.Context, punches []store.PunchSync) error
	ApplyRemotePunchCorrection(ctx context.Context, punch store.PunchSync, change store.PunchChangeSync, author string) error
}

// IdentityTarget is the part of *store.Store that refuses an incoming
// employee whose matricule belongs to a different person here (recorded as a
// conflict, notifications centre). A Target without it upserts as before.
type IdentityTarget interface {
	ApplyRemoteEmployee(ctx context.Context, employee payroll.Employee, author string) error
	CheckRemoteIdentity(ctx context.Context, employee payroll.Employee, author string) error
}

// RosterTarget handles period_employee.remove.
type RosterTarget interface {
	RemoveEmployeeFromPeriod(ctx context.Context, period, employeeID string) (bool, error)
}

// DocumentModelTarget handles the company-wide document models: the
// letterhead (antête, app_settings key "letterhead") and the document
// templates set (app_settings key "doc_templates"). Both are one shared
// global set, last-writer-wins by the relay chain order (like settings.save).
// A Target without it records those changes as not applicable.
type DocumentModelTarget interface {
	SaveLetterhead(ctx context.Context, letterhead hrdocs.Letterhead) (hrdocs.Letterhead, error)
	// ApplyDocumentTemplate stores one template (nil: removes the custom
	// template, or the override of a built-in).
	ApplyDocumentTemplate(ctx context.Context, id string, template *hrdocs.Template) error
}

// TemplateStateTarget reads what a whole template set is merged against: the
// stored template and the versions of it known here (implemented by
// *store.Store).
type TemplateStateTarget interface {
	SyncedDocumentTemplate(ctx context.Context, id string) (hrdocs.Template, bool, error)
	TemplateVersions(ctx context.Context, id string) ([]string, error)
	NoteTemplateVersion(ctx context.Context, id, hash string) error
}

// DocTemplateData is the data of doc_template.save: one template by id (a
// custom one or the override of a built-in), or its removal.
type DocTemplateData struct {
	ID       string           `json:"id"`
	Template *hrdocs.Template `json:"template,omitempty"`
	Deleted  bool             `json:"deleted,omitempty"`
}

// SiteIdentityTarget handles site_identity.save. A Target without it records
// the change as not applicable.
type SiteIdentityTarget interface {
	SaveSiteIdentity(ctx context.Context, siteID string, identity store.SiteIdentity) (store.SiteIdentity, error)
}

// RemoteSiteIdentityTarget stores a relayed site identity without requiring
// the site record (implemented by *store.Store): site identities travel on
// the common domain, while a branch only holds the site records it covers.
type RemoteSiteIdentityTarget interface {
	ApplyRemoteSiteIdentity(ctx context.Context, siteID string, identity store.SiteIdentity) error
}

// CNSSSituation is the data of cnss_situation.save.
type CNSSSituation struct {
	Period string `json:"period"`
	CNSS   string `json:"cnss"`
	Code   string `json:"code"`
}

// CNSSSituationTarget stores the situations chosen for préétabli employees.
type CNSSSituationTarget interface {
	SaveCNSSSituation(ctx context.Context, period, number, code string) error
}

// SiteIdentityData is the data of site_identity.save: the whole identity of
// one site (an empty identity removes the override, as locally).
type SiteIdentityData struct {
	SiteID   string             `json:"siteId"`
	Identity store.SiteIdentity `json:"identity"`
}

// MatriculeTarget handles matricule_scheme.save and installation.code.
type MatriculeTarget interface {
	SaveSharedMatriculeScheme(ctx context.Context, scheme store.MatriculeScheme) error
	ApplyInstallationCodeClaim(ctx context.Context, kid, label, code string) error
}

// PeriodEmployeeRemove is the data of period_employee.remove.
type PeriodEmployeeRemove struct {
	Period     string `json:"period"`
	EmployeeID string `json:"employeeId"`
}

// InstallationCode is the data of installation.code (the author is the
// verified event author, not a field).
type InstallationCode struct {
	Code string `json:"code"`
}

var errNotMainSite = errors.New("seul le site principal (propriétaire du groupe) fixe la numérotation des matricules")

// applyNumberingAndRoster handles matricule_scheme.save, installation.code
// and period_employee.remove.
func (applier StoreApplier) applyNumberingAndRoster(ctx context.Context, author Member, change Change) error {
	switch change.Kind {
	case KindMatriculeScheme:
		target, ok := applier.Target.(MatriculeTarget)
		if !ok {
			return fmt.Errorf("type de modification non pris en charge: %s", change.Kind)
		}
		if author.Role != RoleOwner {
			return errNotMainSite
		}
		var scheme store.MatriculeScheme
		if err := json.Unmarshal(change.Data, &scheme); err != nil {
			return err
		}
		return target.SaveSharedMatriculeScheme(ctx, scheme)
	case KindInstallationCode:
		target, ok := applier.Target.(MatriculeTarget)
		if !ok {
			return fmt.Errorf("type de modification non pris en charge: %s", change.Kind)
		}
		var data InstallationCode
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		return target.ApplyInstallationCodeClaim(ctx, author.Kid, author.Label, data.Code)
	case KindPeriodEmployeeRemove:
		target, ok := applier.Target.(RosterTarget)
		if !ok {
			return fmt.Errorf("type de modification non pris en charge: %s", change.Kind)
		}
		var data PeriodEmployeeRemove
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		employee, err := applier.Target.GetEmployee(ctx, data.EmployeeID)
		if err != nil {
			return nil // unknown here: nothing to remove (idempotent)
		}
		if !SitesCover(author.Sites, normalizeSite(employee.SiteID)) {
			return fmt.Errorf("%w (%s)", errOutsideSites, employee.SiteID)
		}
		_, err = target.RemoveEmployeeFromPeriod(ctx, data.Period, data.EmployeeID)
		return err
	}
	return fmt.Errorf("type de modification inconnu: %s", change.Kind)
}

// SiteDelete is the data of site.delete.
type SiteDelete struct {
	ID string `json:"id"`
}

// PeriodRef is the data of period.reopen and period.delete.
type PeriodRef struct {
	Period string `json:"period"`
}

// PeriodSnapshots is the data of period.snapshots: part of the frozen pays of
// a month close, staged until the matching period.close.
type PeriodSnapshots struct {
	CloseID   string            `json:"closeId"`
	Period    string            `json:"period"`
	Snapshots map[string]string `json:"snapshots"`
}

// PeriodClose is the data of period.close: it closes the month with exactly
// the staged snapshots of CloseID (Count entries, SnapshotDigest = Digest).
type PeriodClose struct {
	CloseID  string `json:"closeId"`
	Period   string `json:"period"`
	ClosedAt string `json:"closedAt"`
	Count    int    `json:"count"`
	Digest   string `json:"digest"`
	// Sites is the v2 manifest (V2.4): per site, the count and digest of
	// its staged snapshots; Count and Digest are then unused.
	Sites map[string]store.SiteCloseDigest `json:"sites,omitempty"`
}

// PeriodCloseV2 is the v2 form of period.close: {closeId, period, closedAt, sites}.
type PeriodCloseV2 struct {
	CloseID  string                           `json:"closeId"`
	Period   string                           `json:"period"`
	ClosedAt string                           `json:"closedAt"`
	Sites    map[string]store.SiteCloseDigest `json:"sites"`
}

// SiteCloseTarget applies a v2 period.close for the sites this instance covers.
type SiteCloseTarget interface {
	ApplyPeriodCloseSites(ctx context.Context, closeID, period, closedAt string, sites map[string]store.SiteCloseDigest, covers func(site string) bool) error
}

// LeaveDelete is the data of leave.delete.
type LeaveDelete struct {
	SyncID string `json:"syncId"`
}

// PunchBatch is the data of punch.batch (new or re-linked punches).
type PunchBatch struct {
	Punches []store.PunchSync `json:"punches"`
}

// PunchCorrection is the data of punch.correct (manual entry or correction,
// with its audit record).
type PunchCorrection struct {
	Punch  store.PunchSync       `json:"punch"`
	Change store.PunchChangeSync `json:"change"`
}

// SiteData is the synced part of a site (endpoints and tokens stay local).
type SiteData struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Address       string `json:"address"`
	CNSSAffiliate string `json:"cnssAffiliate"`
	RIB           string `json:"rib"`
	Enabled       bool   `json:"enabled"`
	// Color is the site frame colour. Older clients neither send nor read it
	// (unknown JSON fields are ignored); empty or unknown keeps the local one.
	Color string `json:"color,omitempty"`
	// Logo is the picker logo (base64 PNG): nil (older clients, ordinary
	// saves of a site without one) keeps the local logo, "" removes it.
	Logo *string `json:"logo,omitempty"`
}

// EmployeeSaveData is the data of employee.save: the record plus, when the
// photo changed (or on a group seed), the photo. Older clients ignore the
// extra field; nil keeps the local photo, "" removes it.
type EmployeeSaveData struct {
	payroll.Employee
	Photo *string `json:"photo,omitempty"`
}

// PictureTarget stores the optional pictures carried by site.save and
// employee.save. A Target without it ignores them.
type PictureTarget interface {
	SetSiteLogo(ctx context.Context, siteID, logo string) (store.Site, error)
	SetEmployeePhoto(ctx context.Context, employeeID, photo string) error
}

// EmployeeDelete is the data of employee.delete.
type EmployeeDelete struct {
	ID string `json:"id"`
	// To: set when the employee moved to that site (not a user delete). A
	// poste that does not cover To drops the employee and all its local
	// data; the payslip guard of a user delete does not apply.
	To string `json:"to,omitempty"`
}

// EmployeeScopeTarget removes an employee that left this poste's sites
// (implemented by *store.Store).
type EmployeeScopeTarget interface {
	DropEmployeeOutOfScope(ctx context.Context, id, newSite string) error
}

// PeriodEmployee is the data of period_employee.save.
type PeriodEmployee struct {
	Period   string           `json:"period"`
	Employee payroll.Employee `json:"employee"`
}

// NavetteData is the data of navette.save.
type NavetteData struct {
	SiteID  string               `json:"siteId"`
	Month   string               `json:"month"`
	Entries []store.NavetteEntry `json:"entries"`
}

// NewChange builds a change with its JSON data.
func NewChange(kind, site string, data any) (Change, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return Change{}, err
	}
	return Change{Kind: kind, Site: normalizeSite(site), Data: raw}, nil
}

func normalizeSite(site string) string {
	site = strings.ToUpper(strings.TrimSpace(site))
	if site == "" {
		return "SITE-01"
	}
	return site
}

// StoreApplier applies verified changes to the local database. It derives
// sites from the data and the local records (never from the change header)
// and refuses changes outside the author's sites.
type StoreApplier struct {
	Target Target
	// Self returns this instance's member kid (user.command targets one kid).
	Self func() string
	// UserCommandApplied is called after a user.command for this instance was
	// applied or refused (the app republishes its directory with the ack).
	UserCommandApplied func()
	// Sites returns this instance's claim sites ("*" or a list); a v2
	// period.close is applied for those sites only. Nil: all sites.
	Sites func() string
	// Blobs reassembles chunked global-config changes (KindBlobChunk). Nil
	// means over-size config is not accepted (older behaviour).
	Blobs *BlobReassembler
	// SelfMember returns this instance's member claim (kid, role, kind): the
	// default writer of rows last saved locally, for the talent conflict
	// tie-break. Nil: Self() with an unknown rank.
	SelfMember func() Member
	// RemoteApplied is called after a change authored by another member was
	// applied here (the app refreshes its open screens, throttled). Nil: none.
	RemoteApplied func(change Change)
	// SessionClaimed is called for a sign-in on another poste (session.claim):
	// the app ends its own session of that username opened earlier and
	// revokes that account's remembered tokens. Nil: ignored.
	SessionClaimed func(ctx context.Context, claim SessionClaim, author Member) error
	// ArchiveClosing is called before a received closed month
	// (period.archive_close) replaces this poste's open month: the app takes
	// a snapshot of the local lines; done reports whether the month was
	// closed. An error leaves the month as it is. Nil: nothing.
	ArchiveClosing func(ctx context.Context, period string, sites map[string]store.SiteCloseDigest) (done func(applied bool), err error)
	// Journal records the decoded metadata (kind, entity id, summary — never
	// the data) of every remote change applied here. Nil: no change log.
	Journal ChangeJournal
}

// BlobReassembler buffers the slices of chunked global-config changes until the
// whole inner change has arrived. The chain applies one event at a time, but the
// map is guarded so a concurrent apply can never corrupt a partial.
type BlobReassembler struct {
	mu  sync.Mutex
	acc map[string]*blobAccum
}

type blobAccum struct {
	total  int
	filled int
	parts  []string
}

// NewBlobReassembler returns an empty reassembler.
func NewBlobReassembler() *BlobReassembler { return &BlobReassembler{acc: map[string]*blobAccum{}} }

// add stores one slice and, once all Total slices are present, returns the
// reassembled inner change; ok is false while slices are still missing.
func (b *BlobReassembler) add(c BlobChunk) (Change, bool, error) {
	if c.Total <= 0 || c.Seq < 0 || c.Seq >= c.Total {
		return Change{}, false, fmt.Errorf("blob.chunk %q invalide (seq %d/%d)", c.BlobID, c.Seq, c.Total)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	a := b.acc[c.BlobID]
	if a == nil {
		a = &blobAccum{total: c.Total, parts: make([]string, c.Total)}
		b.acc[c.BlobID] = a
	}
	if a.parts[c.Seq] == "" {
		a.filled++
	}
	a.parts[c.Seq] = c.Data
	if a.filled < a.total {
		return Change{}, false, nil
	}
	// Kept until drop: an apply interrupted by a transient failure replays
	// only the last slice's event, which must find the others still here.
	raw, err := UnB64(strings.Join(a.parts, ""))
	if err != nil {
		delete(b.acc, c.BlobID)
		return Change{}, false, err
	}
	return Change{Kind: c.Inner, Site: normalizeSite(c.Site), Data: raw}, true, nil
}

// drop forgets a reassembled blob once its inner change was applied (or
// refused for good).
func (b *BlobReassembler) drop(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.acc, id)
}

// BlobPartTarget keeps blob.chunk slices in the database until the blob is
// complete (implemented by *store.Store).
type BlobPartTarget interface {
	SaveRelayBlobPart(ctx context.Context, blobID string, seq, total int, data string) ([]string, error)
	DeleteRelayBlob(ctx context.Context, blobID string) error
}

// UserAdminTarget is the part of *store.Store used by user.* changes.
type UserAdminTarget interface {
	ApplyUserCommand(ctx context.Context, cmd store.UserCommand, authorKid, authorLabel string) (store.UserCommandResult, error)
	SaveRemoteUserDirectory(ctx context.Context, memberKid, label, sites, publishedAt string, users []store.DirectoryUser, acks []store.UserCommandAck) error
}

// UserDirectory is the data of user.directory: the publishing instance's
// accounts (never a password hash) and its latest command outcomes. The
// instance is the verified author of the event, not a field of the data.
type UserDirectory struct {
	PublishedAt string                 `json:"publishedAt"`
	Users       []store.DirectoryUser  `json:"users"`
	Acks        []store.UserCommandAck `json:"acks,omitempty"`
}

var errNotOwner = errors.New("seul l'administrateur du site principal (propriétaire du groupe) peut gérer les comptes des autres sites")

// applyUser handles user.directory and user.command.
func (applier StoreApplier) applyUser(ctx context.Context, author Member, change Change) error {
	target, ok := applier.Target.(UserAdminTarget)
	if !ok {
		return fmt.Errorf("type de modification non pris en charge: %s", change.Kind)
	}
	switch change.Kind {
	case KindUserDirectory:
		var data UserDirectory
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		return target.SaveRemoteUserDirectory(ctx, author.Kid, author.Label, author.Sites, data.PublishedAt, data.Users, data.Acks)
	case KindUserCommand:
		var cmd store.UserCommand
		if err := json.Unmarshal(change.Data, &cmd); err != nil {
			return err
		}
		if applier.Self == nil || cmd.TargetKid != applier.Self() {
			return nil // addressed to another instance
		}
		if author.Role != RoleOwner {
			// Audited as refused, so the issuer (if any) sees why.
			cmd.RefuseReason = errNotOwner.Error()
			_, err := target.ApplyUserCommand(ctx, cmd, author.Kid, author.Label)
			if err != nil {
				return err
			}
			applier.notifyUserCommand()
			return errNotOwner
		}
		if _, err := target.ApplyUserCommand(ctx, cmd, author.Kid, author.Label); err != nil {
			return err
		}
		applier.notifyUserCommand()
		return nil
	}
	return fmt.Errorf("type de modification inconnu: %s", change.Kind)
}

func (applier StoreApplier) notifyUserCommand() {
	if applier.UserCommandApplied != nil {
		applier.UserCommandApplied()
	}
}

var errOutsideSites = errors.New("site hors du périmètre de l'auteur")

// Apply implements Applier: ApplyStrict.
func (applier StoreApplier) Apply(ctx context.Context, author Member, change Change) error {
	return applier.ApplyStrict(ctx, author, change)
}

// QuarantineTarget lists the changes refused by the data model (implemented
// by *store.Store).
type QuarantineTarget interface {
	QuarantineChange(ctx context.Context, row store.QuarantinedChange) error
}

// TxTarget runs a unit of work in one database transaction (implemented by
// *store.Store).
type TxTarget interface {
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// outsideTx lists the kinds applied without the per-change transaction:
// their apply hooks take snapshots or act on this poste's session on other
// connections (a transaction left open meanwhile could block them).
var outsideTx = map[string]bool{KindPeriodArchive: true, KindPeriodArchiveClose: true, KindSessionClaim: true}

// ApplyStrict applies one change received from the group (or repaired):
//  1. it is decoded strictly with its kind's data model and checked with the
//     save rules (schema.go); a change that does not conform is quarantined
//     with its fault code (identifiers only) and the *Fault is returned:
//     nothing of it is written, and the caller moves on;
//  2. last writer wins (record and field clocks, rank then kid);
//  3. the writes of the change, its clocks and its change-log row are made
//     in one transaction: a failure leaves nothing of it behind.
//
// A change of a kind newer than this build is not passed here (the engine
// ignores it). The RemoteApplied hook runs after the commit.
func (applier StoreApplier) ApplyStrict(ctx context.Context, author Member, change Change) error {
	// One apply at a time (the engine and a repair round may both apply):
	// the clock read and the writes of two applies must not interleave.
	// A blob slice applies its inner change while holding it.
	// The quarantine row and the clean-up of a refused blob are written by
	// the outermost apply only, after its transaction ended: written inside
	// it (a blob slice applying its inner change), a rollback would lose
	// them while the cursor moves on.
	top := !strictApplyHeld(ctx)
	if top {
		strictApplyMu.Lock()
		defer strictApplyMu.Unlock()
		ctx = context.WithValue(ctx, strictApplyKey{}, true)
	}
	if fault := CheckChange(change); fault != nil {
		if top {
			applier.quarantine(ctx, author, fault)
			applier.dropRefusedBlob(ctx, change)
		}
		return fault
	}
	applied := false
	var refused error
	run := func(ctx context.Context) error {
		var err error
		applied, err = applier.applyChecked(ctx, author, change)
		if recordedRefusal(err) {
			// Refused, and the refusal recorded for the user (conflict,
			// audit row): the record is kept (committed), the change itself
			// wrote nothing.
			refused, applied = err, false
			return nil
		}
		return err
	}
	var err error
	if tx, ok := applier.Target.(TxTarget); ok && !outsideTx[change.Kind] {
		err = tx.InTx(ctx, run)
	} else {
		err = run(ctx)
	}
	if err == nil {
		err = refused
	}
	if errors.Is(err, store.ErrEmployeeDocumentPending) {
		// Received before what it needs here (its employee, its content):
		// nothing was written (no clock either), the anti-entropy repair
		// delivers it whole later. Neither an error nor a quarantine.
		log.Printf("relaysync: %s reporté : %v", change.Kind, err)
		return nil
	}
	if err != nil && refused == nil && !transientApplyError(ctx, err) {
		var fault *Fault
		if !errors.As(err, &fault) {
			// Refused by this poste's data: listed in quarantine with its
			// code (visible, counted) rather than a silent skip behind a
			// cursor that reads as caught up. Nothing of it was written.
			fault = &Fault{Code: FaultApplyRefused, Kind: change.Kind, Entity: EntityOf(change), Detail: err.Error(), Err: err}
		}
		if top {
			applier.quarantine(ctx, author, fault)
			applier.dropRefusedBlob(ctx, change)
		}
		return fault
	}
	if err != nil || !applied {
		return err
	}
	if applier.RemoteApplied != nil && !IsChunkKind(change.Kind) && change.Kind != KindUserDirectory &&
		change.Kind != KindSessionClaim && change.Kind != KindPeriodArchive &&
		(applier.Self == nil || author.Kid == "" || author.Kid != applier.Self()) {
		applier.RemoteApplied(change)
	}
	return nil
}

// recordedRefusal: a refusal whose apply path wrote, on purpose, the trace
// the user needs (sync conflict, refused-command audit) before failing.
func recordedRefusal(err error) bool {
	return errors.Is(err, store.ErrIdentityConflict) || errors.Is(err, store.ErrInstallationCodeTaken) || errors.Is(err, errNotOwner)
}

var strictApplyMu sync.Mutex

type strictApplyKey struct{}

func strictApplyHeld(ctx context.Context) bool {
	held, _ := ctx.Value(strictApplyKey{}).(bool)
	return held
}

// quarantine lists a refused change (outside any transaction: see
// ApplyStrict). A failed insert is logged, never silent.
func (applier StoreApplier) quarantine(ctx context.Context, author Member, fault *Fault) {
	target, ok := applier.Target.(QuarantineTarget)
	if !ok {
		return
	}
	meta, _ := ctx.Value(eventMetaKey{}).(eventMeta)
	if err := target.QuarantineChange(ctx, store.QuarantinedChange{EventSeq: meta.seq, FaultCode: fault.Code, Kind: fault.Kind,
		EntityID: fault.Entity, Field: fault.Field, AuthorKid: author.Kid, Detail: fault.Detail}); err != nil {
		log.Printf("relaysync: événement %d refusé (%s %s) NON mis en quarantaine : %v", meta.seq, fault.Code, fault.Kind, err)
	}
}

// dropRefusedBlob removes the slices kept of a refused chunked change (its
// earlier slices are useless: the change will never apply).
func (applier StoreApplier) dropRefusedBlob(ctx context.Context, change Change) {
	if !IsChunkKind(change.Kind) {
		return
	}
	var chunk BlobChunk
	if json.Unmarshal(change.Data, &chunk) != nil || chunk.BlobID == "" {
		return
	}
	if parts, ok := applier.Target.(BlobPartTarget); ok {
		if err := parts.DeleteRelayBlob(ctx, chunk.BlobID); err != nil {
			log.Printf("relaysync: tranches du bloc refusé %s non supprimées : %v", chunk.BlobID, err)
		}
	}
	if applier.Blobs != nil {
		applier.Blobs.drop(chunk.BlobID)
	}
}

// applyChecked applies a conforming change (last writer wins); false when
// an newer write is already here.
func (applier StoreApplier) applyChecked(ctx context.Context, author Member, change Change) (bool, error) {
	// Written before a renumber of its site: its matricules are the old ones.
	change, err := applier.remapRenumbered(ctx, change)
	if err != nil {
		return false, err
	}
	ctx = renumberGenerationContext(ctx, change)
	change, commit, newer, err := applier.lww(ctx, author, change)
	if err != nil {
		return false, err
	}
	if !newer {
		return false, nil // older than the record's last write here (last writer wins)
	}
	if err := applier.apply(ctx, author, change); err != nil {
		return false, err
	}
	if commit != nil {
		if err := commit(ctx); err != nil {
			return false, err
		}
	}
	applier.recordApplied(ctx, author, change)
	return true, nil
}

func (applier StoreApplier) apply(ctx context.Context, author Member, change Change) error {
	target := applier.Target
	covers := func(site string) error {
		if !SitesCover(author.Sites, normalizeSite(site)) {
			return fmt.Errorf("%w (%s)", errOutsideSites, site)
		}
		return nil
	}
	// existing checks that an already known employee belongs to the author's sites.
	existing := func(id string) error {
		if employee, err := target.GetEmployee(ctx, id); err == nil {
			return covers(employee.SiteID)
		}
		return nil
	}
	switch change.Kind {
	case KindSessionClaim:
		return applier.applySessionClaim(ctx, author, change)
	case KindEmployeeRenumber:
		return applier.applyRenumber(ctx, author, change)
	case KindPeriodArchive, KindPeriodArchiveClose:
		return applier.applyArchive(ctx, author, change)
	case KindCNSSSituationSave:
		situations, ok := target.(CNSSSituationTarget)
		if !ok {
			return fmt.Errorf("type de modification non pris en charge: %s", change.Kind)
		}
		var data CNSSSituation
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		if err := covers(change.Site); err != nil {
			return err
		}
		return situations.SaveCNSSSituation(ctx, data.Period, data.CNSS, data.Code)
	}
	switch change.Kind {
	case KindSettingsSave:
		if author.Sites != "*" {
			return errOutsideSites
		}
		var settings store.CompanySettings
		if err := json.Unmarshal(change.Data, &settings); err != nil {
			return err
		}
		_, err := target.SaveCompanySettings(ctx, settings)
		return err
	case KindBlobChunk, KindSiteBlobChunk:
		// A slice of an over-size global-config change; apply the inner change
		// once every slice has arrived (write authorisation was checked on emit).
		// A site slice (blob.site_chunk) stays on its own site: its inner change
		// is on the same site, which the author must cover.
		if _, persisted := target.(BlobPartTarget); !persisted && applier.Blobs == nil {
			return fmt.Errorf("type de modification non pris en charge: %s", change.Kind)
		}
		var chunk BlobChunk
		if err := json.Unmarshal(change.Data, &chunk); err != nil {
			return err
		}
		if change.Kind == KindSiteBlobChunk {
			if normalizeSite(chunk.Site) != normalizeSite(change.Site) {
				return fmt.Errorf("blob.site_chunk %q : site %s différent de %s", chunk.BlobID, chunk.Site, change.Site)
			}
			if err := covers(change.Site); err != nil {
				return err
			}
		}
		if parts, persisted := target.(BlobPartTarget); persisted {
			// Slices kept in the database: a restart between two slices
			// (their events are passed) loses nothing.
			if chunk.Total <= 0 || chunk.Seq < 0 || chunk.Seq >= chunk.Total {
				return fmt.Errorf("blob.chunk %q invalide (seq %d/%d)", chunk.BlobID, chunk.Seq, chunk.Total)
			}
			all, err := parts.SaveRelayBlobPart(ctx, chunk.BlobID, chunk.Seq, chunk.Total, chunk.Data)
			if err != nil || all == nil {
				return err
			}
			raw, err := UnB64(strings.Join(all, ""))
			if err != nil {
				_ = parts.DeleteRelayBlob(ctx, chunk.BlobID)
				return err
			}
			inner := Change{Kind: chunk.Inner, Site: normalizeSite(chunk.Site), Data: raw}
			inner.At, inner.Fields = change.At, change.Fields
			inner.SV, inner.Ext, inner.RG = change.SV, change.Ext, change.RG
			err = applier.Apply(ctx, author, inner)
			if !transientApplyError(ctx, err) {
				if dropErr := parts.DeleteRelayBlob(ctx, chunk.BlobID); dropErr != nil && err == nil {
					err = dropErr
				}
			}
			return err
		}
		inner, ok, err := applier.Blobs.add(chunk)
		if err != nil || !ok {
			return err
		}
		inner.At, inner.Fields = change.At, change.Fields // the slices share the time and fields of the whole
		inner.SV, inner.Ext, inner.RG = change.SV, change.Ext, change.RG
		err = applier.Apply(ctx, author, inner)
		if !transientApplyError(ctx, err) {
			applier.Blobs.drop(chunk.BlobID)
		}
		return err
	case KindLetterheadSave, KindDocTemplatesSave, KindDocTemplateSave:
		// Company-wide document models: one shared global set any owner/admin may
		// set (site-scoped admins included), whole set overwritten, last applied
		// on the chain wins. Write authorisation is enforced on emit (CheckWrite).
		docTarget, ok := target.(DocumentModelTarget)
		if !ok {
			return fmt.Errorf("type de modification non pris en charge: %s", change.Kind)
		}
		if change.Kind == KindLetterheadSave {
			var letterhead hrdocs.Letterhead
			if err := json.Unmarshal(change.Data, &letterhead); err != nil {
				return err
			}
			_, err := docTarget.SaveLetterhead(ctx, letterhead)
			return err
		}
		if change.Kind == KindDocTemplateSave {
			var data DocTemplateData
			if err := json.Unmarshal(change.Data, &data); err != nil {
				return err
			}
			if data.Deleted {
				return docTarget.ApplyDocumentTemplate(ctx, data.ID, nil)
			}
			return docTarget.ApplyDocumentTemplate(ctx, data.ID, data.Template)
		}
		// A 0.5.x whole set: merged template by template (the ones kept by
		// last writer wins); a template absent from it is not removed.
		var templates []hrdocs.Template
		if err := json.Unmarshal(change.Data, &templates); err != nil {
			return err
		}
		for i := range templates {
			if err := docTarget.ApplyDocumentTemplate(ctx, templates[i].ID, &templates[i]); err != nil {
				return err
			}
		}
		return nil
	case KindSiteIdentitySave:
		identityTarget, ok := target.(SiteIdentityTarget)
		if !ok {
			return fmt.Errorf("type de modification non pris en charge: %s", change.Kind)
		}
		var data SiteIdentityData
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		// Also checked here: a chunked change is reassembled past the engine's
		// per-change site check.
		if err := covers(data.SiteID); err != nil {
			return err
		}
		if remote, ok := target.(RemoteSiteIdentityTarget); ok {
			return remote.ApplyRemoteSiteIdentity(ctx, data.SiteID, data.Identity)
		}
		_, err := identityTarget.SaveSiteIdentity(ctx, data.SiteID, data.Identity)
		return err
	case KindSiteSave:
		var data SiteData
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		if err := covers(data.ID); err != nil {
			return err
		}
		site, err := target.SiteByID(ctx, data.ID)
		if err != nil {
			site = store.Site{ID: data.ID}
		}
		site.Name, site.Address, site.CNSSAffiliate, site.RIB, site.Enabled = data.Name, data.Address, data.CNSSAffiliate, data.RIB, data.Enabled
		site.SyncToken = "" // keep the stored token
		if store.ValidSiteColor(data.Color) {
			site.Color = data.Color
		}
		if _, err = target.SaveSite(ctx, site); err != nil {
			return err
		}
		if pictures, ok := target.(PictureTarget); ok && data.Logo != nil {
			_, err = pictures.SetSiteLogo(ctx, data.ID, *data.Logo)
		}
		return err
	case KindEmployeeSave:
		var employee payroll.Employee
		if err := json.Unmarshal(change.Data, &employee); err != nil {
			return err
		}
		if err := covers(employee.SiteID); err != nil {
			return err
		}
		if err := existing(employee.ID); err != nil {
			return err
		}
		if mine := applier.mySites(); mine != "" && !SitesCover(mine, normalizeSite(employee.SiteID)) {
			// Now on a site this poste does not hold (moved elsewhere): it
			// keeps no copy, so nothing stale is left to edit here.
			if _, err := target.GetEmployee(ctx, employee.ID); err != nil {
				return nil // not held here
			}
			if scope, ok := target.(EmployeeScopeTarget); ok {
				return scope.DropEmployeeOutOfScope(ctx, employee.ID, employee.SiteID)
			}
			return nil
		}
		var picture struct {
			Photo *string `json:"photo"`
		}
		_ = json.Unmarshal(change.Data, &picture)
		var err error
		if identity, ok := target.(IdentityTarget); ok {
			err = identity.ApplyRemoteEmployee(ctx, employee, author.Label)
		} else {
			err = target.Upsert(ctx, employee)
		}
		if err != nil {
			return err
		}
		if pictures, ok := target.(PictureTarget); ok && picture.Photo != nil {
			if _, getErr := target.GetEmployee(ctx, employee.ID); getErr == nil {
				return pictures.SetEmployeePhoto(ctx, employee.ID, *picture.Photo)
			}
		}
		return nil
	case KindEmployeeDelete:
		var data EmployeeDelete
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		if strings.TrimSpace(data.To) != "" && !SitesCover(author.Sites, normalizeSite(data.To)) {
			// A move signed by an author who may not place an employee on
			// that site: refused (quarantined) on every poste, nothing removed.
			return fmt.Errorf("%w (déplacement vers %s)", errOutsideSites, normalizeSite(data.To))
		}
		employee, err := target.GetEmployee(ctx, data.ID)
		if err != nil {
			return nil // already gone: idempotent
		}
		if err := covers(employee.SiteID); err != nil {
			return err
		}
		// Sent on the old site's domain when an employee moves to another
		// site: only a copy still on that site (a branch's stale copy) goes;
		// an instance that already has the employee on the new site keeps it.
		if change.Site != "" && normalizeSite(employee.SiteID) != normalizeSite(change.Site) {
			return nil
		}
		if to := normalizeSite(data.To); strings.TrimSpace(data.To) != "" && to != normalizeSite(employee.SiteID) {
			if mine := applier.mySites(); mine == "" || SitesCover(mine, to) {
				return nil // the employee.save on the new site moves it here
			}
			scope, ok := target.(EmployeeScopeTarget)
			if !ok {
				return fmt.Errorf("type de modification non pris en charge: %s (changement de site)", change.Kind)
			}
			return scope.DropEmployeeOutOfScope(ctx, data.ID, to)
		}
		return target.Delete(ctx, data.ID)
	case KindPeriodCreate:
		if author.Sites != "*" {
			return errOutsideSites
		}
		var input store.CreatePeriodInput
		if err := json.Unmarshal(change.Data, &input); err != nil {
			return err
		}
		if _, err := target.GetPeriod(ctx, input.Period); err == nil {
			return nil // idempotent
		}
		_, err := target.CreatePeriod(ctx, input)
		return err
	case KindPeriodEmployeeSave:
		var data PeriodEmployee
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		if err := covers(data.Employee.SiteID); err != nil {
			return err
		}
		if err := existing(data.Employee.ID); err != nil {
			return err
		}
		if !applier.mayHold(data.Employee.SiteID) {
			return nil // no current data of an employee this poste does not cover
		}
		if identity, ok := target.(IdentityTarget); ok {
			if err := identity.CheckRemoteIdentity(ctx, data.Employee, author.Label); err != nil {
				return err
			}
		}
		// The CNSS days as sent (resolved by the sender).
		return target.SavePeriodEmployee(store.WithLineAsSent(ctx), data.Period, data.Employee)
	case KindNavetteSave:
		var data NavetteData
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		if author.Sites != "*" {
			if err := covers(data.SiteID); err != nil {
				return err
			}
			for _, entry := range data.Entries {
				if err := existing(entry.EmployeeID); err != nil {
					return err
				}
			}
		}
		_, err := target.SaveNavetteBulk(ctx, data.SiteID, data.Month, data.Entries)
		return err
	}
	if isTalentKind(change.Kind) {
		return applier.applyTalent(ctx, author, change)
	}
	if change.Kind == KindReminderMarkSave {
		return applier.applyReminderMark(ctx, author, change)
	}
	if change.Kind == KindEmployeeDocumentSave {
		return applier.applyEmployeeDocument(ctx, author, change)
	}
	if change.Kind == KindDeviceAuthorize {
		return applier.applyDeviceGrant(ctx, author, change)
	}
	if change.Kind == KindUserDirectory || change.Kind == KindUserCommand {
		return applier.applyUser(ctx, author, change)
	}
	if change.Kind == KindMatriculeScheme || change.Kind == KindInstallationCode || change.Kind == KindPeriodEmployeeRemove {
		return applier.applyNumberingAndRoster(ctx, author, change)
	}
	if ScopeOf(change.Kind) != "" {
		extended, ok := target.(ExtendedTarget)
		if !ok {
			return fmt.Errorf("type de modification non pris en charge: %s", change.Kind)
		}
		return applyExtended(ctx, applier, extended, target, author, change, applier.Sites)
	}
	return fmt.Errorf("type de modification inconnu: %s", change.Kind)
}

func applyExtended(ctx context.Context, applier StoreApplier, target ExtendedTarget, base Target, author Member, change Change, self func() string) error {
	covers := func(site string) error {
		if !SitesCover(author.Sites, normalizeSite(site)) {
			return fmt.Errorf("%w (%s)", errOutsideSites, site)
		}
		return nil
	}
	// employeeSite checks a (known) employee against the author's sites; an
	// unknown employee is accepted only from an all-sites author.
	employeeSite := func(id string) error {
		if strings.TrimSpace(id) == "" {
			if author.Sites != "*" {
				return errOutsideSites
			}
			return nil
		}
		employee, err := base.GetEmployee(ctx, id)
		if err != nil {
			if author.Sites != "*" {
				return fmt.Errorf("%w (salarié %s inconnu)", errOutsideSites, id)
			}
			return nil
		}
		return covers(employee.SiteID)
	}
	allSites := func() error {
		if author.Sites != "*" {
			return errOutsideSites
		}
		return nil
	}
	switch change.Kind {
	case KindSiteDelete:
		var data SiteDelete
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		if err := covers(data.ID); err != nil {
			return err
		}
		return target.DeleteSite(ctx, data.ID)
	case KindPeriodSnapshots:
		if err := allSites(); err != nil {
			return err
		}
		var data PeriodSnapshots
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		return target.StagePeriodSnapshots(ctx, data.CloseID, data.Period, data.Snapshots)
	case KindPeriodClose:
		if err := allSites(); err != nil {
			return err
		}
		var data PeriodClose
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		if data.Sites != nil {
			siteTarget, ok := target.(SiteCloseTarget)
			if !ok {
				return fmt.Errorf("type de modification non pris en charge: %s (v2)", change.Kind)
			}
			mine := "*"
			if self != nil {
				mine = self()
			}
			return siteTarget.ApplyPeriodCloseSites(ctx, data.CloseID, data.Period, data.ClosedAt, data.Sites,
				func(site string) bool { return SitesCover(mine, site) })
		}
		return target.ApplyPeriodClose(ctx, data.CloseID, data.Period, data.ClosedAt, data.Count, data.Digest)
	case KindPeriodReopen, KindPeriodDelete:
		if err := allSites(); err != nil {
			return err
		}
		var data PeriodRef
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		if change.Kind == KindPeriodReopen {
			return target.ApplyPeriodReopen(ctx, data.Period)
		}
		return target.ApplyPeriodDelete(ctx, data.Period)
	case KindLeaveSave:
		var data store.LeaveSync
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		if err := employeeSite(data.EmployeeID); err != nil {
			return err
		}
		if existing, err := target.LeaveBySyncID(ctx, data.SyncID); err == nil {
			if err := employeeSite(existing.EmployeeID); err != nil {
				return err
			}
		}
		return target.ApplyRemoteLeave(ctx, data)
	case KindLeaveDelete:
		var data LeaveDelete
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		existing, err := target.LeaveBySyncID(ctx, data.SyncID)
		if err != nil {
			return nil // already gone: idempotent
		}
		if err := employeeSite(existing.EmployeeID); err != nil {
			return err
		}
		return target.DeleteLeaveBySyncID(ctx, data.SyncID)
	case KindPunchBatch, KindPunchCorrect:
		var punches []store.PunchSync
		var correction PunchCorrection
		if change.Kind == KindPunchBatch {
			var data PunchBatch
			if err := json.Unmarshal(change.Data, &data); err != nil {
				return err
			}
			punches = data.Punches
		} else {
			if err := json.Unmarshal(change.Data, &correction); err != nil {
				return err
			}
			punches = []store.PunchSync{correction.Punch}
		}
		if author.Sites != "*" {
			ids := make([]string, 0, len(punches))
			for _, punch := range punches {
				if err := employeeSite(punch.EmployeeID); err != nil {
					return err
				}
				ids = append(ids, punch.SyncID)
			}
			// A punch already known here must belong to the author's sites too.
			existing, err := target.PunchesForSync(ctx, ids)
			if err != nil {
				return err
			}
			for _, punch := range existing {
				if err := employeeSite(punch.EmployeeID); err != nil {
					return err
				}
			}
		}
		if change.Kind == KindPunchBatch {
			return target.ApplyRemotePunches(ctx, punches)
		}
		return target.ApplyRemotePunchCorrection(ctx, correction.Punch, correction.Change, author.Label)
	}
	return fmt.Errorf("type de modification inconnu: %s", change.Kind)
}

// mySites is this poste's sites in the group, "" when unknown (no hook, or
// not settled yet): then nothing is removed for being out of scope.
func (applier StoreApplier) mySites() string {
	if applier.Sites == nil {
		return ""
	}
	return strings.TrimSpace(applier.Sites())
}

// mayHold: this poste covers site (true while its sites are unknown).
func (applier StoreApplier) mayHold(site string) bool {
	mine := applier.mySites()
	return mine == "" || SitesCover(mine, normalizeSite(site))
}
