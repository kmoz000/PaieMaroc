package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/brand"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/talents"
)

// DefaultRelayURL is the hosted relay (relay/ in this repository).
const DefaultRelayURL = "https://paie-relay.radex.ma"

// RelayContactEmail is where companies ask for their own relay deployment.
const RelayContactEmail = "karim@radex.ma"

// relayRuntime holds the sync engine of this instance (nil engine: not configured).
type relayRuntime struct {
	mu      sync.Mutex
	engine  *relaysync.Engine
	dataDir string
	ctx     context.Context
	e2e     relayE2E        // « Mode test e2e » (memory only) and coordinator waiters
	join    *relayJoinState // joining with local data (app_relay_join.go)
	// legacyTemplates: the pending whole-set copy of the templates sent for
	// 0.5.32 postes (app_hrdocs.go, relayEmitLegacyTemplates).
	legacyTemplates *time.Timer
}

type RelayCreateInput struct {
	RelayURL      string `json:"relayUrl"`
	GroupLabel    string `json:"groupLabel"`
	InstanceLabel string `json:"instanceLabel"`
}

type RelayJoinInput struct {
	Token         string `json:"token"`
	InstanceLabel string `json:"instanceLabel"`
	// Mode is required when this poste already holds data: "migrate" (its
	// data becomes its site in the group) or "replace" (the group's data
	// replaces it). See app_relay_join.go.
	Mode string `json:"mode"`
	// TargetSiteID / TargetSiteName: the group site the local data becomes
	// (migrate; optional, a free SITE-NN otherwise).
	TargetSiteID   string `json:"targetSiteId"`
	TargetSiteName string `json:"targetSiteName"`
	// device: join by device ID (app_relay_device.go), not by token.
	device *deviceJoin
}

type RelayInviteInput struct {
	// Kind (protocol 2 groups): "clone" (default; another device of an
	// existing site set) or "branch" (a standalone branch site; owner only,
	// explicit sites other than SITE-01). Ignored in protocol 1 groups.
	Kind     string   `json:"kind"`
	Role     string   `json:"role"`
	Sites    []string `json:"sites"`
	MaxUses  int      `json:"maxUses"`
	TTLHours int      `json:"ttlHours"`
}

type RelayInvite struct {
	Token     string `json:"token"`
	Kind      string `json:"kind"`
	Role      string `json:"role"`
	Sites     string `json:"sites"`
	MaxUses   int64  `json:"maxUses"`
	ExpiresAt int64  `json:"expiresAt"`
}

type RelayMemberView struct {
	Kid        string `json:"kid"`
	Label      string `json:"label"`
	Role       string `json:"role"`
	Sites      string `json:"sites"`
	Status     string `json:"status"`
	Kind       string `json:"kind"` // main, clone, branch (protocol 2)
	JoinedAt   int64  `json:"joinedAt"`
	LastSeenAt int64  `json:"lastSeenAt"`
	IsSelf     bool   `json:"isSelf"`
	// Verified: the safety number was compared and marked here (V3.2).
	Verified bool `json:"verified"`
	// NewDevice: the label reappears under a new key (« Nouvel appareil »).
	NewDevice bool `json:"newDevice"`
}

// RelayStatusView is the Synchronisation tab state.
type RelayStatusView struct {
	relaysync.Status
	DefaultRelayURL string `json:"defaultRelayUrl"`
	ContactEmail    string `json:"contactEmail"`
	// « Mode test e2e » (V3.3, this instance only): expiry in ms, coordinator kids.
	TestMode          bool     `json:"testMode"`
	TestModeExpiresAt int64    `json:"testModeExpiresAt"`
	TestCoordinators  []string `json:"testCoordinators"`
	// Key alerts (V3.2): « Nouvel appareil pour <label> », verified mark lost.
	KeyAlerts []RelayKeyAlert `json:"keyAlerts"`
	// Join: progress of a join with local data (nil: none).
	Join *RelayJoinView `json:"join"`
}

// RelayKeyAlert is one key alert (kind: new_device or verification_lost).
type RelayKeyAlert struct {
	Kind   string `json:"kind"`
	Kid    string `json:"kid"`
	Label  string `json:"label"`
	OldKid string `json:"oldKid,omitempty"`
}

// startRelay loads the relay identity, if any, and starts syncing.
func (app *App) startRelay(ctx context.Context, dataDir string) {
	app.relay = &relayRuntime{dataDir: dataDir, ctx: ctx}
	app.loadJoinPlan()
	app.startRelayBackupSchedule(ctx)
	app.startUserDirectoryPublisher(ctx)
	engine, err := relaysync.NewEngine(app.relayOptions())
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("relais de synchronisation: %v", err)
		} else if app.currentJoinView() != nil {
			// A plan whose join never completed (crash before the identity).
			log.Printf("relais: plan d'adhésion sans identité abandonné")
			app.dropJoinPlan()
		}
		if errors.Is(err, os.ErrNotExist) {
			app.resumeDevicePoll() // a join by device ID asked before a restart
		}
		return
	}
	app.relay.engine = engine
	if engine.Status(ctx).Enabled {
		engine.Start(ctx)
		if state := engine.Status(ctx).State; state != "pending" && state != "revoked" {
			join := app.joinState()
			join.mu.Lock()
			join.activated = true // published just below
			join.mu.Unlock()
		}
		// Accounts of this instance for the main administrator (user_admin).
		go app.relayPublishUserDirectory()
		// Installation code claim (idempotent; app_numbering.go).
		go app.relayPublishInstallationCode()
	}
}

func (app *App) stopRelay() {
	if app.relay == nil {
		return
	}
	app.flushLegacyTemplates()
	app.relay.mu.Lock()
	engine := app.relay.engine
	app.relay.mu.Unlock()
	if engine != nil {
		engine.Stop()
	}
}

// pauseRelay stops the sync loop (during a database restore) and returns the
// function restarting it.
func (app *App) pauseRelay() func() {
	engine := app.relayEngine()
	if engine == nil {
		return func() {}
	}
	running := engine.Status(app.ctx).Enabled
	engine.Stop()
	return func() {
		if running {
			engine.Start(app.relay.ctx)
		}
	}
}

func (app *App) relayOptions() relaysync.Options {
	return relaysync.Options{
		ConfigPath:       relaysync.ConfigPath(app.relay.dataDir),
		DeviceAuthorized: app.deviceAuthorized,
		// Every live session starts with a hello (app_hourly_gate.go).
		SessionStarted: app.onRelaySession,
		State:          relaysync.StoreState{Store: app.store},
		Applier: relaysync.StoreApplier{
			Target: app.store,
			// The hooks below run inside the apply transaction: no database
			// read (Snapshot, not Status: the store has one connection).
			Self: func() string {
				if engine := app.relayEngine(); engine != nil {
					return engine.Snapshot().Kid
				}
				return ""
			},
			// Publish the outcome outside the apply loop (Enqueue kicks the engine).
			UserCommandApplied: func() { go app.relayPublishUserDirectory() },
			Sites: func() string {
				if engine := app.relayEngine(); engine != nil {
					return engine.Snapshot().Sites
				}
				return "*"
			},
			Blobs: relaysync.NewBlobReassembler(),
			SelfMember: func() relaysync.Member {
				if engine := app.relayEngine(); engine != nil {
					status := engine.Snapshot()
					return relaysync.Member{Kid: status.Kid, Label: status.Label, Role: status.Role, Kind: status.Kind}
				}
				return relaysync.Member{}
			},
			Journal: app.store,
			// Open screens follow the other postes' changes (throttled).
			RemoteApplied: func(change relaysync.Change) {
				app.markClosedFromChain(change)
				relayLive.changed()
				if change.Kind == relaysync.KindDeviceAuthorize {
					// A device joined or left the group: the hourly-pay gate rereads the postes.
					go app.readMembersOnEvent("appareil du groupe")
				}
			},
			// One session per user across the group (app_session_group.go).
			SessionClaimed: app.relaySessionClaimed,
			// A closed month replacing an open one here: snapshot, then notice.
			ArchiveClosing: app.relayArchiveClosing,
		},
		Logf:           log.Printf,
		SignalHandlers: app.relaySignalHandlers(),
		// Joining with local data: migrate or replace around the first catch-up.
		Join: relayJoinHook{app: app},
		// Every local emission (whatever the path) lands in the change log.
		Enqueued: app.relayJournal,
	}
}

func (app *App) relayEngine() *relaysync.Engine {
	if app.relay == nil {
		return nil
	}
	app.relay.mu.Lock()
	defer app.relay.mu.Unlock()
	return app.relay.engine
}

func (app *App) relayStatus() RelayStatusView {
	view := RelayStatusView{DefaultRelayURL: DefaultRelayURL, ContactEmail: RelayContactEmail}
	view.TestCoordinators, view.KeyAlerts = []string{}, []RelayKeyAlert{}
	view.Join = app.currentJoinView()
	if engine := app.relayEngine(); engine != nil {
		view.Status = engine.Status(app.ctx)
		for _, alert := range view.Status.KeyAlerts {
			view.KeyAlerts = append(view.KeyAlerts, RelayKeyAlert{Kind: alert.Kind, Kid: alert.Kid, Label: alert.Label, OldKid: alert.OldKid})
		}
		if on, until, coordinators, _ := app.relayE2E().testMode(time.Now()); on {
			view.TestMode, view.TestModeExpiresAt, view.TestCoordinators = true, until.UnixMilli(), coordinators
		}
	} else {
		view.State = "off"
		view.Limits.MaxUsersPerInstallation = relaysync.DefaultMaxUsersPerInstallation
	}
	return view
}

// maxLocalUsers is the maximum number of active local accounts: the group's
// max_users_per_installation, 10 without a group.
func (app *App) maxLocalUsers() int {
	if app.relay != nil {
		if engine := app.relayEngine(); engine != nil {
			// Limits only: called inside a store transaction (no database query here).
			if limit := engine.Limits().MaxUsersPerInstallation; limit > 0 {
				return limit
			}
		}
	}
	return relaysync.DefaultMaxUsersPerInstallation
}

func (app *App) requireRelayReady() error {
	if app.store == nil || app.relay == nil {
		return errors.New("base de données indisponible")
	}
	return nil
}

// RelayStatus reports the synchronisation state (administrators only).
func (app *App) RelayStatus() (RelayStatusView, error) {
	if _, err := app.requireAdmin(); err != nil {
		return RelayStatusView{}, err
	}
	return app.relayStatus(), nil
}

func checkRelayURL(raw string) (string, error) {
	relayURL := strings.TrimRight(strings.TrimSpace(raw), "/")
	if relayURL == "" {
		relayURL = DefaultRelayURL
	}
	// Same rule as the LAN sync: payroll metadata never travels in clear
	// over the internet (http only for localhost / private networks).
	if err := checkSyncTransport(relayURL, false); err != nil {
		return "", err
	}
	return relayURL, nil
}

func checkRelayLabel(label, fallback string) (string, error) {
	label = strings.TrimSpace(label)
	if label == "" {
		label = fallback
	}
	if len([]rune(label)) > 80 || strings.ContainsAny(label, "\x00\r\n\t") {
		return "", errors.New("libellé invalide (80 caractères au plus)")
	}
	return label, nil
}

func (app *App) refuseIfConfigured() error {
	if engine := app.relayEngine(); engine != nil {
		return errors.New("cette instance appartient déjà à un groupe de synchronisation")
	}
	return nil
}

// RelayCreateGroup makes this instance the owner of a new sync group and
// queues a full snapshot of the synchronised data.
func (app *App) RelayCreateGroup(input RelayCreateInput) (RelayStatusView, error) {
	if _, err := app.requireAdmin(); err != nil {
		return RelayStatusView{}, err
	}
	if err := app.requireRelayReady(); err != nil {
		return RelayStatusView{}, err
	}
	if err := app.refuseIfConfigured(); err != nil {
		return RelayStatusView{}, err
	}
	relayURL, err := checkRelayURL(input.RelayURL)
	if err != nil {
		return RelayStatusView{}, err
	}
	groupLabel, err := checkRelayLabel(input.GroupLabel, brand.DisplayName)
	if err != nil {
		return RelayStatusView{}, err
	}
	instanceLabel, err := checkRelayLabel(input.InstanceLabel, "Siège")
	if err != nil {
		return RelayStatusView{}, err
	}
	ctx, cancel := context.WithTimeout(app.ctx, 30*time.Second)
	defer cancel()
	engine, err := relaysync.CreateGroup(ctx, app.relayOptions(), relayURL, groupLabel, instanceLabel)
	if err != nil {
		return RelayStatusView{}, err
	}
	app.relay.mu.Lock()
	app.relay.engine = engine
	app.relay.mu.Unlock()
	if err := app.relaySeed(app.ctx, engine); err != nil {
		log.Printf("relais: instantané initial: %v", err)
	}
	engine.Start(app.relay.ctx)
	return app.relayStatus(), nil
}

// RelayJoin joins an existing group with a token issued by one of its
// administrators. A poste that already holds data must choose mode "migrate"
// (its data becomes its site in the group) or "replace" (the group's data
// replaces it); a verified snapshot is taken first (app_relay_join.go).
func (app *App) RelayJoin(input RelayJoinInput) (RelayStatusView, error) {
	return app.relayJoin(input)
}

// RelayIssueJoinToken creates a join token for a twin instance. The token is
// returned once and never stored locally.
func (app *App) RelayIssueJoinToken(input RelayInviteInput) (RelayInvite, error) {
	if _, err := app.requireAdmin(); err != nil {
		return RelayInvite{}, err
	}
	engine := app.relayEngine()
	if engine == nil {
		return RelayInvite{}, errors.New("aucun groupe de synchronisation")
	}
	ttl := time.Duration(input.TTLHours) * time.Hour
	if input.TTLHours <= 0 {
		ttl = 72 * time.Hour
	}
	if ttl > 30*24*time.Hour {
		return RelayInvite{}, errors.New("validité maximale : 30 jours")
	}
	ctx, cancel := context.WithTimeout(app.ctx, 30*time.Second)
	defer cancel()
	token, info, err := engine.IssueToken(ctx, strings.TrimSpace(input.Kind), input.Role, input.Sites, input.MaxUses, ttl)
	if err != nil {
		return RelayInvite{}, err
	}
	// The invited poste replays the chain: make sure it holds the closed
	// months (groups created before they were part of the seed).
	go app.relayBackfillClosedMonths()
	return RelayInvite{Token: token, Kind: info.Kind, Role: info.Role, Sites: info.Sites, MaxUses: info.MaxUses, ExpiresAt: info.ExpiresAt}, nil
}

// RelayMembers lists the instances of the group.
func (app *App) RelayMembers() ([]RelayMemberView, error) {
	if _, err := app.requireAdmin(); err != nil {
		return nil, err
	}
	engine := app.relayEngine()
	if engine == nil {
		return []RelayMemberView{}, nil
	}
	ctx, cancel := context.WithTimeout(app.ctx, 30*time.Second)
	defer cancel()
	members, err := engine.Members(ctx)
	if err != nil {
		return nil, err
	}
	status := engine.Status(ctx)
	self := status.Kid
	verified := engine.Verified()
	newDevice := map[string]bool{}
	for _, alert := range status.KeyAlerts {
		if alert.Kind == relaysync.KeyAlertNewDevice {
			newDevice[alert.Kid] = true
		}
	}
	views := make([]RelayMemberView, 0, len(members))
	for _, member := range members {
		views = append(views, RelayMemberView{
			Kid: member.Kid, Label: member.Label, Role: member.Role, Sites: member.Sites, Status: member.Status, Kind: member.Kind,
			JoinedAt: member.JoinedAt, LastSeenAt: member.LastSeenAt, IsSelf: member.Kid == self,
			Verified: verified[member.Kid], NewDevice: newDevice[member.Kid],
		})
	}
	return views, nil
}

// RelayRevokeMember removes an instance and rotates the group key.
func (app *App) RelayRevokeMember(kid string) error {
	if _, err := app.requireAdmin(); err != nil {
		return err
	}
	engine := app.relayEngine()
	if engine == nil {
		return errors.New("aucun groupe de synchronisation")
	}
	ctx, cancel := context.WithTimeout(app.ctx, 60*time.Second)
	defer cancel()
	return engine.Revoke(ctx, strings.TrimSpace(kid))
}

// RelaySetEnabled pauses or resumes synchronisation on this instance.
func (app *App) RelaySetEnabled(enabled bool) (RelayStatusView, error) {
	if _, err := app.requireAdmin(); err != nil {
		return RelayStatusView{}, err
	}
	engine := app.relayEngine()
	if engine == nil {
		return RelayStatusView{}, errors.New("aucun groupe de synchronisation")
	}
	if err := engine.SetEnabled(app.relay.ctx, enabled); err != nil {
		return RelayStatusView{}, err
	}
	return app.relayStatus(), nil
}

// RelayReset leaves the sync group on this PC ("Quitter / réinitialiser la
// synchronisation"): the sync loop stops, the relay identity
// (relay/identity.json: keys, content keys, membership) is deleted and the
// applied-chain cursor and unsent changes are cleared from the database. The
// payroll data stays. The PC can then join again with a new token, as a new
// member: a revoked identity stays revoked, and an identity still listed on
// the relay stays there until an administrator revokes it.
func (app *App) RelayReset() (RelayStatusView, error) {
	if _, err := app.requireAdmin(); err != nil {
		return RelayStatusView{}, err
	}
	if err := app.requireRelayReady(); err != nil {
		return RelayStatusView{}, err
	}
	app.relay.mu.Lock()
	engine := app.relay.engine
	app.relay.mu.Unlock()
	path := relaysync.ConfigPath(app.relay.dataDir)
	room := ""
	if engine != nil {
		engine.Stop()
		room = engine.Status(app.ctx).Room
	} else if cfg, err := relaysync.LoadConfig(path); err == nil {
		room = cfg.Room
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		if engine != nil && engine.Status(app.ctx).Enabled {
			engine.Start(app.relay.ctx)
		}
		return RelayStatusView{}, fmt.Errorf("suppression de l'identité de synchronisation: %w", err)
	}
	app.relay.mu.Lock()
	app.relay.engine = nil
	app.relay.mu.Unlock()
	app.dropJoinPlan()
	if room != "" {
		if err := app.store.ClearRelayState(app.ctx, room); err != nil {
			return app.relayStatus(), fmt.Errorf("identité supprimée, mais l'état local n'a pas pu être effacé: %w", err)
		}
	}
	return app.relayStatus(), nil
}

// ---------------------------------------------------------------- emission

// relayAllow refuses, before the local write, a change this instance's
// group role could not publish (it would otherwise diverge from the group).
func (app *App) relayAllow(kind, site string) error {
	if err := app.joinWriteGate(); err != nil {
		return err
	}
	engine := app.relayEngine()
	if engine == nil {
		return nil
	}
	status := engine.Status(app.ctx)
	// Sync turned off still checks: the edit is queued and sent when sync is
	// turned back on, so it must be one this poste may publish.
	// Not (or no longer) admitted: no group role to check, whatever the state
	// (sync off keeps State "off" while the membership is pending or revoked).
	if status.State == "pending" || status.State == "revoked" || status.Role == "" ||
		status.Membership == "pending" || status.Membership == "revoked" {
		return nil
	}
	return relaysync.CheckWrite(status.Role, status.Sites, relaysync.Change{Kind: kind, Site: relaySite(site)})
}

// relayEdit is relayAllow for a local edit of a synchronised record: it also
// holds the sync engine's edit gate until release (call it once the change is
// queued, usually deferred), so a remote change is never applied between the
// store write and the emission stamping its time (lost update, and postes
// converging on an older value).
func (app *App) relayEdit(kind, site string) (func(), error) {
	if err := app.relayAllow(kind, site); err != nil {
		return func() {}, err
	}
	return app.relayEngine().BeginLocalEdit(), nil
}

// relayAllowStoredEmployee refuses an edit of an employee whose stored site
// this poste does not cover in the group (a stale copy of an employee moved
// to another branch): the group would refuse it anyway, after the fact.
func (app *App) relayAllowStoredEmployee(kind, id string) error {
	if strings.TrimSpace(id) == "" {
		return nil
	}
	stored, err := app.store.GetEmployee(app.ctx, id)
	if err != nil {
		return nil // a new employee: checked on its own site
	}
	return app.relayAllow(kind, stored.SiteID)
}

func relaySite(site string) string {
	site = strings.ToUpper(strings.TrimSpace(site))
	if site == "" {
		return "SITE-01"
	}
	if site == "ALL" {
		return "*"
	}
	return site
}

// relayEmit queues one change after a successful local write.
func (app *App) relayEmit(kind, site string, data any) {
	app.relayEmitEdited(kind, site, data, nil)
}

// relayEmitEdited is relayEmit for a form save whose edited fields are
// known: only they are sent as changed (nil: every field differing from the
// last value known here).
func (app *App) relayEmitEdited(kind, site string, data any, edited []string) {
	engine := app.relayEngine()
	if engine == nil {
		return
	}
	change, err := relaysync.NewChange(kind, relaySite(site), data)
	change.Edited = edited
	if err == nil {
		err = engine.Enqueue(app.ctx, change)
	}
	if err != nil {
		log.Printf("relais: %s non synchronisé: %v", kind, err)
	}
}

// relayJournal records this instance's emitted changes in the change log
// (kind, entity id, summary — never the data). It is the engine's Enqueued
// callback, so every emission path is covered. Several changes of one kind and
// site (a bulk emission) become one aggregated row, so an import or a group
// seed does not flush the bounded log; a chunked change is logged once, under
// its inner kind; the routine account directory is not logged. A journal
// failure is only logged.
func (app *App) relayJournal(ctx context.Context, author relaysync.Member, changes []relaysync.Change) {
	if len(changes) == 0 {
		return
	}
	at := time.Now().UTC().Format(time.RFC3339)
	type key struct{ kind, site string }
	counts := map[key]int{}
	first := map[key]relaysync.Change{}
	var order []key
	for _, change := range changes {
		if change.Kind == relaysync.KindBlobChunk {
			var chunk relaysync.BlobChunk
			if json.Unmarshal(change.Data, &chunk) != nil || chunk.Seq != 0 {
				continue
			}
			change = relaysync.Change{Kind: chunk.Inner, Site: chunk.Site}
		}
		if !relaysync.JournaledKind(change.Kind) {
			continue
		}
		k := key{change.Kind, relaysync.ChangeLogSite(change)}
		if counts[k] == 0 {
			order = append(order, k)
			first[k] = change
		}
		counts[k]++
	}
	entries := make([]store.ChangeLogEntry, 0, len(order))
	for _, k := range order {
		entityID, summary := relaysync.DescribeChange(first[k])
		if counts[k] > 1 {
			entityID, summary = "", fmt.Sprintf("%d modifications groupées (%s)", counts[k], k.kind)
		}
		entries = append(entries, store.ChangeLogEntry{
			Origin: store.ChangeLogLocal, Kind: k.kind, EntityID: entityID, Site: k.site,
			AuthorKid: author.Kid, AuthorLabel: author.Label, At: at, Summary: summary,
		})
	}
	if err := app.store.RecordChangeLogBatch(ctx, entries); err != nil {
		log.Printf("relais: journal des modifications: %v", err)
	}
}

// relayEmitChunked queues one change after a successful local write, splitting
// it into blob.chunk changes when it exceeds the per-event budget (a letterhead
// with a logo, a large template set). Used for the company-wide document models.
func (app *App) relayEmitChunked(kind, site string, data any) {
	app.relayEmitChunkedEdited(kind, site, data, nil)
}

// relayEmitChunkedEdited is relayEmitChunked for a form save whose edited
// fields are known (nil: unknown, every field differing is sent as changed).
func (app *App) relayEmitChunkedEdited(kind, site string, data any, edited []string) {
	engine := app.relayEngine()
	if engine == nil {
		return
	}
	changes, err := relaysync.ChunkedChanges(kind, relaySite(site), data)
	for i := range changes {
		changes[i].Edited = edited
	}
	if err == nil {
		err = engine.Enqueue(app.ctx, changes...)
	}
	if err != nil {
		log.Printf("relais: %s non synchronisé: %v", kind, err)
	}
}

// relayEmitMany queues derived changes, skipping those outside this
// instance's claim (bulk operations, snapshots).
func (app *App) relayEmitMany(ctx context.Context, engine *relaysync.Engine, changes []relaysync.Change) error {
	if engine == nil || len(changes) == 0 {
		return nil
	}
	status := engine.Status(ctx)
	allowed := changes[:0]
	for _, change := range changes {
		if relaysync.CheckWrite(status.Role, status.Sites, change) == nil {
			allowed = append(allowed, change)
		}
	}
	if status.Protocol == relaysync.ProtocolV2 {
		// One event per key domain (V2.4): group interleaved sites so a bulk
		// emission becomes one event per site, not one per change.
		slices.SortStableFunc(allowed, func(a, b relaysync.Change) int {
			return strings.Compare(relaysync.DomainOf(a), relaysync.DomainOf(b))
		})
	}
	for start := 0; start < len(allowed); start += 200 {
		if err := engine.Enqueue(ctx, allowed[start:min(start+200, len(allowed))]...); err != nil {
			return err
		}
	}
	return nil
}

// relayEmitNavette publishes navette cells grouped by the employees' own sites.
func (app *App) relayEmitNavette(month string, entries []store.NavetteEntry) {
	engine := app.relayEngine()
	if engine == nil || len(entries) == 0 {
		return
	}
	changes, err := app.navetteChanges(month, entries)
	if err == nil {
		err = app.relayEmitMany(app.ctx, engine, changes)
	}
	if err != nil {
		log.Printf("relais: navette non synchronisée: %v", err)
	}
}

func (app *App) navetteChanges(month string, entries []store.NavetteEntry) ([]relaysync.Change, error) {
	siteOf := map[string]string{}
	bySite := map[string][]store.NavetteEntry{}
	var order []string
	for _, entry := range entries {
		site, ok := siteOf[entry.EmployeeID]
		if !ok {
			site = relaySite(entry.SiteID)
			if employee, err := app.store.GetEmployee(app.ctx, entry.EmployeeID); err == nil {
				site = relaySite(employee.SiteID)
			}
			siteOf[entry.EmployeeID] = site
		}
		if _, seen := bySite[site]; !seen {
			order = append(order, site)
		}
		bySite[site] = append(bySite[site], entry)
	}
	var changes []relaysync.Change
	for _, site := range order {
		// Half-day cells travel in their own changes: a poste of an older
		// model refuses their codes, and must still apply the whole days.
		var whole, halves []store.NavetteEntry
		for _, entry := range bySite[site] {
			if store.IsHalfDayNavetteCode(entry.Code) {
				halves = append(halves, entry)
			} else {
				whole = append(whole, entry)
			}
		}
		list := append(whole, halves...)
		for start, split := 0, len(whole); start < len(list); {
			end := min(start+400, len(list))
			if start < split && end > split {
				end = split
			}
			chunk := list[start:end]
			start = end
			change, err := relaysync.NewChange(relaysync.KindNavetteSave, site, relaysync.NavetteData{SiteID: site, Month: month, Entries: chunk})
			if err != nil {
				return nil, err
			}
			changes = append(changes, change)
		}
	}
	return changes, nil
}

// relayEmitNavetteMonth republishes every navette cell of a site and month
// (after an operation whose individual cell changes are not known).
func (app *App) relayEmitNavetteMonth(siteID, month, employeeID string) {
	if app.relayEngine() == nil {
		return
	}
	rows, err := app.store.ListNavette(app.ctx, siteID, month)
	if err != nil {
		log.Printf("relais: navette non synchronisée: %v", err)
		return
	}
	var entries []store.NavetteEntry
	for _, row := range rows {
		if employeeID != "" && row.EmployeeID != employeeID {
			continue
		}
		for day, code := range row.Days {
			entries = append(entries, store.NavetteEntry{SiteID: row.SiteID, Month: month, EmployeeID: row.EmployeeID, Day: day, Code: code})
		}
	}
	app.relayEmitNavette(month, entries)
}

func employeeChange(employee payroll.Employee) (relaysync.Change, error) {
	return relaysync.NewChange(relaysync.KindEmployeeSave, employee.SiteID, employee)
}

// relayEmitAllEmployees republishes every employee master record (after a CSV import).
func (app *App) relayEmitAllEmployees(ctx context.Context, engine *relaysync.Engine) error {
	return app.relayEmitEmployees(ctx, engine, false)
}

// relayEmitEmployees publishes every employee master record; withPhotos adds
// the stored photos (group seed only: an import does not change them).
func (app *App) relayEmitEmployees(ctx context.Context, engine *relaysync.Engine, withPhotos bool) error {
	if engine == nil {
		return nil
	}
	photos := map[string]string{}
	if withPhotos {
		var err error
		if photos, err = app.store.EmployeePhotos(ctx); err != nil {
			return err
		}
	}
	var changes []relaysync.Change
	if err := app.store.WalkPayroll(ctx, func(result payroll.Result) error {
		change, err := employeeChange(result.Employee)
		if photo, ok := photos[result.Employee.ID]; ok && err == nil {
			change, err = relaysync.NewChange(relaysync.KindEmployeeSave, result.Employee.SiteID,
				relaysync.EmployeeSaveData{Employee: result.Employee, Photo: &photo})
		}
		changes = append(changes, change)
		return err
	}); err != nil {
		return err
	}
	return app.relayEmitMany(ctx, engine, changes)
}

// relayEmitPeriodEmployees republishes the employees of a draft period.
func (app *App) relayEmitPeriodEmployees(ctx context.Context, engine *relaysync.Engine, period string) error {
	if engine == nil {
		return nil
	}
	var changes []relaysync.Change
	if err := app.store.WalkPeriodEmployees(ctx, period, func(employee payroll.Employee) error {
		change, err := relaysync.NewChange(relaysync.KindPeriodEmployeeSave, employee.SiteID, relaysync.PeriodEmployee{Period: period, Employee: employee})
		changes = append(changes, change)
		return err
	}); err != nil {
		return err
	}
	return app.relayEmitMany(ctx, engine, changes)
}

func (app *App) relayEmitAfter(what string, emit func(context.Context, *relaysync.Engine) error) {
	engine := app.relayEngine()
	if engine == nil {
		return
	}
	if err := emit(app.ctx, engine); err != nil {
		log.Printf("relais: %s non synchronisé: %v", what, err)
	}
}

// relaySeed queues the current synchronised data when a group is created:
// company settings, sites, employees, draft periods and their navette, then
// the closed months (compressed, chunked per site: app_relay_closed.go), so
// a poste joining later receives them too.
func (app *App) relaySeed(ctx context.Context, engine *relaysync.Engine) error {
	var changes []relaysync.Change
	add := func(kind, site string, data any) error {
		change, err := relaysync.NewChange(kind, site, data)
		changes = append(changes, change)
		return err
	}
	if settings, err := app.store.GetCompanySettings(ctx); err == nil && strings.TrimSpace(settings.Name) != "" {
		if err := add(relaysync.KindSettingsSave, "*", settings); err != nil {
			return err
		}
	}
	// Situations chosen for préétabli CNSS employees.
	if situations, err := app.store.AllCNSSSituations(ctx); err == nil {
		for _, row := range situations {
			if err := add(relaysync.KindCNSSSituationSave, app.cnssSituationSite(row.CNSS),
				relaysync.CNSSSituation{Period: row.Period, CNSS: row.CNSS, Code: row.Code}); err != nil {
				return err
			}
		}
	}
	sites, err := app.store.ListSites(ctx)
	if err != nil {
		return err
	}
	for _, site := range sites {
		if err := add(relaysync.KindSiteSave, site.ID, siteData(site)); err != nil {
			return err
		}
	}
	// Numbering scheme (the creator is the main site) and installation code.
	changes = append(changes, app.relayNumberingChanges(ctx, engine.Status(ctx))...)
	// Document models (letterhead with its logo, templates) and the sites' own
	// identities: without them a poste joining the group starts with none.
	models, err := app.relayDocumentModelChanges(ctx)
	if err != nil {
		return err
	}
	changes = append(changes, models...)
	if err := app.relayEmitMany(ctx, engine, changes); err != nil {
		return err
	}
	if err := app.relayEmitEmployees(ctx, engine, true); err != nil {
		return err
	}
	if err := app.relayEmitAllTalents(ctx, engine); err != nil {
		return err
	}
	if reminderMarks, err := app.relayReminderMarkChanges(); err != nil {
		return err
	} else if err := app.relayEmitMany(ctx, engine, reminderMarks); err != nil {
		return err
	}
	// Leaves and attendance punches recorded before the group.
	leavesAndPunches, err := app.relayLeaveAndPunchChanges(ctx, nil)
	if err != nil {
		return err
	}
	if err := app.relayEmitMany(ctx, engine, leavesAndPunches); err != nil {
		return err
	}
	periods, err := app.store.ListPeriods(ctx)
	if err != nil {
		return err
	}
	for _, period := range periods {
		if period.Status == store.PeriodDraft {
			create, err := relaysync.NewChange(relaysync.KindPeriodCreate, "*", store.CreatePeriodInput{Period: period.Period})
			if err != nil {
				return err
			}
			if err := app.relayEmitMany(ctx, engine, []relaysync.Change{create}); err != nil {
				return err
			}
			if err := app.relayEmitPeriodEmployees(ctx, engine, period.Period); err != nil {
				return err
			}
		}
		// The navette of every month: a closed month's pays travel frozen in
		// its archive (relayEmitClosedMonths, after this), its navette here.
		rows, err := app.store.ListNavette(ctx, "", period.Period)
		if err != nil {
			continue
		}
		var entries []store.NavetteEntry
		for _, row := range rows {
			for day, code := range row.Days {
				entries = append(entries, store.NavetteEntry{SiteID: row.SiteID, Month: period.Period, EmployeeID: row.EmployeeID, Day: day, Code: code})
			}
		}
		navette, err := app.navetteChanges(period.Period, entries)
		if err != nil {
			return err
		}
		if err := app.relayEmitMany(ctx, engine, navette); err != nil {
			return err
		}
	}
	_, err = app.relayEmitClosedMonths(ctx, engine, nil)
	return err
}

// relayDocumentModelChanges builds the shared document models of a group
// seed: the letterhead and the templates set when they were ever saved, and
// each site identity (chunked when a logo exceeds one event).
func (app *App) relayDocumentModelChanges(ctx context.Context) ([]relaysync.Change, error) {
	var changes []relaysync.Change
	add := func(kind, site string, data any) error {
		chunked, err := relaysync.ChunkedChanges(kind, site, data)
		changes = append(changes, chunked...)
		return err
	}
	letterhead, err := app.store.GetLetterhead(ctx)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(letterhead, hrdocs.Letterhead{}) {
		if err := add(relaysync.KindLetterheadSave, "*", letterhead); err != nil {
			return nil, err
		}
	}
	templates, err := app.store.SyncedDocumentTemplates(ctx)
	if err != nil {
		return nil, err
	}
	for i := range templates {
		if err := add(relaysync.KindDocTemplateSave, "*", relaysync.DocTemplateData{ID: templates[i].ID, Template: &templates[i]}); err != nil {
			return nil, err
		}
	}
	identities, err := app.store.GetSiteIdentities(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(identities))
	for id := range identities {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		site := relaySite(id)
		if err := add(relaysync.KindSiteIdentitySave, site, relaysync.SiteIdentityData{SiteID: site, Identity: identities[id]}); err != nil {
			return nil, err
		}
	}
	return changes, nil
}

func siteData(site store.Site) relaysync.SiteData {
	data := relaysync.SiteData{ID: site.ID, Name: site.Name, Address: site.Address, CNSSAffiliate: site.CNSSAffiliate, RIB: site.RIB, Enabled: site.Enabled, Color: site.Color}
	if site.Logo != "" {
		logo := site.Logo
		data.Logo = &logo // a site without a logo sends none: the peers keep theirs
	}
	return data
}

// ---------------------------------------------------------------- talents

// talentChangeTime is the origin UTC time of a talent deletion.
func talentChangeTime() string { return time.Now().UTC().Format("2006-01-02 15:04:05") }

// relayEmitTalent publishes a saved talent (the stored row, which carries the
// origin updatedAt). previousSite, when different, also publishes a
// talent.delete on the old site so a branch holding only that site drops it.
func (app *App) relayEmitTalent(stored talents.Talent, previousSite string) {
	app.relayEmit(relaysync.KindTalentSave, stored.SiteID, stored)
	if previousSite != "" && relaySite(previousSite) != relaySite(stored.SiteID) {
		app.relayEmit(relaysync.KindTalentDelete, previousSite, relaysync.TalentDelete{ID: stored.ID, At: stored.UpdatedAt})
	}
}

// relayEmitTalentDelete publishes a talent deletion on the talent's site.
func (app *App) relayEmitTalentDelete(id, site string) {
	app.relayEmit(relaysync.KindTalentDelete, site, relaysync.TalentDelete{ID: id, At: talentChangeTime()})
}

// relayEmitTalentOnboarding publishes a saved checklist on its talent's site.
func (app *App) relayEmitTalentOnboarding(onboarding talents.Onboarding, site string) {
	app.relayEmit(relaysync.KindTalentOnboardingSave, site, onboarding)
}

// relayEmitTalentOnboardingDelete publishes a checklist deletion.
func (app *App) relayEmitTalentOnboardingDelete(talentID, site string) {
	app.relayEmit(relaysync.KindTalentOnboardingDelete, site, relaysync.TalentDelete{ID: talentID, At: talentChangeTime()})
}

// relayEmitAllTalents republishes every talent and onboarding checklist (group
// seed). Each carries its stored updatedAt, so a receiver keeps a newer copy.
func (app *App) relayEmitAllTalents(ctx context.Context, engine *relaysync.Engine) error {
	if engine == nil {
		return nil
	}
	var changes []relaysync.Change
	siteOf := map[string]string{}
	for cursor := ""; ; {
		page, err := app.store.ListTalents(ctx, cursor, 200, store.TalentFilter{})
		if err != nil {
			return err
		}
		for _, talent := range page.Items {
			change, err := relaysync.NewChange(relaysync.KindTalentSave, relaySite(talent.SiteID), talent)
			if err != nil {
				return err
			}
			changes = append(changes, change)
			siteOf[talent.ID] = talent.SiteID
		}
		if page.NextCursor == "" || len(page.Items) == 0 {
			break
		}
		cursor = page.NextCursor
	}
	for cursor := ""; ; {
		page, err := app.store.ListTalentOnboarding(ctx, cursor, 200)
		if err != nil {
			return err
		}
		for _, onboarding := range page.Items {
			site, ok := siteOf[onboarding.TalentID]
			if !ok {
				continue // orphaned checklist: stays local
			}
			change, err := relaysync.NewChange(relaysync.KindTalentOnboardingSave, relaySite(site), onboarding)
			if err != nil {
				return err
			}
			changes = append(changes, change)
		}
		if page.NextCursor == "" || len(page.Items) == 0 {
			break
		}
		cursor = page.NextCursor
	}
	return app.relayEmitMany(ctx, engine, changes)
}

// RelayQuarantinedCount returns how many changes received from the group
// were refused by the data model and quarantined (never applied).
func (app *App) RelayQuarantinedCount() (int, error) {
	if _, err := app.requireAdmin(); err != nil {
		return 0, err
	}
	return app.store.CountQuarantinedChanges(app.ctx)
}
