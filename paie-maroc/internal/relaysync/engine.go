package relaysync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// OutboxItem is a local change waiting to be sent. Items are stored unsigned
// and unencrypted (in the local database): they are sealed at send time and
// re-sealed after a conflict.
type OutboxItem struct {
	ID       int64
	Scope    string
	Change   json.RawMessage
	MergeKey string // record of a save queued while sync is off ("" none)
	// Batch is the payload id fixed before the first send (BatchState).
	Batch string
}

// BatchState is the optional part of a StateStore that makes sends
// idempotent: the payload id of a batch is stored with its rows before the
// first POST and reused on every retry, and the rows of a payload found on
// the chain (answer lost) are deleted instead of being sent again.
type BatchState interface {
	AssignRelayBatch(ctx context.Context, room string, ids []int64, batch string) error
	DeleteRelayBatch(ctx context.Context, room, batch string) (int, error)
}

// StateStore persists the applied-chain cursor and the outbox in the local
// database, so a database restore rewinds both together with the data.
type StateStore interface {
	// epoch is the key epoch of the last applied event (epochs never go back).
	RelayCursor(ctx context.Context, room string) (seq int64, hash string, epoch int64, err error)
	SaveRelayCursor(ctx context.Context, room string, seq int64, hash string, epoch int64) error
	EnqueueRelayChanges(ctx context.Context, room string, items []OutboxItem) error
	RelayOutbox(ctx context.Context, room string, limit int) ([]OutboxItem, error)
	DeleteRelayOutbox(ctx context.Context, room string, ids []int64) error
	CountRelayOutbox(ctx context.Context, room string) (int, error)
}

// Applier writes a verified remote change into the local store.
type Applier interface {
	Apply(ctx context.Context, author Member, change Change) error
}

// Status is the engine state shown in the settings screen.
type Status struct {
	Configured bool   `json:"configured"`
	Enabled    bool   `json:"enabled"`
	Connected  bool   `json:"connected"`
	State      string `json:"state"` // off, connecting, online, pending, revoked, error
	// Membership is this poste's admission in the group (active, pending,
	// revoked), known even while sync is off.
	Membership string `json:"membership"`
	RelayURL   string `json:"relayUrl"`
	Room       string `json:"room"`
	RoomLabel  string `json:"roomLabel"`
	Kid        string `json:"kid"`
	Label      string `json:"label"`
	Role       string `json:"role"`
	Sites      string `json:"sites"`
	IsOwner    bool   `json:"isOwner"`
	Epoch      int64  `json:"epoch"`
	LastSeq    int64  `json:"lastSeq"`
	HeadSeq    int64  `json:"headSeq"`
	Pending    int    `json:"pending"`
	Skipped    int    `json:"skipped"`
	LastError  string `json:"lastError"`
	// ClockWarning: this poste's clock is far from the relay's (relayclock.go).
	ClockWarning string `json:"clockWarning,omitempty"`
	LastSyncAt   string `json:"lastSyncAt"`
	RateLimit    int64  `json:"rateLimitBps"`
	TokenUses    int64  `json:"tokenMaxUses"`
	BackupReady  bool   `json:"backupEnabled"`
	BackupQuota  int64  `json:"backupQuotaBytes"`
	BackupUsed   int64  `json:"backupUsedBytes"`
	// OwnerOnlyAdmit: only the owner admits new instances (owner-signed policy).
	OwnerOnlyAdmit bool   `json:"ownerOnlyAdmit"`
	DailyBackup    bool   `json:"dailyBackup"`
	LastBackupAt   string `json:"lastBackupAt"`
	// Protocol v2 (PROTOCOL.md "Protocol v2").
	Protocol int    `json:"protocol"`
	Kind     string `json:"kind"` // main, clone, branch (v2 rooms)
	// Limits of the room (MaxUsersPerInstallation defaults to 10) and their use.
	Limits RoomLimits `json:"limits"`
	Usage  RoomUsage  `json:"usage"`
	// Backfilling: the claim gained sites and their history is being replayed.
	Backfilling     bool   `json:"backfilling"`
	LastKeyBackupAt string `json:"lastKeyBackupAt"`

	// V3.2: key alerts, scheduled rotation (owner) and the date (ms) the
	// newest epoch was first held here.
	KeyAlerts       []KeyAlert `json:"-"` // shown by the app (RelayStatusView.KeyAlerts)
	RotateEveryDays int        `json:"rotateEveryDays"`
	EpochSince      int64      `json:"epochSince"`
}

// Engine keeps one instance in sync with its room.
type Engine struct {
	cfgPath          string
	state            StateStore
	applier          Applier
	httpc            *http.Client
	now              func() time.Time
	logf             func(format string, args ...any)
	enqueued         func(ctx context.Context, author Member, changes []Change)
	maxBatch         int
	deviceAuthorized func(deviceID, kid string) (DeviceGrant, bool, error) // Options.DeviceAuthorized
	sessionStarted   func()                                                // Options.SessionStarted
	// laxSchema: Options.LaxSchema.
	laxSchema bool
	// join prepares the database around the first catch-up (joinhook.go);
	// joinReady: its BeforeApply succeeded.
	join      JoinHook
	joinReady bool

	mu       sync.Mutex // serialises network rounds and config changes
	cfg      *Config
	identity *Identity
	client   *Client
	roster   Roster
	cursor   Head
	curEpoch int64 // epoch of the last applied event
	head     int64 // relay head seq at the last refresh
	epoch    int64
	members  []Member
	// wantKeys forces the next refresh to read GET /keys (a v2 domain key is
	// missing, or the claim gained sites).
	wantKeys bool

	statusMu sync.RWMutex
	status   Status

	// Signals (V3.1): handlers by kind, ids already handled (dedupe) and
	// the newest ts seen (catch-up cursor).
	sigMu       sync.Mutex
	sigHandlers map[string]SignalHandler
	sigSeen     map[string]int64
	sigAfter    int64
	// sigSeq: the relay's signal seq cursor (newer relays; 0 = time cursor).
	sigSeq int64
	// noPollUntil: the relay has no /poll (V3.7): WebSocket until then.
	noPollUntil time.Time

	// gate keeps local edits and remote applies apart (editgate.go).
	gate editGate
	// payloads: recently applied payload ids (author/id), against a payload
	// posted twice.
	payloadMu    sync.Mutex
	payloads     map[string]int64
	payloadOrder []string

	kick   chan struct{}
	life   sync.Mutex // guards cancel/done
	cancel context.CancelFunc
	done   chan struct{}
}

// Options configures an Engine.
type Options struct {
	ConfigPath string
	State      StateStore
	Applier    Applier
	HTTP       *http.Client
	Now        func() time.Time
	Logf       func(format string, args ...any)
	// Protocol of a group created with these options (0: v2; 1: legacy v1).
	Protocol int
	// SignalHandlers are registered on the engine (V3.1 signals, by kind).
	SignalHandlers map[string]SignalHandler
	// Enqueued is called after local changes were stored for sending, with
	// this instance as author (kid, label) — the app's change log. It must not
	// block nor call back into the engine; nil: nothing.
	Enqueued func(ctx context.Context, author Member, changes []Change)
	// Join runs around the first catch-up after admission (nil: nothing).
	Join JoinHook
	// LaxSchema skips the data-model check of queued changes (protocol tests
	// with synthetic payloads only; the app always checks).
	LaxSchema bool
	// DeviceAuthorized returns the group's allowlist entry of a device
	// (deviceId, kid): a pending device member is admitted only when the
	// entry is "authorized" with the same role, sites and kind. Nil: every
	// device member (tests).
	DeviceAuthorized func(deviceID, kid string) (DeviceGrant, bool, error)
	// SessionStarted is called (in its own goroutine) each time a live
	// session is up, first connection and every reconnection. Nil: nothing.
	SessionStarted func()
}

var (
	errPending = errors.New("en attente d'admission par un administrateur")
	errRevoked = errors.New("cette instance a été révoquée du groupe")
)

// NewEngine loads the identity file. It returns os.ErrNotExist when the
// instance is not configured.
func NewEngine(options Options) (*Engine, error) {
	cfg, err := LoadConfig(options.ConfigPath)
	if err != nil {
		return nil, err
	}
	return newEngine(options, cfg)
}

func newEngine(options Options, cfg *Config) (*Engine, error) {
	identity, err := cfg.identity()
	if err != nil {
		return nil, err
	}
	engine := &Engine{
		cfgPath: options.ConfigPath, state: options.State, applier: options.Applier, httpc: options.HTTP,
		now: options.Now, logf: options.Logf, maxBatch: 160 << 10, enqueued: options.Enqueued, laxSchema: options.LaxSchema, deviceAuthorized: options.DeviceAuthorized, sessionStarted: options.SessionStarted,
		cfg: cfg, identity: identity, kick: make(chan struct{}, 1), join: options.Join,
	}
	if engine.now == nil {
		engine.now = CorrectedNow // the relay's clock when this one is off (relayclock.go)
	}
	if engine.logf == nil {
		engine.logf = func(string, ...any) {}
	}
	if engine.httpc == nil {
		engine.httpc = defaultHTTPClient()
	}
	engine.client = &Client{BaseURL: cfg.RelayURL, Room: cfg.Room, Identity: identity, HTTP: engine.httpc, Now: engine.now, AppProof: ReleaseSigner()}
	engine.cursor = Head{Hash: GenesisHash}
	engine.status = Status{Configured: true}
	for kind, handler := range options.SignalHandlers {
		engine.HandleSignal(kind, handler)
	}
	engine.syncStatusFromConfig()
	return engine, nil
}

// CreateGroup registers a new room with this instance as owner.
func CreateGroup(ctx context.Context, options Options, relayURL, roomLabel, memberLabel string) (*Engine, error) {
	identity := NewIdentity()
	salt := randomBytes(16)
	room := RoomID(identity.Public().Sig, salt)
	client := &Client{BaseURL: relayURL, Room: room, Identity: identity, HTTP: options.HTTP, Now: options.Now, AppProof: ReleaseSigner()}
	v2 := options.Protocol != 1
	register := client.RegisterV2
	if !v2 {
		register = client.Register
	}
	key, err := register(ctx, salt, roomLabel, memberLabel)
	if err != nil {
		return nil, err
	}
	cfg := &Config{
		Version: 1, RelayURL: relayURL, Room: room, RoomLabel: roomLabel, Salt: B64(salt), OwnerKid: identity.Kid(),
		Label: memberLabel, Seeds: identity.Seeds(), Enabled: true, Status: StatusActive, Role: RoleOwner, Sites: "*",
	}
	if v2 {
		cfg.Protocol, cfg.Kind = ProtocolV2, InstallMain
	}
	cfg.setKey(1, key)
	now := time.Now
	if options.Now != nil {
		now = options.Now
	}
	cfg.KeyEpoch, cfg.KeyEpochAt = 1, now().UnixMilli()
	if err := SaveConfig(options.ConfigPath, cfg); err != nil {
		return nil, err
	}
	return newEngine(options, cfg)
}

// JoinGroup presents a join token; the instance stays pending until an
// online owner/admin admits it.
func JoinGroup(ctx context.Context, options Options, tokenText, memberLabel string) (*Engine, error) {
	token, err := ParseJoinToken(tokenText)
	if err != nil {
		return nil, err
	}
	identity := NewIdentity()
	client := &Client{BaseURL: token.RelayURL, Room: token.Room, Identity: identity, HTTP: options.HTTP, Now: options.Now, AppProof: ReleaseSigner()}
	if err := client.Join(ctx, token, memberLabel); err != nil {
		return nil, err
	}
	cfg := &Config{
		Version: 1, RelayURL: token.RelayURL, Room: token.Room, Label: memberLabel, Seeds: identity.Seeds(),
		Enabled: true, Status: StatusPending, Keys: map[string]string{},
	}
	if token.V2() {
		cfg.Protocol, cfg.Kind = ProtocolV2, token.Kind
	}
	if err := SaveConfig(options.ConfigPath, cfg); err != nil {
		return nil, err
	}
	return newEngine(options, cfg)
}

// ---------------------------------------------------------------- status

func (engine *Engine) syncStatusFromConfig() {
	cfg := engine.cfg
	engine.statusMu.Lock()
	defer engine.statusMu.Unlock()
	engine.status.Enabled = cfg.Enabled
	engine.status.RelayURL = cfg.RelayURL
	engine.status.Room = cfg.Room
	engine.status.RoomLabel = cfg.RoomLabel
	engine.status.Kid = engine.identity.Kid()
	engine.status.Label = cfg.Label
	engine.status.Role = cfg.Role
	engine.status.Sites = cfg.Sites
	engine.status.IsOwner = cfg.Role == RoleOwner
	engine.status.OwnerOnlyAdmit = engine.ownerOnlyAdmit()
	engine.status.DailyBackup = cfg.DailyBackup
	engine.status.LastBackupAt = cfg.LastBackupAt
	engine.status.Protocol = cfg.protocol()
	engine.status.Kind = cfg.Kind
	engine.status.Membership = cfg.Status
	engine.status.Limits = RoomLimits{MaxUsersPerInstallation: DefaultMaxUsersPerInstallation}
	if cfg.Limits != nil {
		engine.status.Limits = *cfg.Limits
		if engine.status.Limits.MaxUsersPerInstallation <= 0 {
			engine.status.Limits.MaxUsersPerInstallation = DefaultMaxUsersPerInstallation
		}
	}
	engine.status.Backfilling = cfg.Backfill != ""
	engine.status.LastKeyBackupAt = cfg.LastKeyBackupAt
	engine.status.RotateEveryDays = cfg.RotateEveryDays
	engine.status.EpochSince = cfg.KeyEpochAt
	if !cfg.Enabled {
		engine.status.State = "off"
	} else if cfg.Status == StatusPending {
		engine.status.State = "pending"
	} else if cfg.Status == StatusRevoked {
		engine.status.State = "revoked"
	} else if engine.status.State == "" || engine.status.State == "off" || engine.status.State == "pending" {
		engine.status.State = "connecting"
	}
}

func (engine *Engine) setStatus(update func(*Status)) {
	engine.statusMu.Lock()
	update(&engine.status)
	engine.statusMu.Unlock()
}

// Snapshot returns the status without reading the database (no Pending
// count): for the apply hooks, which run inside the apply transaction on
// the store's only connection.
func (engine *Engine) Snapshot() Status {
	engine.statusMu.RLock()
	defer engine.statusMu.RUnlock()
	return engine.status
}

// Status returns a snapshot.
func (engine *Engine) Status(ctx context.Context) Status {
	engine.statusMu.RLock()
	status := engine.status
	engine.statusMu.RUnlock()
	if engine.state != nil {
		if pending, err := engine.state.CountRelayOutbox(ctx, status.Room); err == nil {
			status.Pending = pending
		}
	}
	return status
}

// Limits returns the room limits last known (no network, no database).
func (engine *Engine) Limits() RoomLimits {
	engine.statusMu.RLock()
	defer engine.statusMu.RUnlock()
	return engine.status.Limits
}

func (engine *Engine) recordError(err error) {
	if err == nil {
		return
	}
	engine.logf("relaysync: %v", err)
	engine.setStatus(func(status *Status) { status.LastError = err.Error() })
}

// ---------------------------------------------------------------- lifecycle

// Start runs the sync loop in the background until Stop.
func (engine *Engine) Start(parent context.Context) {
	engine.life.Lock()
	defer engine.life.Unlock()
	engine.stopLocked()
	ctx, cancel := context.WithCancel(parent)
	engine.cancel = cancel
	engine.done = make(chan struct{})
	go func() {
		defer close(engine.done)
		engine.loop(ctx)
	}()
}

// Stop ends the loop and waits for it.
func (engine *Engine) Stop() {
	engine.life.Lock()
	defer engine.life.Unlock()
	engine.stopLocked()
}

func (engine *Engine) stopLocked() {
	if engine.cancel != nil {
		engine.cancel()
		<-engine.done
		engine.cancel = nil
	}
	engine.setStatus(func(status *Status) { status.Connected = false })
}

// SetEnabled toggles synchronisation and persists the choice.
func (engine *Engine) SetEnabled(parent context.Context, enabled bool) error {
	engine.mu.Lock()
	engine.cfg.Enabled = enabled
	err := SaveConfig(engine.cfgPath, engine.cfg)
	engine.mu.Unlock()
	if err != nil {
		return err
	}
	engine.syncStatusFromConfig()
	if enabled {
		engine.Start(parent)
	} else {
		engine.Stop()
		engine.syncStatusFromConfig()
	}
	return nil
}

// Kick asks the loop to send pending changes now.
func (engine *Engine) Kick() {
	select {
	case engine.kick <- struct{}{}:
	default:
	}
}

// errLiveChannelClosed: the live channel (WebSocket or long poll) ended; the
// session reconnects.
var errLiveChannelClosed = errors.New("connexion temps réel interrompue")

func (engine *Engine) loop(ctx context.Context) {
	backoff := time.Second
	quiet := 0 // transient failures in a row not shown yet
	for ctx.Err() == nil {
		started := engine.now()
		err := engine.session(ctx)
		engine.setStatus(func(status *Status) { status.Connected = false })
		if ctx.Err() != nil {
			return
		}
		if engine.now().Sub(started) > time.Minute {
			backoff, quiet = time.Second, 0
		}
		switch {
		case errors.Is(err, errRevoked):
			engine.setStatus(func(status *Status) { status.State = "revoked"; status.LastError = err.Error() })
			return
		case errors.Is(err, errPending):
			engine.setStatus(func(status *Status) { status.State = "pending" })
			backoff, quiet = 5*time.Second, 0
		case err != nil && transientSyncError(err) && quiet < quietFailures:
			// A network blip, a relay restart or a dropped live channel:
			// reconnect quietly (logged only); shown if it lasts.
			quiet++
			engine.logf("relaysync: nouvel essai (%d): %v", quiet, err)
			engine.setStatus(func(status *Status) {
				if status.State != "error" {
					status.State = "connecting"
				}
			})
		case err != nil:
			engine.setStatus(func(status *Status) { status.State = "error" })
			engine.recordError(err)
		default:
			quiet = 0
		}
		var apiErr *APIError
		wait := withJitter(backoff)
		if errors.As(err, &apiErr) && apiErr.RetryAfter > wait {
			wait = apiErr.RetryAfter
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if backoff < time.Minute {
			backoff *= 2
		}
	}
}

func (engine *Engine) session(ctx context.Context) error {
	engine.mu.Lock()
	err := engine.refresh(ctx)
	engine.mu.Unlock()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // ends the WebSocket reader of this session
	// Live push: long-poll over HTTP/3 (V3.7), the WebSocket over TCP.
	var messages <-chan Message
	engine.sigMu.Lock()
	pollAllowed := !engine.now().Before(engine.noPollUntil)
	engine.sigMu.Unlock()
	if usesHTTP3(engine.httpc) && pollAllowed {
		messages = engine.pollMessages(ctx)
	} else if messages, err = engine.client.Subscribe(ctx); err != nil {
		return err
	}
	engine.setStatus(func(status *Status) {
		status.Connected, status.State, status.LastError, status.ClockWarning = true, "online", "", ClockWarning()
	})
	if engine.sessionStarted != nil {
		go engine.sessionStarted()
	}
	if err := engine.SyncOnce(ctx); err != nil {
		return err
	}
	engine.antiEntropyConnected(ctx) // repair.go: handlers, then a summary
	engine.catchUpSignals(ctx)
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		var err error
		select {
		case <-ctx.Done():
			return nil
		case message, ok := <-messages:
			if !ok {
				return errLiveChannelClosed
			}
			err = engine.handleMessage(ctx, message)
		case <-engine.kick:
			err = engine.locked(ctx, engine.flush)
		case <-ticker.C:
			if err = engine.SyncOnce(ctx); err == nil {
				engine.antiEntropyTick(ctx) // repair.go: periodic summary
			}
		}
		if err != nil {
			return err
		}
	}
}

func (engine *Engine) locked(ctx context.Context, step func(context.Context) error) error {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	// The database may have been restored since the last step: the cursor
	// stored with the data is authoritative.
	if err := engine.loadCursor(ctx); err != nil {
		return err
	}
	return engine.withRateLimit(ctx, step)
}

func (engine *Engine) loadCursor(ctx context.Context) error {
	if engine.state == nil {
		return nil
	}
	seq, hash, epoch, err := engine.state.RelayCursor(ctx, engine.cfg.Room)
	if err != nil {
		return err
	}
	if hash == "" {
		hash = GenesisHash
	}
	engine.cursor, engine.curEpoch = Head{Seq: seq, Hash: hash}, epoch
	return nil
}

// withRateLimit retries a step after the relay's Retry-After. The attempt
// count restarts whenever the chain cursor moved (a long catch-up or a large
// outbox progresses at the room's byte rate, 100 KB/s by default).
func (engine *Engine) withRateLimit(ctx context.Context, step func(context.Context) error) error {
	progress := engine.cursor.Seq
	for attempt := 0; ; attempt++ {
		err := step(ctx)
		var apiErr *APIError
		if engine.cursor.Seq > progress {
			progress, attempt = engine.cursor.Seq, 0
		}
		if attempt >= 20 || !errors.As(err, &apiErr) || apiErr.Code != "rate_limited" {
			return err
		}
		wait := apiErr.RetryAfter
		if wait <= 0 {
			wait = time.Second
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

func (engine *Engine) handleMessage(ctx context.Context, message Message) error {
	switch message.T {
	case "event":
		if message.Event == nil {
			return nil
		}
		return engine.locked(ctx, func(ctx context.Context) error {
			if message.Event.Seq <= engine.cursor.Seq {
				return nil
			}
			if message.Event.Seq == engine.cursor.Seq+1 {
				return engine.applyEvents(ctx, []Event{*message.Event})
			}
			return engine.catchUp(ctx)
		})
	case "signal":
		if message.Signal != nil {
			engine.receiveSignal(ctx, *message.Signal)
		}
		return nil
	case "member", "rekey", "settings":
		if message.T == "member" && message.Kid == engine.identity.Kid() && message.Status == StatusRevoked {
			return errRevoked
		}
		return engine.SyncOnce(ctx)
	}
	return nil
}

// SyncOnce refreshes membership and keys, catches up, admits pending
// members (owner/admin) and sends the outbox.
func (engine *Engine) SyncOnce(ctx context.Context) error {
	return engine.locked(ctx, func(ctx context.Context) error {
		if err := engine.refresh(ctx); err != nil {
			return err
		}
		if err := engine.joinBefore(ctx); err != nil {
			return err
		}
		if err := engine.startBackfill(ctx); err != nil {
			return err
		}
		if err := engine.catchUp(ctx); err != nil {
			return err
		}
		engine.joinAfter(ctx)
		if err := engine.admitPending(ctx); err != nil {
			engine.recordError(err)
		}
		if engine.rotationDue() {
			engine.cfg.RekeyPending = true // scheduled rotation (V3.2)
		}
		if engine.cfg.RekeyPending {
			if err := engine.rekey(ctx); err != nil {
				engine.recordError(fmt.Errorf("renouvellement de la clé du groupe: %w", err))
			} else {
				engine.announceRotation(ctx)
			}
		}
		if err := engine.flush(ctx); err != nil {
			return err
		}
		engine.setStatus(func(status *Status) { status.LastSyncAt = engine.now().UTC().Format(time.RFC3339) })
		return nil
	})
}

// ---------------------------------------------------------------- refresh

// refresh loads the room state, verifies the roster and unwraps new keys.
func (engine *Engine) refresh(ctx context.Context) error {
	state, err := engine.client.State(ctx)
	if err != nil {
		if IsAPIError(err, "revoked") {
			engine.markRevoked()
			return errRevoked
		}
		return err
	}
	if state.Room != engine.cfg.Room {
		return errors.New("le relais a répondu pour une autre salle")
	}
	if engine.cfg.Salt != "" && (state.Salt != engine.cfg.Salt || state.OwnerKid != engine.cfg.OwnerKid) {
		return errors.New("le propriétaire de la salle a changé : relais non fiable")
	}
	if relayProtocol := max(state.Protocol, 1); relayProtocol != engine.cfg.protocol() {
		return fmt.Errorf("le relais annonce le protocole %d pour un groupe en protocole %d : relais non fiable", relayProtocol, engine.cfg.protocol())
	}
	roster, err := engine.verifyRoster(state, AdmissionPolicy{})
	if err != nil {
		return err
	}
	changed := false
	// Revocations are sticky: merge verified statements into the local record
	// and enforce the union, whatever the relay lists later.
	if engine.cfg.Revoked == nil {
		engine.cfg.Revoked = map[string]int64{}
	}
	for kid, after := range roster.Revoked {
		known, ok := engine.cfg.Revoked[kid]
		if !ok || after < known {
			engine.cfg.Revoked[kid], changed = after, true
		}
		if ts := roster.RevokedTS[kid]; ts > engine.cfg.RevokedTS[kid] {
			engine.cfg.noteRevokedAt(kid, ts)
			changed = true
		}
		if !ok && engine.cfg.v2() && engine.cfg.Role == RoleOwner && roster.Members[kid].RevokedBy != engine.identity.Kid() {
			// v2: only the owner or an all-sites admin can rotate every
			// domain; the owner rotates after a revocation by another admin.
			engine.cfg.RekeyPending = true
		}
	}
	// Re-joined (V3.11): a revoked member back with a verified claim newer
	// than the revocation held is a member again; an older claim never is.
	for kid := range engine.cfg.Revoked {
		member, ok := roster.Members[kid]
		if _, listed := roster.Revoked[kid]; !ok || listed || member.Status != StatusActive || engine.cfg.revokedSince(kid, member.IAT) {
			continue
		}
		engine.logf("relaysync: membre %s (%s) de nouveau admis : autorisation du %d postérieure à sa révocation du %d",
			member.Label, kid, member.IAT, engine.cfg.RevokedTS[kid])
		delete(engine.cfg.Revoked, kid)
		delete(engine.cfg.RevokedTS, kid)
		changed = true
	}
	for kid, after := range engine.cfg.Revoked {
		roster.Revoked[kid] = after
	}
	if engine.mergePolicies(roster, state.Policies) {
		changed = true
	}
	chainChanged, err := engine.mergePolicyChain(roster, state.PolicyChain)
	if err != nil {
		// Hidden, rolled back or forged statements: the relay is not
		// trusted; the local chain stays enforced.
		engine.recordError(err)
		return err
	}
	changed = changed || chainChanged
	if len(engine.cfg.OwnerOnlyWindows) > 0 || len(engine.cfg.PolicyChain) > 0 {
		// Second pass: claims an admin issued while only the owner admits.
		policy := AdmissionPolicy{Windows: engine.cfg.OwnerOnlyWindows, Chain: engine.cfg.PolicyChain}
		if roster, err = engine.verifyRoster(state, policy); err != nil {
			return err
		}
		for kid, after := range engine.cfg.Revoked {
			roster.Revoked[kid] = after
		}
	}
	engine.roster, engine.members, engine.head = roster, state.Members, state.Head.Seq
	if engine.cfg.Salt == "" {
		engine.cfg.Salt, engine.cfg.OwnerKid, changed = state.Salt, state.OwnerKid, true
	}
	if engine.cfg.RoomLabel != state.Label {
		engine.cfg.RoomLabel, changed = state.Label, true
	}
	if state.Me.Status == StatusRevoked {
		engine.markRevoked()
		return errRevoked
	}
	if state.Me.Status == StatusPending {
		if changed {
			_ = SaveConfig(engine.cfgPath, engine.cfg)
		}
		engine.syncStatusFromConfig()
		return errPending
	}
	me, ok := roster.Members[engine.identity.Kid()]
	if !ok {
		return errors.New("la revendication de cette instance n'est pas vérifiable")
	}
	if engine.cfg.v2() && engine.cfg.Status == StatusActive && engine.cfg.Sites != "" && me.Sites != engine.cfg.Sites && SitesSubset(engine.cfg.Sites, me.Sites) {
		// Regrant (V2.5): the history of the added sites is replayed once
		// their keys are held.
		engine.cfg.Backfill, engine.wantKeys = me.Sites, true
	}
	if engine.cfg.Status != StatusActive || engine.cfg.Role != me.Role || engine.cfg.Sites != me.Sites ||
		(engine.cfg.v2() && engine.cfg.Kind != me.Kind) {
		engine.cfg.Status, engine.cfg.Role, engine.cfg.Sites, changed = StatusActive, me.Role, me.Sites, true
		if engine.cfg.v2() {
			engine.cfg.Kind = me.Kind
		}
	}
	if state.Limits != nil && (engine.cfg.Limits == nil || *engine.cfg.Limits != *state.Limits) {
		limits := *state.Limits
		engine.cfg.Limits, changed = &limits, true
	}
	if engine.cfg.v2() {
		if engine.cfg.key(state.Epoch) == nil || engine.wantKeys {
			keyChanged, err := engine.fetchKeysV2(ctx, roster)
			if err != nil {
				return err
			}
			changed = changed || keyChanged
		}
	} else if engine.cfg.key(state.Epoch) == nil || len(engine.cfg.Keys) < int(state.Epoch) {
		wraps, err := engine.client.Keys(ctx)
		if err != nil {
			return err
		}
		for _, wrap := range wraps {
			if engine.cfg.key(wrap.Epoch) != nil {
				continue
			}
			raw, err := UnB64(wrap.Wrap)
			if err != nil {
				return errBadWrap
			}
			if err := VerifyWrap(roster, wrap.By, state.Room, wrap.Epoch, engine.identity.Kid(), raw, wrap.Sig); err != nil {
				return err
			}
			key, err := engine.identity.UnwrapKey(raw, state.Room, wrap.Epoch)
			if err != nil {
				return err
			}
			engine.cfg.setKey(wrap.Epoch, key)
			changed = true
		}
	}
	if changed {
		if err := SaveConfig(engine.cfgPath, engine.cfg); err != nil {
			return err
		}
	}
	// Never go back to an older content key (a relay could otherwise make us
	// encrypt with the key a revoked member still holds).
	highest := engine.cfg.maxEpoch()
	if state.Epoch < highest {
		return fmt.Errorf("le relais annonce la clé n° %d alors que la clé n° %d est déjà en service : retour en arrière refusé", state.Epoch, highest)
	}
	if state.Epoch > highest {
		return fmt.Errorf("clé de l'époque %d indisponible", state.Epoch)
	}
	engine.epoch = highest
	engine.noteEpoch(highest)
	engine.updateKeyAlerts()
	engine.syncStatusFromConfig()
	if err := engine.loadCursor(ctx); err != nil {
		return err
	}
	engine.setStatus(func(status *Status) {
		if state.Usage != nil {
			status.Usage = *state.Usage
		}
		status.Epoch, status.HeadSeq, status.LastSeq = state.Epoch, state.Head.Seq, engine.cursor.Seq
		status.RateLimit, status.BackupReady = state.Settings.RateLimitBps, state.Settings.BackupEnabled
		status.BackupQuota, status.BackupUsed = state.Settings.BackupQuotaBytes, state.Settings.BackupUsedBytes
		status.TokenUses = state.Settings.TokenMaxUses
	})
	if state.Head.Seq < engine.cursor.Seq {
		return errors.New("le relais a perdu des événements déjà appliqués (historique réécrit ?)")
	}
	return nil
}

func (engine *Engine) markRevoked() {
	engine.cfg.Status = StatusRevoked
	_ = SaveConfig(engine.cfgPath, engine.cfg)
	engine.syncStatusFromConfig()
}

// ---------------------------------------------------------------- receive

func (engine *Engine) catchUp(ctx context.Context) error {
	for {
		page, err := engine.client.Events(ctx, engine.cursor.Seq, 200)
		if err != nil {
			return err
		}
		if err := engine.applyEvents(ctx, page.Events); err != nil {
			return err
		}
		engine.setStatus(func(status *Status) { status.HeadSeq = page.Head.Seq })
		if !page.More || len(page.Events) == 0 {
			return nil
		}
	}
}

func (engine *Engine) applyEvents(ctx context.Context, events []Event) error {
	if len(events) > 0 {
		// Never apply the group's chain before the join plan prepared the base.
		if err := engine.joinBefore(ctx); err != nil {
			return err
		}
	}
	for _, event := range events {
		if err := engine.applyEvent(ctx, event, true); err != nil {
			return err
		}
	}
	return nil
}

// applyEvent verifies and applies one event. Linkage and hash failures stop
// the sync; content failures are skipped identically on every honest client.
func (engine *Engine) applyEvent(ctx context.Context, event Event, mayRefresh bool) error {
	room := engine.cfg.Room
	if err := VerifyLink(engine.cursor, event); err != nil {
		return err
	}
	keys, known := engine.roster.KeysOf(event.Author)
	if !known && mayRefresh {
		if err := engine.refresh(ctx); err != nil {
			return err
		}
		return engine.applyEvent(ctx, event, false)
	}
	skip := func(reason string) error {
		engine.logf("relaysync: événement %d ignoré: %s", event.Seq, reason)
		engine.setStatus(func(status *Status) {
			status.Skipped++
			status.LastError = fmt.Sprintf("événement %d ignoré : %s", event.Seq, reason)
		})
		return engine.advance(ctx, event, false)
	}
	if !known {
		// Not skipped: skipping would let clients silently diverge.
		err := fmt.Errorf("%w : événement %d de l'auteur %s", errUnverifiable, event.Seq, event.Author)
		engine.recordError(err)
		return err
	}
	if err := verifyEvent(room, engine.cfg.protocol(), event, keys.Sig); err != nil {
		if errors.Is(err, errChainBroken) {
			return err
		}
		return skip(err.Error())
	}
	if engine.cfg.v2() && !ClaimCoversDomain(engine.cfg.Sites, event.Domain) {
		// V2.4: a domain this instance does not hold is not an error;
		// nothing is stored.
		return engine.advance(ctx, event, false)
	}
	author := engine.roster.Members[event.Author]
	if after, revoked := engine.roster.Revoked[event.Author]; revoked && event.Seq > after {
		return skip("auteur révoqué")
	}
	if event.Epoch < engine.curEpoch {
		return skip(fmt.Sprintf("clé n° %d antérieure à la clé n° %d de la chaîne", event.Epoch, engine.curEpoch))
	}
	if !RoleAllows(author.Role, event.Scope) {
		return skip("rôle " + author.Role + " non autorisé pour " + event.Scope)
	}
	if engine.cfg.v2() && !ClaimCoversDomain(author.Sites, event.Domain) {
		return skip("domaine " + event.Domain + " hors des sites de l'auteur")
	}
	key := engine.cfg.key(event.Epoch)
	if engine.cfg.v2() {
		key = engine.cfg.domainKey(event.Epoch, event.Domain)
	}
	if key == nil && mayRefresh {
		engine.wantKeys = true
		if err := engine.refresh(ctx); err != nil {
			return err
		}
		return engine.applyEvent(ctx, event, false)
	}
	if key == nil {
		if engine.cfg.v2() {
			return fmt.Errorf("clé de l'époque %d du domaine %s indisponible", event.Epoch, event.Domain)
		}
		return fmt.Errorf("clé de l'époque %d indisponible", event.Epoch)
	}
	payload, err := openEvent(room, engine.cfg.protocol(), event, key)
	if err != nil {
		return skip(err.Error())
	}
	own := event.Author != "" && event.Author == engine.identity.Kid()
	if seq, seen := engine.payloadSeq(event.Author, payload.ID); seen && seq != event.Seq {
		// The same payload twice on the chain (a retry raced a lost
		// answer): applied once only.
		engine.logf("relaysync: événement %d : charge %s déjà appliquée, ignorée", event.Seq, payload.ID)
		return engine.advance(ctx, event, true)
	}
	release := engine.gate.beginApply()
	defer release()
	for _, change := range payload.Changes {
		switch {
		case ScopeOf(change.Kind) == "":
			// A kind added by a newer version: ignored without error, so a
			// group can mix versions (the newer postes apply it).
			engine.logf("relaysync: événement %d: type %q inconnu de cette version, ignoré", event.Seq, change.Kind)
		case ScopeOf(change.Kind) != event.Scope:
			engine.recordError(fmt.Errorf("événement %d: %s hors de la portée %s", event.Seq, change.Kind, event.Scope))
		case engine.cfg.v2() && DomainOf(change) != event.Domain:
			engine.recordError(fmt.Errorf("événement %d: %s hors du domaine %s", event.Seq, change.Kind, event.Domain))
		case !IsGlobalConfigKind(change.Kind) && !SitesCover(author.Sites, change.Site):
			// Company-wide config (letterhead, templates, their chunks) is one
			// shared set any owner/admin may set: CheckWrite's rule.
			engine.recordError(fmt.Errorf("événement %d: site %s non autorisé pour %s", event.Seq, change.Site, author.Label))
		case engine.applier != nil:
			if err := engine.applier.Apply(withEventMeta(ctx, event), author, change); err != nil {
				var fault *Fault
				if errors.As(err, &fault) {
					// Refused by the data model: quarantined (schema.go),
					// never applied; the stream goes on.
					engine.logf("relaysync: événement %d mis en quarantaine : %v", event.Seq, fault)
					continue
				}
				if transientApplyError(ctx, err) {
					// The database or this poste is going away (stop, sleep,
					// lost connection): the event is applied again from the
					// start next round (changes are idempotent), never skipped.
					return fmt.Errorf("événement %d (%s) à rejouer: %w", event.Seq, change.Kind, err)
				}
				engine.recordError(fmt.Errorf("événement %d (%s): %w", event.Seq, change.Kind, err))
			}
		}
	}
	if own && payload.ID != "" {
		// Our own payload on the chain: its queued rows are sent (an answer
		// lost on the way must not make us post them again).
		if batches, ok := engine.state.(BatchState); ok {
			if _, err := batches.DeleteRelayBatch(ctx, engine.cfg.Room, payload.ID); err != nil {
				return err
			}
		}
	}
	engine.markPayload(event.Author, payload.ID, event.Seq)
	return engine.advance(ctx, event, true)
}

// recentPayloads bounds the payload ids remembered against duplicates.
const recentPayloads = 2048

// payloadSeq returns the event seq a payload of this author was applied
// from (a restored database replays the same events: same seq, applied
// again; another seq is a duplicate).
func (engine *Engine) payloadSeq(author, id string) (int64, bool) {
	if id == "" {
		return 0, false
	}
	engine.payloadMu.Lock()
	defer engine.payloadMu.Unlock()
	seq, seen := engine.payloads[author+"/"+id]
	return seq, seen
}

func (engine *Engine) markPayload(author, id string, seq int64) {
	if id == "" {
		return
	}
	engine.payloadMu.Lock()
	defer engine.payloadMu.Unlock()
	if engine.payloads == nil {
		engine.payloads = map[string]int64{}
	}
	key := author + "/" + id
	if _, seen := engine.payloads[key]; seen {
		return
	}
	engine.payloadOrder = append(engine.payloadOrder, key)
	engine.payloads[key] = seq
	if len(engine.payloadOrder) > recentPayloads {
		delete(engine.payloads, engine.payloadOrder[0])
		engine.payloadOrder = engine.payloadOrder[1:]
	}
}

// landed reports our own payload id applied from the chain.
func (engine *Engine) landed(id string) bool {
	_, seen := engine.payloadSeq(engine.identity.Kid(), id)
	return seen
}

func (engine *Engine) advance(ctx context.Context, event Event, applied bool) error {
	epoch := engine.curEpoch
	if applied && event.Epoch > epoch {
		epoch = event.Epoch
	}
	if engine.state != nil {
		if err := engine.state.SaveRelayCursor(ctx, engine.cfg.Room, event.Seq, event.Hash, epoch); err != nil {
			return err
		}
	}
	engine.cursor, engine.curEpoch = Head{Seq: event.Seq, Hash: event.Hash}, epoch
	engine.setStatus(func(status *Status) {
		status.LastSeq = event.Seq
		if status.HeadSeq < event.Seq {
			status.HeadSeq = event.Seq
		}
	})
	return nil
}

// ---------------------------------------------------------------- send

// Enqueue stores local changes for sending. It refuses scopes this
// instance's role cannot write, so a local edit is never silently lost.
func (engine *Engine) Enqueue(ctx context.Context, changes ...Change) error {
	if len(changes) == 0 || engine.state == nil {
		return nil
	}
	engine.statusMu.RLock()
	role, sites, room, enabled := engine.status.Role, engine.status.Sites, engine.status.Room, engine.status.Enabled
	membership := engine.status.Membership
	self := Member{Kid: engine.status.Kid, Label: engine.status.Label, Role: engine.status.Role, Sites: engine.status.Sites, Kind: engine.status.Kind}
	v2 := engine.status.Protocol == ProtocolV2
	engine.statusMu.RUnlock()
	// Sync turned off on this poste (RelaySetEnabled false): the changes are
	// queued all the same and sent when it is turned back on; their origin
	// time (At) decides conflicts with what the group did meanwhile. A poste
	// without a real role (pending, revoked) queues nothing, as before.
	if !enabled && (role == "" || membership == StatusPending || membership == StatusRevoked) {
		return nil
	}
	for _, change := range changes {
		if ScopeOf(change.Kind) == "" {
			return fmt.Errorf("type de modification inconnu: %s", change.Kind)
		}
		if err := CheckWrite(role, sites, change); err != nil {
			return err
		}
	}
	changes = slices.Clone(changes)
	// Strict data model (schema.go): a change that does not conform is
	// never published (logged); the conforming ones are queued.
	kept := changes[:0]
	var refused *Fault
	for _, change := range changes {
		stampSchema(&change)
		if engine.laxSchema {
			kept = append(kept, change)
			continue
		}
		if fault := CheckChange(change); fault != nil {
			engine.logf("relaysync: modification non publiée (modèle de données) : %v", fault)
			refused = fault
			continue
		}
		kept = append(kept, change)
	}
	if len(kept) == 0 {
		return fmt.Errorf("synchronisation : modification non conforme au modèle de données (%w)", refused)
	}
	changes = kept
	if err := stampGeneration(ctx, engine.state, changes); err != nil {
		return err
	}
	if err := stampLocal(ctx, engine.state, self, engine.now().UTC().UnixMilli(), changes); err != nil {
		return err
	}
	items := make([]OutboxItem, 0, len(changes))
	for _, change := range changes {
		scope := ScopeOf(change.Kind)
		if scope == "" {
			return fmt.Errorf("type de modification inconnu: %s", change.Kind)
		}
		if err := CheckWrite(role, sites, change); err != nil {
			return err
		}
		if v2 && !validDomain(DomainOf(change)) {
			return fmt.Errorf("synchronisation : %s sans site précis (%q) ne peut pas être partagé", change.Kind, change.Site)
		}
		raw, err := json.Marshal(change)
		if err != nil {
			return err
		}
		if len(raw) > engine.maxBatch {
			return errors.New("modification trop volumineuse pour la synchronisation")
		}
		items = append(items, OutboxItem{Scope: scope, Change: raw})
	}
	if !enabled {
		var err error
		if items, err = compactOutbox(ctx, engine.state, room, changes, items); err != nil {
			return err
		}
	}
	if err := engine.state.EnqueueRelayChanges(ctx, room, items); err != nil {
		return err
	}
	if engine.enqueued != nil {
		engine.enqueued(ctx, self, changes)
	}
	if enabled {
		engine.Kick()
	}
	return nil
}

// CheckWrite reports whether a role/sites pair may emit a change; an empty
// role (pending instance) may not write.
func CheckWrite(role, sites string, change Change) error {
	scope := ScopeOf(change.Kind)
	if !RoleAllows(role, scope) {
		return fmt.Errorf("synchronisation : le rôle « %s » de cette instance ne permet pas de modifier %s", roleLabel(role), scopeLabel(scope))
	}
	// Company-wide config (letterhead, templates, their chunks) is one shared
	// global set any owner/admin may set, so a site-scoped admin writes it even
	// though their claim does not cover "*". Every other kind stays site-gated.
	if !IsGlobalConfigKind(change.Kind) && !SitesCover(sites, change.Site) {
		return fmt.Errorf("synchronisation : le site %s n'est pas autorisé pour cette instance", change.Site)
	}
	return nil
}

func roleLabel(role string) string {
	if role == "" {
		return "en attente"
	}
	return role
}

func scopeLabel(scope string) string {
	switch scope {
	case ScopeSettings:
		return "les paramètres société"
	case ScopePayroll:
		return "la paie"
	case ScopeAttendance:
		return "la navette"
	}
	return scope
}

// flush sends the outbox as events, rebasing on conflicts.
func (engine *Engine) flush(ctx context.Context) error {
	if engine.state == nil || engine.cfg.Status != StatusActive {
		return nil
	}
	// A large outbox (punches, month closes) is sent in steps of about
	// flushBudget bytes; the lock is released in between so the settings
	// screen and incoming events are not blocked for the whole transfer.
	sent := 0
	for {
		if sent >= flushBudget {
			engine.Kick()
			return nil
		}
		items, err := engine.state.RelayOutbox(ctx, engine.cfg.Room, 500)
		if err != nil || len(items) == 0 {
			return err
		}
		batch, scope, domain := engine.nextBatch(items)
		if err := engine.send(ctx, batch, scope, domain); err != nil {
			return err
		}
		for _, item := range batch {
			sent += len(item.Change)
		}
	}
}

// flushBudget bounds the bytes sent by one flush step.
const flushBudget = 1 << 20

// nextBatch takes the longest prefix of one scope (and, in v2 rooms, one key
// domain) that fits in an event.
func (engine *Engine) nextBatch(items []OutboxItem) ([]OutboxItem, string, string) {
	scope := items[0].Scope
	v2, domain := engine.cfg.v2(), ""
	if v2 {
		domain = outboxDomain(items[0])
	}
	size := 0
	end := 0
	// A batch already given a payload id is sent again exactly as it was.
	batchID := items[0].Batch
	for end < len(items) && items[end].Scope == scope && (!v2 || outboxDomain(items[end]) == domain) && items[end].Batch == batchID {
		if batchID == "" && end > 0 && size+len(items[end].Change) > engine.maxBatch {
			break
		}
		size += len(items[end].Change) + 1
		end++
	}
	return items[:end], scope, domain
}

// outboxDomain is the v2 key domain of a queued change.
func outboxDomain(item OutboxItem) string {
	var change Change
	if err := json.Unmarshal(item.Change, &change); err != nil {
		return "" // invalid: dropped at send time
	}
	return DomainOf(change)
}

func (engine *Engine) send(ctx context.Context, batch []OutboxItem, scope, domain string) error {
	ids := make([]int64, len(batch))
	changes := make([]json.RawMessage, len(batch))
	for i, item := range batch {
		ids[i], changes[i] = item.ID, item.Change
	}
	if engine.cfg.v2() && (!validDomain(domain) || !ClaimCoversDomain(engine.cfg.Sites, domain)) {
		engine.recordError(fmt.Errorf("modifications abandonnées : domaine %q hors des sites de cette instance", domain))
		return engine.state.DeleteRelayOutbox(ctx, engine.cfg.Room, ids)
	}
	payloadID := batch[0].Batch
	if payloadID == "" {
		payloadID = B64(randomBytes(12))
		if batches, ok := engine.state.(BatchState); ok {
			if err := batches.AssignRelayBatch(ctx, engine.cfg.Room, ids, payloadID); err != nil {
				return err
			}
		}
	}
	plaintext, err := json.Marshal(struct {
		V       int               `json:"v"`
		ID      string            `json:"id"`
		Changes []json.RawMessage `json:"changes"`
	}{1, payloadID, changes})
	if err != nil {
		return err
	}
	for attempt := 0; attempt < 8; attempt++ {
		var event Event
		var err error
		if engine.cfg.v2() {
			key, keyErr := engine.ensureDomainKey(ctx, domain)
			if keyErr != nil {
				return keyErr
			}
			event, err = SealEventV2(engine.identity, engine.cfg.Room, engine.cursor, engine.now().UnixMilli(), engine.epoch, key, scope, domain, plaintext)
		} else {
			key := engine.cfg.key(engine.epoch)
			if key == nil {
				return fmt.Errorf("clé de l'époque %d indisponible", engine.epoch)
			}
			event, err = SealEvent(engine.identity, engine.cfg.Room, engine.cursor, engine.now().UnixMilli(), engine.epoch, key, scope, plaintext)
		}
		if err != nil {
			return err
		}
		event.BID = payloadID // relay-side dedupe key (same id on every retry)
		accepted, err := engine.client.PostEvent(ctx, event)
		var apiErr *APIError
		switch {
		case errors.As(err, &apiErr) && (apiErr.Code == "conflict" || apiErr.Code == "duplicate"):
			// The chain moved, or this very payload is already on it (an
			// earlier answer lost): catch up; our own event, if there, removes
			// the rows (applyEvent) and nothing is posted twice.
			if err := engine.catchUp(ctx); err != nil {
				return err
			}
			if engine.landed(payloadID) {
				return nil
			}
		case err == nil:
			// Our own event is applied like any other, in chain order.
			if err := engine.applyEvent(ctx, accepted, true); err != nil {
				return err
			}
			return engine.state.DeleteRelayOutbox(ctx, engine.cfg.Room, ids)
		case errors.As(err, &apiErr) && apiErr.Code == "stale_epoch":
			if err := engine.refresh(ctx); err != nil {
				return err
			}
		case errors.As(err, &apiErr) && (apiErr.Code == "forbidden_scope" || apiErr.Code == "too_large" ||
			apiErr.Code == "domain_not_covered" || apiErr.Code == "forbidden_domain"):
			engine.recordError(fmt.Errorf("modifications abandonnées : %w", err))
			return engine.state.DeleteRelayOutbox(ctx, engine.cfg.Room, ids)
		default:
			return err
		}
	}
	return errors.New("trop de conflits successifs, nouvel essai plus tard")
}

// ---------------------------------------------------------------- admin

// admitPending admits members whose join proof checks out (owner/admin only).
func (engine *Engine) admitPending(ctx context.Context) error {
	role := engine.cfg.Role
	if role != RoleOwner && role != RoleAdmin {
		return nil
	}
	if role != RoleOwner && engine.ownerOnlyAdmit() {
		return nil // the owner admits; the joiner stays pending meanwhile
	}
	if engine.cfg.v2() && !engine.keyMaster() {
		return nil // v2: only the owner or an all-sites admin wraps keys
	}
	var pending []Member
	for _, member := range engine.members {
		if member.Status == StatusPending {
			pending = append(pending, member)
		}
	}
	if len(pending) == 0 {
		return nil
	}
	var errs []error
	if engine.cfg.v2() {
		// Devices authorised by ID: no token, the authorisation is the grant.
		rest := pending[:0]
		for _, member := range pending {
			if member.DeviceID == "" {
				rest = append(rest, member)
				continue
			}
			if err := engine.admitAuthorizedDevice(ctx, member); err != nil {
				errs = append(errs, err)
			}
		}
		pending = rest
		if len(pending) == 0 {
			return errors.Join(errs...)
		}
	}
	tokens, err := engine.client.Tokens(ctx)
	if err != nil {
		return err
	}
	byID := map[string]TokenInfo{}
	for _, token := range tokens {
		byID[token.ID] = token
	}
	for _, member := range pending {
		if err := engine.admitOne(ctx, member, byID[member.TokenID]); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (engine *Engine) admitOne(ctx context.Context, member Member, token TokenInfo) error {
	room := engine.cfg.Room
	if _, revoked := engine.cfg.Revoked[member.Kid]; revoked {
		return nil
	}
	if engine.cfg.v2() {
		return engine.admitOneV2(ctx, member, token)
	}
	if token.ID == "" || !CanGrant(engine.cfg.Role, engine.cfg.Sites, member.Role, member.Sites) {
		return nil // another administrator may admit it
	}
	key := engine.cfg.key(token.SealedEpoch)
	if key == nil {
		return nil
	}
	grant, err := OpenGrant(key, room, token.ID, token.Sealed)
	if err != nil {
		return err
	}
	keys, err := member.Keys()
	reject := err != nil || grant.Role != member.Role || grant.Sites != member.Sites || grant.Role != token.Role ||
		!CheckJoinMAC(grant.MACSecret, room, member.TokenID, member.Kid, KeysHash(keys), member.JoinMAC)
	if reject {
		// The joiner does not hold the client half of the token, or the
		// relay altered the request: refuse it.
		if err := engine.revokeMember(ctx, member.Kid); err != nil {
			return err
		}
		return fmt.Errorf("demande d'adhésion %s refusée : preuve d'invitation invalide", member.Kid)
	}
	// Never date a claim at or before the newest policy statement known: a
	// claim issued after an "off" must be seen as such despite clock skew.
	iat := max(engine.now().UnixMilli(), engine.latestPolicyTS()+1)
	request := AdmitRequest{
		Role: member.Role, Sites: member.Sites, IAT: iat,
		ClaimSig: B64(SignClaim(engine.identity, room, member.Kid, member.Role, member.Sites, keys, iat)),
	}
	for epoch := int64(1); epoch <= engine.epoch; epoch++ {
		epochKey := engine.cfg.key(epoch)
		if epochKey == nil {
			return fmt.Errorf("clé de l'époque %d indisponible", epoch)
		}
		wrap, sig, err := WrapFor(engine.identity, keys, room, epoch, epochKey)
		if err != nil {
			return err
		}
		request.Wraps = append(request.Wraps, KeyWrap{Epoch: epoch, Wrap: wrap, Sig: sig})
	}
	if err := engine.client.Admit(ctx, member.Kid, request); err != nil && !IsAPIError(err, "not_pending") {
		return err
	}
	engine.logf("relaysync: membre %s (%s) admis", member.Label, member.Kid)
	return nil
}

// mergePolicies keeps, per policy, the newest statement that verifies
// against the owner key pinned by the room id. It reports a change.
func (engine *Engine) mergePolicies(roster Roster, policies []Policy) bool {
	owner, ok := roster.KeysOf(roster.OwnerKid)
	if !ok {
		return false
	}
	changed := false
	for _, policy := range policies {
		sig, err := UnB64(policy.Sig)
		if err != nil || (policy.Value != "0" && policy.Value != "1") ||
			!Verify(owner.Sig, CanonicalPolicy(roster.Room, policy.Name, policy.Value, policy.TS), sig) {
			engine.logf("relaysync: règle de groupe %q non vérifiable, ignorée", policy.Name)
			continue
		}
		if known, ok := engine.cfg.Policies[policy.Name]; ok && known.TS >= policy.TS {
			continue
		}
		if len(engine.cfg.PolicyChain) > 0 && policy.TS >= engine.cfg.PolicyChain[0].TS {
			continue // v1 is frozen once the v2 chain started
		}
		engine.recordPolicy(policy)
		changed = true
	}
	return changed
}

// recordPolicy stores a verified newer statement and its owner-only window.
func (engine *Engine) recordPolicy(policy Policy) {
	if engine.cfg.Policies == nil {
		engine.cfg.Policies = map[string]Policy{}
	}
	engine.cfg.Policies[policy.Name] = policy
	if policy.Name != PolicyOwnerOnlyAdmit {
		return
	}
	windows := engine.cfg.OwnerOnlyWindows
	open := len(windows) > 0 && windows[len(windows)-1].To == 0
	switch {
	case policy.Value == "1" && !open:
		engine.cfg.OwnerOnlyWindows = append(windows, AdmitWindow{From: policy.TS})
	case policy.Value == "0" && open:
		windows[len(windows)-1].To = policy.TS
	}
}

func (engine *Engine) ownerOnlyAdmit() bool {
	if statement, ok := engine.latestPolicyStatement(PolicyOwnerOnlyAdmit); ok {
		return statement.Value == "1"
	}
	return engine.cfg.Policies[PolicyOwnerOnlyAdmit].Value == "1"
}

func (engine *Engine) latestPolicyStatement(name string) (PolicyStatement, bool) {
	chain := engine.cfg.PolicyChain
	for index := len(chain) - 1; index >= 0; index-- {
		if chain[index].Name == name {
			return chain[index], true
		}
	}
	return PolicyStatement{}, false
}

// latestPolicyTS is the newest owner policy timestamp known (v1 or v2).
func (engine *Engine) latestPolicyTS() int64 {
	latest := engine.cfg.Policies[PolicyOwnerOnlyAdmit].TS
	if chain := engine.cfg.PolicyChain; len(chain) > 0 && chain[len(chain)-1].TS > latest {
		latest = chain[len(chain)-1].TS
	}
	return latest
}

var (
	errPolicyRollback = errors.New("le relais a retiré des règles de groupe déjà vues : relais non fiable")
	errPolicyChain    = errors.New("chaîne des règles de groupe invalide : relais non fiable")
)

// policyChainStart is the prev of the first v2 statement: the hash of the
// last v1 statement known (the migration link) or GenesisHash.
func (engine *Engine) policyChainStart(room string) string {
	if legacy, ok := engine.cfg.Policies[PolicyOwnerOnlyAdmit]; ok {
		return PolicyHash(CanonicalPolicy(room, legacy.Name, legacy.Value, legacy.TS))
	}
	return GenesisHash
}

// verifyPolicyStatement checks one statement against the owner key and the
// statement it must follow (prevHash, prevTS).
func verifyPolicyStatement(room string, owner PublicKeys, statement PolicyStatement, seq int64, prevHash string, prevTS int64) error {
	sig, err := UnB64(statement.Sig)
	switch {
	case statement.V != 2 || statement.Seq != seq || statement.Prev != prevHash || statement.TS <= prevTS:
		return fmt.Errorf("%w (règle n° %d : lacune ou ordre incohérent)", errPolicyChain, seq)
	case statement.Name != PolicyOwnerOnlyAdmit || (statement.Value != "0" && statement.Value != "1"):
		return fmt.Errorf("%w (règle n° %d inconnue)", errPolicyChain, seq)
	case statement.Value == "0" && len(statement.Admitted) > 0,
		!slices.IsSorted(statement.Admitted) || len(slices.Compact(slices.Clone(statement.Admitted))) != len(statement.Admitted):
		return fmt.Errorf("%w (règle n° %d : liste des membres invalide)", errPolicyChain, seq)
	case err != nil || !Verify(owner.Sig, statement.Canonical(room), sig):
		return fmt.Errorf("%w (règle n° %d : signature du propriétaire invalide)", errPolicyChain, seq)
	}
	return nil
}

// mergePolicyChain verifies the relay's policy chain from the room owner and
// adopts its new statements. The locally known chain must be a prefix of it:
// a shorter chain (statement hidden or rolled back), a different statement at
// a known position (fork) or a gap is an error. It reports a change.
func (engine *Engine) mergePolicyChain(roster Roster, chain []PolicyStatement) (bool, error) {
	room := roster.Room
	local := engine.cfg.PolicyChain
	if len(chain) < len(local) {
		return false, fmt.Errorf("%w (%d règle(s) publiée(s), %d connue(s))", errPolicyRollback, len(chain), len(local))
	}
	owner, ok := roster.KeysOf(roster.OwnerKid)
	if !ok {
		return false, errPolicyChain
	}
	prevHash, prevTS := engine.policyChainStart(room), engine.cfg.Policies[PolicyOwnerOnlyAdmit].TS
	for index, statement := range chain {
		if index < len(local) {
			if statement.Hash(room) != local[index].Hash(room) || statement.Sig != local[index].Sig {
				return false, fmt.Errorf("%w (règle n° %d remplacée)", errPolicyRollback, index+1)
			}
		} else if err := verifyPolicyStatement(room, owner, statement, int64(index+1), prevHash, prevTS); err != nil {
			return false, err
		}
		prevHash, prevTS = statement.Hash(room), statement.TS
	}
	if len(chain) == len(local) {
		return false, nil
	}
	for _, statement := range chain[len(local):] {
		engine.recordPolicyStatement(statement)
	}
	return true, nil
}

// recordPolicyStatement appends a verified v2 statement; the first one closes
// a still open legacy v1 window (the chain takes over from there).
func (engine *Engine) recordPolicyStatement(statement PolicyStatement) {
	statement.Admitted = slices.Clone(statement.Admitted)
	if statement.Admitted == nil {
		statement.Admitted = []string{}
	}
	if len(engine.cfg.PolicyChain) == 0 {
		if windows := engine.cfg.OwnerOnlyWindows; len(windows) > 0 && windows[len(windows)-1].To == 0 {
			windows[len(windows)-1].To = statement.TS
		}
	}
	engine.cfg.PolicyChain = append(engine.cfg.PolicyChain, statement)
}

// admittedSnapshot is the sorted set of members admitted by a non-owner the
// relay lists as active or revoked: the members an "on" statement keeps valid.
// Revoked ones stay listed so their events before the revocation still verify;
// listing a member never makes an invalid claim valid.
func (engine *Engine) admittedSnapshot() []string {
	kids := []string{}
	for _, member := range engine.members {
		if member.Issuer != "" && member.Issuer != engine.cfg.OwnerKid &&
			(member.Status == StatusActive || member.Status == StatusRevoked) {
			kids = append(kids, member.Kid)
		}
	}
	slices.Sort(kids)
	return slices.Compact(kids)
}

// SetOwnerOnlyAdmit sets the owner-signed policy "only the owner admits new
// instances" (owner only). Off (default): admins admit too, so a twin can
// join while the owner PC is offline.
func (engine *Engine) SetOwnerOnlyAdmit(ctx context.Context, on bool) error {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if engine.cfg.Status != StatusActive || engine.cfg.Role != RoleOwner || engine.identity.Kid() != engine.cfg.OwnerKid {
		return errors.New("seul le propriétaire du groupe peut modifier cette règle")
	}
	value := "0"
	if on {
		value = "1"
	}
	// Sign on the relay's current chain head and member list; a statement or
	// an admission racing this one makes the relay answer 409, then retry
	// once on fresh state.
	var statement PolicyStatement
	for attempt := 0; ; attempt++ {
		if err := engine.refresh(ctx); err != nil && !errors.Is(err, errPending) {
			return err
		}
		statement = engine.nextPolicyStatement(value)
		err := engine.client.AppendPolicy(ctx, statement)
		if err == nil {
			break
		}
		if attempt > 0 || !(IsAPIError(err, "stale_policy") || IsAPIError(err, "policy_snapshot")) {
			return err
		}
	}
	engine.recordPolicyStatement(statement)
	if err := SaveConfig(engine.cfgPath, engine.cfg); err != nil {
		return err
	}
	engine.syncStatusFromConfig()
	return nil
}

// nextPolicyStatement signs the statement following the local chain.
func (engine *Engine) nextPolicyStatement(value string) PolicyStatement {
	room := engine.cfg.Room
	chain := engine.cfg.PolicyChain
	prev := engine.policyChainStart(room)
	if len(chain) > 0 {
		prev = chain[len(chain)-1].Hash(room)
	}
	statement := PolicyStatement{V: 2, Seq: int64(len(chain) + 1), Prev: prev, Name: PolicyOwnerOnlyAdmit, Value: value,
		TS: max(engine.now().UnixMilli(), engine.latestPolicyTS()+1), Admitted: []string{}}
	if value == "1" {
		statement.Admitted = engine.admittedSnapshot()
	}
	statement.Sig = B64(engine.identity.Sign(statement.Canonical(room)))
	return statement
}

// IssueToken creates a join token (shown once) for a new twin instance.
// In a v2 room kind is clone (default) or branch (owner only, explicit sites
// other than SITE-01); it is ignored in v1 rooms.
func (engine *Engine) IssueToken(ctx context.Context, kind, role string, sites []string, maxUses int, ttl time.Duration) (string, TokenInfo, error) {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if engine.cfg.Status != StatusActive || (engine.cfg.Role != RoleOwner && engine.cfg.Role != RoleAdmin) {
		return "", TokenInfo{}, errors.New("seul le propriétaire ou un administrateur du groupe peut inviter")
	}
	if err := engine.refresh(ctx); err != nil {
		return "", TokenInfo{}, err
	}
	sitesText := SitesString(sites)
	if !ValidRole(role) || role == RoleOwner || !CanGrant(engine.cfg.Role, engine.cfg.Sites, role, sitesText) {
		return "", TokenInfo{}, errors.New("rôle ou sites non autorisés pour cette invitation")
	}
	token := NewJoinToken(engine.cfg.RelayURL, engine.cfg.Room)
	if engine.cfg.v2() {
		if kind == "" {
			kind = InstallClone
		}
		if kind == InstallBranch && engine.cfg.Role != RoleOwner {
			return "", TokenInfo{}, errors.New("seul le site principal (propriétaire du groupe) peut inviter un site succursale")
		}
		if kind == InstallBranch && !validBranchSites(sitesText) {
			return "", TokenInfo{}, errors.New("un site succursale doit nommer ses sites (jamais « tous les sites » ni SITE-01)")
		}
		if !CanGrantKind(engine.cfg.Role, engine.cfg.Sites, engine.cfg.Role == RoleOwner, role, sitesText, kind) {
			return "", TokenInfo{}, errors.New("type d'installation non autorisé pour cette invitation")
		}
		token.Kind = kind
	} else {
		kind = ""
	}
	sealed, err := SealGrant(engine.cfg.key(engine.epoch), engine.cfg.Room, token.TokenID, TokenGrant{MACSecret: token.MACSecret, Role: role, Sites: sitesText, Kind: kind})
	if err != nil {
		return "", TokenInfo{}, err
	}
	info := TokenInfo{
		ID: token.TokenID, SecretHash: token.SecretHash(), Role: role, Sites: sitesText,
		TTLSeconds: int64(ttl / time.Second), Sealed: sealed, SealedEpoch: engine.epoch, Kind: kind,
	}
	if maxUses > 0 {
		info.MaxUses = int64(maxUses)
	}
	created, err := engine.client.CreateToken(ctx, info)
	if err != nil {
		return "", TokenInfo{}, err
	}
	return token.String(), created, nil
}

// Members returns the room members as last verified (refreshing first).
func (engine *Engine) Members(ctx context.Context) ([]Member, error) {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if err := engine.refresh(ctx); err != nil && !errors.Is(err, errPending) {
		return nil, err
	}
	out := make([]Member, 0, len(engine.members))
	for _, member := range engine.members {
		if verified, ok := engine.roster.Members[member.Kid]; ok {
			member = verified
		} else if member.Status != StatusPending {
			member.Status = "unverified"
		}
		out = append(out, member)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].JoinedAt < out[j].JoinedAt })
	return out, nil
}

// Revoke removes a member and rotates the content key so it cannot read
// anything written afterwards.
func (engine *Engine) Revoke(ctx context.Context, kid string) error {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if kid == engine.identity.Kid() {
		return errors.New("une instance ne peut pas se révoquer elle-même")
	}
	if err := engine.refresh(ctx); err != nil {
		return err
	}
	for _, member := range engine.members {
		if member.Kid == kid && !CanRevoke(engine.cfg.Role, engine.cfg.Sites, member.Role, member.Sites) {
			return errors.New("révocation hors de votre rôle ou de vos sites")
		}
	}
	if err := engine.revokeMember(ctx, kid); err != nil {
		return err
	}
	if engine.cfg.v2() && !engine.keyMaster() {
		// Only the owner or an all-sites admin can rotate every domain; the
		// owner rotates when it sees the revocation.
		return nil
	}
	engine.cfg.RekeyPending = true
	if err := SaveConfig(engine.cfgPath, engine.cfg); err != nil {
		return err
	}
	if err := engine.rekey(ctx); err != nil {
		return fmt.Errorf("membre révoqué ; renouvellement de la clé en attente (nouvel essai automatique) : %w", err)
	}
	return nil
}

// revokeMember sends a signed revocation (no event by kid after the current
// head is valid) and records it locally, where it stays.
func (engine *Engine) revokeMember(ctx context.Context, kid string) error {
	ts := engine.now().UnixMilli()
	if err := engine.client.Revoke(ctx, kid, engine.head, ts); err != nil && !IsAPIError(err, "not_member") {
		return err
	}
	if engine.cfg.Revoked == nil {
		engine.cfg.Revoked = map[string]int64{}
	}
	if _, known := engine.cfg.Revoked[kid]; !known {
		engine.cfg.Revoked[kid] = engine.head
	}
	engine.cfg.noteRevokedAt(kid, ts)
	return SaveConfig(engine.cfgPath, engine.cfg)
}

func (engine *Engine) rekey(ctx context.Context) error {
	if err := engine.refresh(ctx); err != nil {
		return err
	}
	if engine.cfg.v2() {
		return engine.rekeyV2(ctx)
	}
	newEpoch := engine.epoch + 1
	key := NewContentKey()
	var wraps []KeyWrap
	for _, member := range engine.members {
		if member.Status != StatusActive {
			continue
		}
		if _, revoked := engine.cfg.Revoked[member.Kid]; revoked {
			// Never wrap a new key to a revoked member, even if the relay
			// still lists it as active.
			return fmt.Errorf("le relais présente le membre révoqué %s comme actif : rotation de clé refusée", member.Kid)
		}
		keys, ok := engine.roster.KeysOf(member.Kid)
		if !ok {
			return fmt.Errorf("membre %s non vérifiable : rotation de clé impossible", member.Kid)
		}
		wrap, sig, err := WrapFor(engine.identity, keys, engine.cfg.Room, newEpoch, key)
		if err != nil {
			return err
		}
		wraps = append(wraps, KeyWrap{Epoch: newEpoch, Kid: member.Kid, Wrap: wrap, Sig: sig})
	}
	// The key is stored only once the relay accepted it: if this process
	// stops in between, our own wrap on the relay restores it at refresh.
	if err := engine.client.Rekey(ctx, newEpoch, wraps); err != nil {
		return err
	}
	engine.cfg.setKey(newEpoch, key)
	engine.cfg.RekeyPending = false
	if err := SaveConfig(engine.cfgPath, engine.cfg); err != nil {
		return err
	}
	engine.epoch = newEpoch
	engine.noteEpoch(newEpoch)
	engine.setStatus(func(status *Status) { status.Epoch = newEpoch })
	return nil
}

// RelayHost returns the host of a relay URL, for display.
func RelayHost(relayURL string) string {
	host := strings.TrimPrefix(strings.TrimPrefix(relayURL, "https://"), "http://")
	return strings.TrimRight(host, "/")
}
