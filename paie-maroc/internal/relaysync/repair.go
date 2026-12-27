package relaysync

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// Anti-entropy rounds (see digest.go for the digests).
//
// Every poste publishes, from time to time and on reconnect, a summary of
// its digests (verify.ae_summary, broadcast signal): its chain position and,
// per domain and entity, the root keyed with the domain key. A poste at the
// same chain position, with nothing left to send, that finds a different
// root starts a round with that peer (directed signals, inner content
// sealed with the domain key):
//
//	request  (initiator → peer):  bucket hashes of the differing entities
//	reply    (peer → initiator):  the peer's records (key, clock, value hash)
//	                              of the differing buckets
//	final    (initiator → peer):  the initiator's records of those buckets
//
// Each side then compares, record by record, and queues only the records it
// holds that win under last-writer-wins (origin time, rank then kid), with
// their original times: normal changes that every member applies through
// the usual checks and clocks. A record edited outside the sync (same clock
// on both sides, different value) is settled deterministically: the copy
// still matching its recorded field hashes wins, then the higher rank, then
// the smaller kid; the winner sends it 1 ms later than its clock, which
// beats only that exact tie. A record held on one side only is sent unless
// the other side holds a newer delete (it then sends the delete).
//
// Older postes do not handle these signal kinds: the relay accepts them
// (verify.*) and an engine drops unhandled kinds after verification.

const (
	aeKindSummary = "verify.ae_summary"
	aeKindRequest = "verify.ae_request"
	aeKindReply   = "verify.ae_reply"
	aeKindFinal   = "verify.ae_final"
)

// aePartBudget bounds the plaintext of one sealed part (the signal limit is
// 16 KiB of ciphertext, base64 and the envelope included).
const aePartBudget = 8 << 10

// antiEntropyConfig tunes the rounds (relay cost: signals wake the room).
type antiEntropyConfig struct {
	Interval     time.Duration // minimum time between two summaries / two rounds started here
	Jitter       time.Duration // random extra time added to Interval
	ReconnectGap time.Duration // minimum time between two summaries sent on reconnect
	RoundTimeout time.Duration // a round not finished by then is dropped
	Cooldown     time.Duration // a record already sent with the same value is not sent again before
	CacheTTL     time.Duration // the digest is recomputed at least this often
	MaxEntries   int           // records listed per side and round
	MaxEmits     int           // changes queued per round
	MaxParts     int           // signals per step
	OnConnect    bool          // publish a summary on (re)connect
}

var defaultAntiEntropyConfig = antiEntropyConfig{
	Interval: 10 * time.Minute, Jitter: 3 * time.Minute, ReconnectGap: 2 * time.Minute,
	RoundTimeout: 2 * time.Minute, Cooldown: 6 * time.Hour, CacheTTL: 30 * time.Minute,
	MaxEntries: 1500, MaxEmits: 400, MaxParts: 24, OnConnect: true,
}

// Errors that end a round (logged, retried at the next interval).
var (
	errAEBusy     = errors.New("anti-entropie: un tour est déjà en cours")
	errAEOutbox   = errors.New("anti-entropie: des modifications locales attendent l'envoi")
	errAEPosition = errors.New("anti-entropie: positions de chaîne différentes")
)

// aeSummary is the payload of verify.ae_summary.
type aeSummary struct {
	V     int                          `json:"v"`
	Seq   int64                        `json:"s"`
	Epoch int64                        `json:"e"`
	Roots map[string]map[string]string `json:"d"` // domain → entity → keyed root
	// SV is the sender's schema version (absent from 0.5.33): the entities
	// added later are compared only when both sides digest them (aeComparable).
	SV int `json:"sv,omitempty"`
	// Levels: the roots at the field levels above the base one (level →
	// domain → entity → keyed root), only where they differ from Roots
	// (computed at aeBaseSV, what older postes hash). Absent before 0.5.35.
	Levels map[int]map[string]map[string]string `json:"l,omitempty"`
	// RG: each site's renumber generation (« Réordonner les matricules »),
	// absent when none. Two postes on different generations of a site
	// never repair it from each other: the same matricule may name another
	// person on each side until both applied the renumber.
	RG map[string]string `json:"rg,omitempty"`
}

// renumberHeads returns this poste's renumber generation per site.
func (ae *antiEntropy) renumberHeads(ctx context.Context) map[string]string {
	if ae.engine == nil {
		return nil
	}
	state, ok := ae.engine.state.(RenumberHeadsState)
	if !ok {
		return nil
	}
	heads, err := state.RenumberHeads(ctx)
	if err != nil {
		return nil
	}
	return heads
}

// sameRenumberGeneration reports whether both sides are on the same
// renumber generation of a domain (always true for the common domain).
func sameRenumberGeneration(ours, theirs map[string]string, domain string) bool {
	site := normalizeSite(domain)
	return ours[site] == theirs[site]
}

// remoteRoot is the peer's root of an entity at a field level.
func (summary aeSummary) remoteRoot(level int, domain, entity string) string {
	if level > aeBaseSV {
		if root, ok := summary.Levels[level][domain][entity]; ok {
			return root
		}
	}
	return summary.Roots[domain][entity]
}

// aeEnvelope is the payload of a round signal; Box is sealed with the key
// of Domain ("" with no box: nothing differs).
type aeEnvelope struct {
	V      int    `json:"v"`
	Round  string `json:"r"`
	Part   int    `json:"p"`
	Parts  int    `json:"n"`
	Seq    int64  `json:"s"`
	Epoch  int64  `json:"e"`
	Domain string `json:"d,omitempty"`
	Box    string `json:"b,omitempty"`
	// SV is the sender's schema version (absent before 0.5.35): the field
	// level of a request's bucket vectors (aeFieldLevel).
	SV int `json:"sv,omitempty"`
}

// aeEntry is one record in a reply or final manifest.
type aeEntry struct {
	K string `json:"k"`
	A int64  `json:"a,omitempty"`
	R int    `json:"r,omitempty"`
	I string `json:"i,omitempty"`
	H string `json:"h"`
	X bool   `json:"x,omitempty"` // not consistent with its field clocks
}

func (entry aeEntry) clock() aeClock { return aeClock{At: entry.A, Rank: entry.R, Kid: entry.I} }

// aeManifest lists the records of some buckets of one entity.
type aeManifest struct {
	Buckets []int     `json:"b"`
	Entries []aeEntry `json:"e,omitempty"`
}

// aeRound is the round in flight.
type aeRound struct {
	id        string
	peer      string
	initiator bool
	started   time.Time
	await     string // the signal kind expected next
	parts     map[int]aeEnvelope
	// pairs: what the initiator asked for (domain → entities).
	pairs map[string][]string
	// buckets: the differing buckets (domain → entity → buckets).
	buckets map[string]map[string][]int
	digest  *digestSet
}

// antiEntropy runs the rounds of one engine.
type antiEntropy struct {
	engine *Engine
	source digestSource

	mu          sync.Mutex
	cfg         antiEntropyConfig
	round       *aeRound
	lastRound   time.Time
	lastSummary time.Time
	nextSummary time.Time
	emitted     map[string]time.Time

	digestMu sync.Mutex
	digests  map[int]*digestSet // field level → digest, one chain position

	ticking atomic.Bool
	// onRoundEnd (tests) is called when a round ends (nil error: completed).
	onRoundEnd func(id string, initiator bool, err error)
	// legacy (tests) makes this poste speak as a 0.5.33 poste: digest wire
	// version 1, no SV in its summary, only the first digest's entities.
	legacy bool
	// announce (tests) makes this poste announce an older schema version
	// (3: a 0.5.34 poste): no field-level roots, base-level digests only.
	announce int
}

// legacyDigestVersion is the digest wire version of 0.5.33 postes.
const legacyDigestVersion = 1

// wire is the digest wire version this poste speaks.
func (ae *antiEntropy) wire() int {
	if ae.legacy {
		return legacyDigestVersion
	}
	return digestVersion
}

// schemaVersion is the schema version this poste announces (0: none, 0.5.33).
func (ae *antiEntropy) schemaVersion() int {
	if ae.legacy {
		return 0
	}
	if ae.announce > 0 {
		return ae.announce
	}
	return SchemaVersion
}

var antiEntropies sync.Map // *Engine → *antiEntropy

// antiEntropy returns the engine's anti-entropy (nil when its state store
// cannot list its records), registering its signal handlers once.
func (engine *Engine) antiEntropy() *antiEntropy {
	if found, ok := antiEntropies.Load(engine); ok {
		return found.(*antiEntropy)
	}
	source, ok := engine.state.(digestSource)
	if !ok {
		return nil
	}
	created := &antiEntropy{engine: engine, source: source, cfg: defaultAntiEntropyConfig, emitted: map[string]time.Time{}}
	actual, loaded := antiEntropies.LoadOrStore(engine, created)
	ae := actual.(*antiEntropy)
	if !loaded {
		engine.HandleSignal(aeKindSummary, ae.onSummary)
		engine.HandleSignal(aeKindRequest, ae.onPart)
		engine.HandleSignal(aeKindReply, ae.onPart)
		engine.HandleSignal(aeKindFinal, ae.onPart)
	}
	return ae
}

// antiEntropyConnected is called once a session is up and caught up.
func (engine *Engine) antiEntropyConnected(ctx context.Context) {
	ae := engine.antiEntropy()
	if ae == nil {
		return
	}
	ae.mu.Lock()
	due := ae.cfg.OnConnect && ae.engine.now().Sub(ae.lastSummary) >= ae.cfg.ReconnectGap
	ae.mu.Unlock()
	if due {
		ae.spawn(ctx)
	}
}

// antiEntropyTick is called after each periodic sync of a session.
func (engine *Engine) antiEntropyTick(ctx context.Context) {
	ae := engine.antiEntropy()
	if ae == nil {
		return
	}
	ae.mu.Lock()
	due := !ae.engine.now().Before(ae.nextSummary)
	ae.mu.Unlock()
	if due {
		ae.spawn(ctx)
	}
}

// spawn publishes a summary in the background (one at a time).
func (ae *antiEntropy) spawn(ctx context.Context) {
	if !ae.ticking.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer ae.ticking.Store(false)
		if err := ae.publishSummary(ctx); err != nil && !errors.Is(err, errAEOutbox) && !errors.Is(err, errAEBusy) {
			ae.engine.logf("relaysync: anti-entropie: résumé non publié: %v", err)
		}
	}()
}

func (ae *antiEntropy) setConfig(cfg antiEntropyConfig) {
	ae.mu.Lock()
	defer ae.mu.Unlock()
	ae.cfg = cfg
}

func (ae *antiEntropy) config() antiEntropyConfig {
	ae.mu.Lock()
	defer ae.mu.Unlock()
	return ae.cfg
}

// ---------------------------------------------------------------- view

// aeView is what a round needs from the engine, read once.
type aeView struct {
	active    bool
	connected bool
	room      string
	seq       int64
	epoch     int64
	v2        bool
	self      Member
	keys      func(epoch int64, domain string) []byte
}

func (ae *antiEntropy) view(ctx context.Context) (aeView, error) {
	engine := ae.engine
	engine.statusMu.RLock()
	status := engine.status
	engine.statusMu.RUnlock()
	engine.mu.Lock()
	view := aeView{
		active: engine.cfg.Status == StatusActive, connected: status.Connected, room: engine.cfg.Room,
		v2: engine.cfg.v2(), epoch: engine.cfg.maxEpoch(),
		self: Member{Kid: engine.identity.Kid(), Role: engine.cfg.Role, Sites: engine.cfg.Sites, Kind: status.Kind, Status: engine.cfg.Status},
	}
	engine.mu.Unlock()
	if view.self.Role == "" {
		view.self.Role = status.Role
	}
	view.keys = func(epoch int64, domain string) []byte {
		engine.mu.Lock()
		defer engine.mu.Unlock()
		if engine.cfg.v2() {
			return engine.cfg.domainKey(epoch, domain)
		}
		return engine.cfg.key(epoch)
	}
	seq, _, _, err := engine.state.RelayCursor(ctx, view.room)
	if err != nil {
		return view, err
	}
	view.seq = seq
	return view, nil
}

// covers reports whether this poste holds a domain.
func (view aeView) covers(domain string) bool {
	return domain != "" && domain != DomainAll && ClaimCoversDomain(view.self.Sites, domain)
}

// member returns an active member of the roster.
func (ae *antiEntropy) member(kid string) (Member, bool) {
	ae.engine.mu.Lock()
	defer ae.engine.mu.Unlock()
	member, ok := ae.engine.roster.Members[kid]
	if _, revoked := ae.engine.cfg.Revoked[kid]; revoked || !ok || member.Status != StatusActive {
		return Member{}, false
	}
	return member, true
}

// idle checks that nothing waits to be sent here.
func (ae *antiEntropy) idle(ctx context.Context, view aeView) error {
	count, err := ae.engine.state.CountRelayOutbox(ctx, view.room)
	if err != nil {
		return err
	}
	if count > 0 {
		return errAEOutbox
	}
	return nil
}

// currentDigests returns the digests at every field level this poste
// knows, at the view's chain position (one walk of the records).
func (ae *antiEntropy) currentDigests(ctx context.Context, view aeView) (map[int]*digestSet, error) {
	ae.digestMu.Lock()
	defer ae.digestMu.Unlock()
	now := ae.engine.now()
	if base := ae.digests[aeBaseSV]; base != nil && base.seq == view.seq && now.Sub(base.computed) < ae.config().CacheTTL {
		return ae.digests, nil
	}
	digests, err := computeDigests(ctx, ae.source, view.seq, view.covers, now, aeLevels(ae.schemaVersion()))
	if err != nil {
		return nil, err
	}
	ae.digests = digests
	return digests, nil
}

// currentDigest returns the digest at a field level.
func (ae *antiEntropy) currentDigest(ctx context.Context, view aeView, level int) (*digestSet, error) {
	digests, err := ae.currentDigests(ctx, view)
	if err != nil {
		return nil, err
	}
	if digest := digests[level]; digest != nil {
		return digest, nil
	}
	return nil, fmt.Errorf("anti-entropie: niveau de champs %d inconnu", level)
}

// forgetDigest drops the cached digests (after a repair).
func (ae *antiEntropy) forgetDigest() {
	ae.digestMu.Lock()
	ae.digests = nil
	ae.digestMu.Unlock()
}

// ---------------------------------------------------------------- summary

// publishSummary broadcasts this poste's digest roots.
func (ae *antiEntropy) publishSummary(ctx context.Context) error {
	view, err := ae.view(ctx)
	if err != nil {
		return err
	}
	if !view.active || !view.connected {
		return nil
	}
	ae.mu.Lock()
	cfg := ae.cfg
	busy := ae.round != nil && ae.engine.now().Sub(ae.round.started) < cfg.RoundTimeout
	ae.lastSummary = ae.engine.now()
	ae.nextSummary = ae.lastSummary.Add(cfg.Interval + jitter(cfg.Jitter))
	ae.mu.Unlock()
	if busy {
		return errAEBusy
	}
	if err := ae.idle(ctx, view); err != nil {
		return err
	}
	summary, err := ae.summary(ctx, view)
	if err != nil {
		return err
	}
	return ae.engine.SendSignal(ctx, SignalToAll, aeKindSummary, summary)
}

// summary builds this poste's summary at the view's chain position.
func (ae *antiEntropy) summary(ctx context.Context, view aeView) (aeSummary, error) {
	digests, err := ae.currentDigests(ctx, view)
	if err != nil {
		return aeSummary{}, err
	}
	digest := digests[aeBaseSV]
	summary := aeSummary{V: ae.wire(), SV: ae.schemaVersion(), Seq: view.seq, Epoch: view.epoch, Roots: map[string]map[string]string{},
		RG: ae.renumberHeads(ctx)}
	for _, domain := range sortedKeys(digest.tree) {
		key := view.keys(view.epoch, domain)
		if key == nil {
			continue
		}
		roots := map[string]string{}
		for entity, entityDigest := range digest.tree[domain] {
			if !aeComparable(entity, ae.schemaVersion()) {
				continue
			}
			roots[entity] = rootMAC(uint64(ae.wire()), key, domain, entity, entityDigest.root)
			// The higher field levels, where they differ from the base.
			for _, level := range aeLevels(ae.schemaVersion())[1:] {
				higher := digests[level].entity(domain, entity)
				if higher.root == entityDigest.root {
					continue
				}
				if summary.Levels == nil {
					summary.Levels = map[int]map[string]map[string]string{}
				}
				if summary.Levels[level] == nil {
					summary.Levels[level] = map[string]map[string]string{}
				}
				if summary.Levels[level][domain] == nil {
					summary.Levels[level][domain] = map[string]string{}
				}
				summary.Levels[level][domain][entity] = rootMAC(uint64(ae.wire()), key, domain, entity, higher.root)
			}
		}
		summary.Roots[domain] = roots
	}
	return summary, nil
}

// onSummary compares a peer's summary and starts a round on a mismatch.
func (ae *antiEntropy) onSummary(ctx context.Context, signal ReceivedSignal) {
	var summary aeSummary
	if json.Unmarshal(signal.Payload, &summary) != nil || summary.V != ae.wire() {
		return // another digest version: never compared
	}
	cfg := ae.config()
	ctx, cancel := context.WithTimeout(ctx, cfg.RoundTimeout)
	defer cancel()
	if err := ae.startRound(ctx, signal.From, summary); err != nil && !errors.Is(err, errAEBusy) &&
		!errors.Is(err, errAEOutbox) && !errors.Is(err, errAEPosition) {
		ae.engine.logf("relaysync: anti-entropie avec %s: %v", signal.From, err)
	}
}

// startRound compares a summary and, on a mismatch, sends the request.
func (ae *antiEntropy) startRound(ctx context.Context, peerKid string, summary aeSummary) error {
	view, err := ae.view(ctx)
	if err != nil {
		return err
	}
	peer, ok := ae.member(peerKid)
	if !view.active || !ok {
		return nil
	}
	if summary.Seq != view.seq {
		return errAEPosition // events still in flight on one side: not a drift
	}
	if err := ae.idle(ctx, view); err != nil {
		return err
	}
	ae.mu.Lock()
	now := ae.engine.now()
	if ae.round != nil && now.Sub(ae.round.started) < ae.cfg.RoundTimeout {
		ae.mu.Unlock()
		return errAEBusy
	}
	if !ae.lastRound.IsZero() && now.Sub(ae.lastRound) < ae.cfg.Interval {
		ae.mu.Unlock()
		return errAEBusy
	}
	round := &aeRound{id: B64(randomBytes(12)), peer: peerKid, initiator: true, started: now, await: aeKindReply,
		parts: map[int]aeEnvelope{}, pairs: map[string][]string{}}
	ae.round, ae.lastRound = round, now
	ae.mu.Unlock()
	ae.expireLater(round, ae.config().RoundTimeout)
	// Compared at the older side's field level: a field the peer drops on
	// apply is never compared with it (no endless repair).
	digest, err := ae.currentDigest(ctx, view, aeFieldLevel(summary.SV, ae.schemaVersion()))
	if err != nil {
		ae.endRound(round, err)
		return err
	}
	round.digest = digest
	// Domains both sides hold, whose roots differ (compared keyed with the
	// domain key: a domain whose key is missing here is skipped).
	heads := ae.renumberHeads(ctx)
	for domain := range unionDomains(digest, summary) {
		if !view.covers(domain) || !ClaimCoversDomain(peer.Sites, domain) {
			continue
		}
		if !sameRenumberGeneration(heads, summary.RG, domain) {
			ae.engine.logf("relaysync: réparation du domaine %s différée : renumérotation des matricules pas encore appliquée des deux côtés", domain)
			continue
		}
		key := view.keys(summary.Epoch, domain)
		if key == nil {
			continue
		}
		remote := summary.Roots[domain]
		level := digest.level
		// Entities both sides digest: an older peer (0.5.33) is compared on
		// the first digest's entities only, as it compares itself.
		sv := min(summary.SV, ae.schemaVersion())
		entities := map[string]bool{}
		for entity := range digest.tree[domain] {
			if aeComparable(entity, sv) {
				entities[entity] = true
			}
		}
		for entity := range remote {
			if aeEntityKind[entity] != "" && aeComparable(entity, sv) {
				entities[entity] = true
			}
		}
		for _, entity := range sortedKeys(entities) {
			if rootMAC(uint64(ae.wire()), key, domain, entity, digest.entity(domain, entity).root) != summary.remoteRoot(level, domain, entity) {
				round.pairs[domain] = append(round.pairs[domain], entity)
			}
		}
	}
	if len(round.pairs) == 0 {
		ae.endRound(round, nil)
		ae.mu.Lock()
		ae.lastRound = time.Time{} // nothing compared differently: not a round
		ae.mu.Unlock()
		return nil
	}
	var parts []aePart
	for _, domain := range sortedKeys(round.pairs) {
		vectors := map[string]string{}
		for _, entity := range round.pairs[domain] {
			vectors[entity] = digest.entity(domain, entity).bucketVector()
			if len(vectors) == 3 { // ~2.7 KB each
				parts = append(parts, aePart{domain: domain, inner: vectors})
				vectors = map[string]string{}
			}
		}
		if len(vectors) > 0 {
			parts = append(parts, aePart{domain: domain, inner: vectors})
		}
	}
	ae.engine.logf("relaysync: anti-entropie: écart avec %s (%d domaine(s)), tour %s", peerKid, len(round.pairs), round.id)
	if err := ae.sendParts(ctx, view, round, peerKid, aeKindRequest, summary.Epoch, parts); err != nil {
		ae.endRound(round, err)
		return err
	}
	return nil
}

// ---------------------------------------------------------------- parts

// aePart is one sealed part before sending.
type aePart struct {
	domain string
	inner  any
}

// sendParts seals and sends the parts of one step.
func (ae *antiEntropy) sendParts(ctx context.Context, view aeView, round *aeRound, to, kind string, epoch int64, parts []aePart) error {
	if len(parts) == 0 {
		parts = []aePart{{}} // nothing differs: one empty part ends the round
	}
	if max := ae.config().MaxParts; len(parts) > max {
		parts = parts[:max]
	}
	for i, part := range parts {
		envelope := aeEnvelope{V: ae.wire(), Round: round.id, Part: i, Parts: len(parts), Seq: view.seq, Epoch: epoch, Domain: part.domain,
			SV: ae.schemaVersion()}
		if part.domain != "" {
			key := view.keys(epoch, part.domain)
			if key == nil {
				return fmt.Errorf("clé du domaine %s indisponible", part.domain)
			}
			plaintext, err := json.Marshal(part.inner)
			if err != nil {
				return err
			}
			sealed, err := Seal(key, plaintext, aeAAD(view.room, round.id, kind, part.domain, i))
			if err != nil {
				return err
			}
			envelope.Box = B64(sealed)
		}
		if err := ae.engine.SendSignal(ctx, to, kind, envelope); err != nil {
			return err
		}
	}
	return nil
}

func aeAAD(room, round, kind, domain string, part int) []byte {
	return []byte(lines("PAIE-AE-v1", room, round, kind, domain, itoa(int64(part))))
}

// openPart opens a part's box (nil inner when the part is empty).
func openPart(view aeView, envelope aeEnvelope, kind string, inner any) error {
	if envelope.Domain == "" {
		return nil
	}
	key := view.keys(envelope.Epoch, envelope.Domain)
	if key == nil {
		return fmt.Errorf("clé du domaine %s indisponible", envelope.Domain)
	}
	sealed, err := UnB64(envelope.Box)
	if err != nil {
		return err
	}
	plaintext, err := Open(key, sealed, aeAAD(view.room, envelope.Round, kind, envelope.Domain, envelope.Part))
	if err != nil {
		return errors.New("partie d'anti-entropie illisible")
	}
	return json.Unmarshal(plaintext, inner)
}

// onPart collects the parts of a request, reply or final; the last part
// runs the step.
func (ae *antiEntropy) onPart(ctx context.Context, signal ReceivedSignal) {
	var envelope aeEnvelope
	if json.Unmarshal(signal.Payload, &envelope) != nil || envelope.V != ae.wire() ||
		envelope.Parts <= 0 || envelope.Part < 0 || envelope.Part >= envelope.Parts || envelope.Parts > 256 {
		return
	}
	cfg := ae.config()
	ctx, cancel := context.WithTimeout(ctx, cfg.RoundTimeout)
	defer cancel()
	ae.mu.Lock()
	now := ae.engine.now()
	round := ae.round
	if round != nil && now.Sub(round.started) >= cfg.RoundTimeout {
		ae.mu.Unlock()
		ae.endRound(round, errors.New("délai dépassé"))
		ae.mu.Lock()
		round = ae.round
	}
	if signal.Kind == aeKindRequest && round == nil {
		// A peer starts a round with this poste.
		round = &aeRound{id: envelope.Round, peer: signal.From, started: now, await: aeKindRequest, parts: map[int]aeEnvelope{}}
		ae.round = round
		ae.expireLater(round, cfg.RoundTimeout)
	}
	if round == nil || round.id != envelope.Round || round.peer != signal.From || round.await != signal.Kind {
		ae.mu.Unlock()
		return // not the round in flight (busy, late or foreign): ignored
	}
	round.parts[envelope.Part] = envelope
	if len(round.parts) < envelope.Parts {
		ae.mu.Unlock()
		return
	}
	parts := make([]aeEnvelope, 0, len(round.parts))
	for i := 0; i < envelope.Parts; i++ {
		part, ok := round.parts[i]
		if !ok {
			ae.mu.Unlock()
			return
		}
		parts = append(parts, part)
	}
	round.parts = map[int]aeEnvelope{}
	round.await = "" // running: later duplicates are ignored
	ae.mu.Unlock()
	var err error
	switch signal.Kind {
	case aeKindRequest:
		err = ae.answerRequest(ctx, round, parts)
	case aeKindReply:
		err = ae.handleReply(ctx, round, parts)
	case aeKindFinal:
		err = ae.handleFinal(ctx, round, parts)
	}
	if err != nil {
		ae.endRound(round, err)
	}
}

// errAETimeout ends a round the peer did not finish in time (lost
// signals, a disconnect): nothing was queued for it.
var errAETimeout = errors.New("anti-entropie: délai du tour dépassé")

// expireLater drops the round once its time is over.
// ae.mu may be held by the caller.
func (ae *antiEntropy) expireLater(round *aeRound, timeout time.Duration) {
	time.AfterFunc(timeout, func() {
		ae.mu.Lock()
		current := ae.round == round
		ae.mu.Unlock()
		if current {
			ae.endRound(round, errAETimeout)
		}
	})
}

// endRound drops a round (nil error: completed).
func (ae *antiEntropy) endRound(round *aeRound, err error) {
	ae.mu.Lock()
	if ae.round == round {
		ae.round = nil
	}
	hook := ae.onRoundEnd
	ae.mu.Unlock()
	if err != nil && !errors.Is(err, errAEOutbox) && !errors.Is(err, errAEPosition) && !errors.Is(err, errAEBusy) {
		ae.engine.logf("relaysync: anti-entropie: tour %s interrompu: %v", round.id, err)
	}
	if hook != nil {
		hook(round.id, round.initiator, err)
	}
}

// checkDomain refuses a domain either side does not hold.
func checkDomain(view aeView, peer Member, domain string) error {
	if !view.covers(domain) || !ClaimCoversDomain(peer.Sites, domain) {
		return fmt.Errorf("domaine %q hors du périmètre", domain)
	}
	return nil
}

// answerRequest compares the initiator's buckets and replies with this
// poste's records of the differing buckets.
func (ae *antiEntropy) answerRequest(ctx context.Context, round *aeRound, parts []aeEnvelope) error {
	view, err := ae.view(ctx)
	if err != nil {
		return err
	}
	peer, ok := ae.member(round.peer)
	if !view.active || !ok {
		return errors.New("membre inconnu ou inactif")
	}
	if parts[0].Seq != view.seq {
		return errAEPosition
	}
	if err := ae.idle(ctx, view); err != nil {
		return err
	}
	// The initiator's vectors are at the older side's field level.
	digest, err := ae.currentDigest(ctx, view, aeFieldLevel(parts[0].SV, ae.schemaVersion()))
	if err != nil {
		return err
	}
	round.digest = digest
	round.buckets = map[string]map[string][]int{}
	epoch := parts[0].Epoch
	for _, part := range parts {
		if part.Domain == "" {
			continue
		}
		if err := checkDomain(view, peer, part.Domain); err != nil {
			return err
		}
		var vectors map[string]string
		if err := openPart(view, part, aeKindRequest, &vectors); err != nil {
			return err
		}
		for entity, vector := range vectors {
			if aeEntityKind[entity] == "" {
				continue
			}
			buckets, ok := digest.entity(part.Domain, entity).differingBuckets(vector)
			if !ok {
				return errors.New("empreintes de seaux mal formées")
			}
			if len(buckets) > 0 {
				if round.buckets[part.Domain] == nil {
					round.buckets[part.Domain] = map[string][]int{}
				}
				round.buckets[part.Domain][entity] = buckets
			}
		}
	}
	manifests, err := ae.buildManifests(ctx, round)
	if err != nil {
		return err
	}
	ae.mu.Lock()
	if ae.round == round {
		round.await = aeKindFinal
	}
	ae.mu.Unlock()
	if err := ae.sendParts(ctx, view, round, round.peer, aeKindReply, epoch, manifests); err != nil {
		return err
	}
	if len(round.buckets) == 0 {
		ae.endRound(round, nil)
	}
	return nil
}

// handleReply reconciles with the peer's records and sends this poste's.
func (ae *antiEntropy) handleReply(ctx context.Context, round *aeRound, parts []aeEnvelope) error {
	view, err := ae.view(ctx)
	if err != nil {
		return err
	}
	peer, ok := ae.member(round.peer)
	if !view.active || !ok {
		return errors.New("membre inconnu ou inactif")
	}
	remote, err := ae.readManifests(view, peer, parts, aeKindReply, round.pairs)
	if err != nil {
		return err
	}
	round.buckets = map[string]map[string][]int{}
	for domain, entities := range remote {
		for entity, manifest := range entities {
			round.buckets[domain] = mapPut(round.buckets[domain], entity, manifest.Buckets)
		}
	}
	if len(round.buckets) == 0 {
		ae.endRound(round, nil)
		return nil
	}
	if err := ae.reconcile(ctx, view, peer, round, remote); err != nil {
		return err
	}
	manifests, err := ae.buildManifests(ctx, round)
	if err != nil {
		return err
	}
	if err := ae.sendParts(ctx, view, round, round.peer, aeKindFinal, parts[0].Epoch, manifests); err != nil {
		return err
	}
	ae.endRound(round, nil)
	return nil
}

// handleFinal reconciles with the initiator's records.
func (ae *antiEntropy) handleFinal(ctx context.Context, round *aeRound, parts []aeEnvelope) error {
	view, err := ae.view(ctx)
	if err != nil {
		return err
	}
	peer, ok := ae.member(round.peer)
	if !view.active || !ok {
		return errors.New("membre inconnu ou inactif")
	}
	allowed := map[string][]string{}
	for domain, entities := range round.buckets {
		for entity := range entities {
			allowed[domain] = append(allowed[domain], entity)
		}
	}
	remote, err := ae.readManifests(view, peer, parts, aeKindFinal, allowed)
	if err != nil {
		return err
	}
	// Only the buckets this poste listed are compared.
	for domain, entities := range remote {
		for entity, manifest := range entities {
			manifest.Buckets = round.buckets[domain][entity]
			entities[entity] = manifest
		}
	}
	for domain, entities := range round.buckets {
		for entity, buckets := range entities {
			if _, ok := remote[domain][entity]; !ok {
				if remote[domain] == nil {
					remote[domain] = map[string]aeManifest{}
				}
				remote[domain][entity] = aeManifest{Buckets: buckets}
			}
		}
	}
	if err := ae.reconcile(ctx, view, peer, round, remote); err != nil {
		return err
	}
	ae.endRound(round, nil)
	return nil
}

func mapPut(m map[string][]int, key string, value []int) map[string][]int {
	if m == nil {
		m = map[string][]int{}
	}
	m[key] = value
	return m
}

// readManifests opens the manifest parts, restricted to the allowed pairs.
func (ae *antiEntropy) readManifests(view aeView, peer Member, parts []aeEnvelope, kind string, allowed map[string][]string) (map[string]map[string]aeManifest, error) {
	out := map[string]map[string]aeManifest{}
	for _, part := range parts {
		if part.Domain == "" {
			continue
		}
		if err := checkDomain(view, peer, part.Domain); err != nil {
			return nil, err
		}
		var manifests map[string]aeManifest
		if err := openPart(view, part, kind, &manifests); err != nil {
			return nil, err
		}
		for entity, manifest := range manifests {
			if !slices.Contains(allowed[part.Domain], entity) {
				continue
			}
			if out[part.Domain] == nil {
				out[part.Domain] = map[string]aeManifest{}
			}
			merged := out[part.Domain][entity]
			for _, bucket := range manifest.Buckets {
				if bucket >= 0 && bucket < digestBuckets && !slices.Contains(merged.Buckets, bucket) {
					merged.Buckets = append(merged.Buckets, bucket)
				}
			}
			merged.Entries = append(merged.Entries, manifest.Entries...)
			out[part.Domain][entity] = merged
		}
	}
	return out, nil
}

// buildManifests lists this poste's records of the round's buckets (with
// their clocks, read under the edit gate), packed into parts.
func (ae *antiEntropy) buildManifests(ctx context.Context, round *aeRound) ([]aePart, error) {
	cfg := ae.config()
	release := ae.engine.gate.beginEdit()
	defer release()
	cache := newRecordCache()
	cache.level = round.digest.level
	var parts []aePart
	total := 0
	for _, domain := range sortedKeys(round.buckets) {
		current := map[string]aeManifest{}
		size := 0
		flush := func() {
			if len(current) > 0 {
				parts = append(parts, aePart{domain: domain, inner: current})
				current, size = map[string]aeManifest{}, 0
			}
		}
		for _, entity := range sortedKeys(round.buckets[domain]) {
			buckets := round.buckets[domain][entity]
			digest := round.digest.entity(domain, entity)
			kept := buckets[:0:0]
			for _, bucket := range buckets {
				if total >= cfg.MaxEntries {
					break // size cap: the other buckets wait for the next round
				}
				var entries []aeEntry
				for _, item := range digest.buckets[bucket] {
					record, found, err := ae.source.loadRecord(ctx, cache, item.key)
					if err != nil {
						return nil, err
					}
					if !found || record.domain != domain {
						continue
					}
					entries = append(entries, aeEntry{K: record.key, A: record.clock.At, R: record.clock.Rank, I: record.clock.Kid,
						H: B64(record.hash[:]), X: !record.consistent})
				}
				total += len(entries)
				kept = append(kept, bucket)
				for start := 0; start == 0 || start < len(entries); start += 64 {
					chunk := entries[start:min(start+64, len(entries))]
					manifest := current[entity]
					manifest.Buckets = append(manifest.Buckets, bucket)
					manifest.Entries = append(manifest.Entries, chunk...)
					current[entity] = manifest
					size += 16 + len(chunk)*110
					if size >= aePartBudget {
						flush()
					}
				}
			}
			round.buckets[domain][entity] = kept
		}
		flush()
	}
	return parts, nil
}

// ---------------------------------------------------------------- reconcile

// aeWinsTie settles a record whose two copies share a clock but differ:
// the copy consistent with its field clocks, then the higher rank (lower
// number), then the smaller kid.
func aeWinsTie(self Member, selfConsistent bool, peer Member, peerConsistent bool) bool {
	if selfConsistent != peerConsistent {
		return selfConsistent
	}
	selfRank, peerRank := WriterRank(self.Kind, self.Role), WriterRank(peer.Kind, peer.Role)
	if selfRank != peerRank {
		return selfRank < peerRank
	}
	return self.Kid < peer.Kid
}

// multiClock: records whose parts carry their own clocks (fields, cells):
// both sides send them and each receiver keeps the newest part.
func multiClock(entity string) bool {
	return entity == aeNavette || FieldMerged(aeEntityKind[entity])
}

// bumped returns changes 1 ms later than their clocks (fields included).
func bumped(changes []Change) []Change {
	out := make([]Change, len(changes))
	for i, change := range changes {
		change.At++
		if change.Fields != nil {
			fields := make(map[string]int64, len(change.Fields))
			for field, at := range change.Fields {
				fields[field] = at + 1
			}
			change.Fields = fields
		}
		out[i] = change
	}
	return out
}

// aeDecision is what this poste sends for one record.
type aeDecision struct {
	changes []Change
	reason  string
}

// decide compares one record held here (or not) with the peer's entry.
func decide(self, peer Member, entity, domain string, local *digestRecord, tomb *aeClock, remote *aeEntry) aeDecision {
	switch {
	case local != nil && remote != nil:
		if B64(local.hash[:]) == remote.H {
			return aeDecision{}
		}
		theirs := remote.clock()
		if local.clock == theirs {
			if aeWinsTie(self, local.consistent, peer, !remote.X) {
				return aeDecision{changes: bumped(local.changes), reason: "écart à horloge égale"}
			}
			return aeDecision{}
		}
		if multiClock(entity) {
			return aeDecision{changes: local.changes, reason: "champs plus récents possibles"}
		}
		if !local.clock.Beats(theirs) {
			return aeDecision{}
		}
		if !authorClock(self, local.clock.At).Beats(theirs) {
			return aeDecision{changes: bumped(local.changes), reason: "plus récent (égalité d'heure)"}
		}
		return aeDecision{changes: local.changes, reason: "plus récent"}
	case local != nil:
		return aeDecision{changes: local.changes, reason: "absent chez le pair"}
	case remote != nil && tomb != nil:
		theirs := remote.clock()
		if !tomb.Beats(theirs) {
			return aeDecision{}
		}
		change, ok := absentChange(remote.K, domain)
		if !ok {
			return aeDecision{}
		}
		change.At = max(tomb.At, 1)
		if !authorClock(self, change.At).Beats(theirs) {
			change.At = theirs.At + 1
		}
		return aeDecision{changes: []Change{change}, reason: "supprimé ici plus récemment"}
	}
	return aeDecision{}
}

// reconcile decides, record by record, what this poste sends, and queues it.
func (ae *antiEntropy) reconcile(ctx context.Context, view aeView, peer Member, round *aeRound, remote map[string]map[string]aeManifest) error {
	cfg := ae.config()
	release := ae.engine.gate.beginEdit()
	defer release()
	cache := newRecordCache()
	cache.level = round.digest.level
	var queue []Change
	var notes []string
	now := ae.engine.now()
	for _, domain := range sortedKeys(remote) {
		for _, entity := range sortedKeys(remote[domain]) {
			manifest := remote[domain][entity]
			theirs := map[string]*aeEntry{}
			for i := range manifest.Entries {
				entry := &manifest.Entries[i]
				if entityOfKey(entry.K) == entity && slices.Contains(manifest.Buckets, bucketOf(entry.K)) {
					theirs[entry.K] = entry
				}
			}
			keys := map[string]bool{}
			for key := range theirs {
				keys[key] = true
			}
			digest := round.digest.entity(domain, entity)
			for _, bucket := range manifest.Buckets {
				for _, item := range digest.buckets[bucket] {
					keys[item.key] = true
				}
			}
			for _, key := range sortedKeys(keys) {
				record, found, err := ae.source.loadRecord(ctx, cache, key)
				if err != nil {
					return err // a read error is never « not held »
				}
				var local *digestRecord
				if found && record.domain == domain {
					local = &record
				}
				var tomb *aeClock
				if local == nil && theirs[key] != nil {
					if found && entity == aeEmployee && record.domain != domain {
						// Moved to another site here: its newest clock stands
						// for the delete of the copy left on this domain.
						tomb = &record.clock
					} else if clock, deleted, err := ae.source.tombstone(ctx, key); err != nil {
						return err
					} else if deleted {
						tomb = &clock
					}
				}
				decision := decide(view.self, peer, entity, domain, local, tomb, theirs[key])
				if len(decision.changes) == 0 {
					continue
				}
				mark := key
				if local != nil {
					mark += "|" + hex.EncodeToString(local.hash[:])
				}
				if sent, ok := ae.emittedAt(mark); ok && now.Sub(sent) < cfg.Cooldown {
					ae.engine.logf("relaysync: anti-entropie: %s ne converge pas (déjà envoyé le %s), ignoré", key, sent.UTC().Format(time.RFC3339))
					continue
				}
				if len(queue)+len(decision.changes) > cfg.MaxEmits {
					notes = append(notes, "plafond atteint")
					break
				}
				queue = append(queue, decision.changes...)
				ae.markEmitted(mark, now)
				notes = append(notes, key+": "+decision.reason)
			}
		}
	}
	if len(queue) == 0 {
		return nil
	}
	if err := ae.enqueue(ctx, view, queue); err != nil {
		return err
	}
	ae.engine.logf("relaysync: anti-entropie: %d modification(s) renvoyée(s) à %s: %v", len(queue), peer.Kid, notes)
	ae.forgetDigest()
	return nil
}

func (ae *antiEntropy) emittedAt(mark string) (time.Time, bool) {
	ae.mu.Lock()
	defer ae.mu.Unlock()
	at, ok := ae.emitted[mark]
	return at, ok
}

func (ae *antiEntropy) markEmitted(mark string, at time.Time) {
	ae.mu.Lock()
	defer ae.mu.Unlock()
	ae.emitted[mark] = at
	if len(ae.emitted) > 20000 {
		horizon := at.Add(-ae.cfg.Cooldown)
		for key, sent := range ae.emitted {
			if sent.Before(horizon) {
				delete(ae.emitted, key)
			}
		}
	}
}

// enqueue queues repair changes as they are (their original times: no
// local stamp, which would make them this poste's newest edit).
func (ae *antiEntropy) enqueue(ctx context.Context, view aeView, changes []Change) error {
	if err := ae.idle(ctx, view); err != nil {
		return err // a live edit is on its way: the next round decides again
	}
	engine := ae.engine
	// Republished under this poste's renumber generation (only compared
	// with a peer on the same one).
	changes = append([]Change(nil), changes...)
	if err := stampGeneration(ctx, engine.state, changes); err != nil {
		return err
	}
	items := make([]OutboxItem, 0, len(changes))
	for _, change := range changes {
		scope := ScopeOf(change.Kind)
		if scope == "" {
			continue
		}
		if err := CheckWrite(view.self.Role, view.self.Sites, change); err != nil {
			continue // another member with the right role sends it
		}
		if view.v2 && !validDomain(DomainOf(change)) {
			continue
		}
		// The strict model of every queued change: stamped, then checked
		// (a record that does not conform here is never sent).
		stampSchema(&change)
		if fault := CheckChange(change); fault != nil && !engine.laxSchema {
			engine.logf("relaysync: anti-entropie: %s non conforme, non envoyé: %v", change.Kind, fault)
			continue
		}
		raw, err := json.Marshal(change)
		if err != nil {
			return err
		}
		if len(raw) > engine.maxBatch {
			continue
		}
		items = append(items, OutboxItem{Scope: scope, Change: raw})
	}
	if len(items) == 0 {
		return nil
	}
	if err := engine.state.EnqueueRelayChanges(ctx, view.room, items); err != nil {
		return err
	}
	engine.Kick()
	return nil
}

// ---------------------------------------------------------------- helpers

func jitter(span time.Duration) time.Duration {
	if span <= 0 {
		return 0
	}
	return time.Duration(rand.Int64N(int64(span)))
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func unionDomains(digest *digestSet, summary aeSummary) map[string]bool {
	out := map[string]bool{}
	for domain := range digest.tree {
		out[domain] = true
	}
	for domain := range summary.Roots {
		out[domain] = true
	}
	return out
}
