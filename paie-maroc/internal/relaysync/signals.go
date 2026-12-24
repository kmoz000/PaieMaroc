package relaysync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"
)

// Signals (PROTOCOL.md V3.1): short-lived member-to-member messages outside
// the event chain, sealed with the common key K_{e,*} and signed by their
// author. The relay is not trusted with them: every signal is checked
// (author verified and active, signature, AEAD, recipient, freshness, id
// never seen) before a handler sees it.

// Signal is the wire form of a signal ("from" is set by the relay).
type Signal struct {
	ID     string `json:"id"`
	From   string `json:"from,omitempty"`
	To     string `json:"to"`
	Kind   string `json:"kind"`
	TS     int64  `json:"ts"`
	Epoch  int64  `json:"epoch"`
	Domain string `json:"domain"`
	CT     string `json:"ct"`
	Sig    string `json:"sig"`
	// Seq is the relay's order of the signal (newer relays; 0 otherwise).
	// Not signed: it only moves this poste's read cursor.
	Seq int64 `json:"seq,omitempty"`
}

// ReceivedSignal is a verified, decrypted signal handed to a handler.
type ReceivedSignal struct {
	ID        string          `json:"id"`
	From      string          `json:"from"`
	FromLabel string          `json:"fromLabel"`
	To        string          `json:"to"`
	Kind      string          `json:"kind"`
	TS        int64           `json:"ts"`
	Payload   json.RawMessage `json:"payload"`
}

// SignalHandler receives the signals of one kind. Handlers run on their own
// goroutine (never under the engine lock): they may call the engine.
type SignalHandler func(ctx context.Context, signal ReceivedSignal)

const (
	// SignalTo is the recipient of a broadcast signal.
	SignalToAll = "*"
	// MaxSignalCiphertext is the relay's limit on a signal ciphertext.
	MaxSignalCiphertext = 16 << 10
	// SignalTTL is how long the relay keeps a signal.
	SignalTTL = 10 * time.Minute
	// signalSkew is the clock difference tolerated on ts.
	signalSkew = 120 * time.Second
	// maxSeenSignals bounds the dedupe memory.
	maxSeenSignals = 4096
)

var signalKindPattern = regexp.MustCompile(`^(test|verify|keys)\.[a-z_.]{1,40}$`)

// ValidSignalKind reports whether a kind is accepted by the relay.
func ValidSignalKind(kind string) bool { return signalKindPattern.MatchString(kind) }

// SignalAAD is the AEAD associated data of a signal.
func SignalAAD(room, id, from, to, kind string, ts int64) []byte {
	return []byte(lines("PAIE-SIGNAL-v1", room, id, from, to, kind, itoa(ts)))
}

// CanonicalSignal is the signed form of a signal.
func CanonicalSignal(room, id, from, to, kind string, ts int64, ct []byte) string {
	return lines("PAIE-SIGNAL-SIG-v1", room, id, from, to, kind, itoa(ts), HexSHA256(ct))
}

// SealSignal encrypts payload with key (K_{epoch,*}) and signs the signal.
func SealSignal(identity *Identity, room, to, kind string, ts, epoch int64, key, payload []byte) (Signal, error) {
	if !ValidSignalKind(kind) {
		return Signal{}, fmt.Errorf("relaysync: type de signal invalide: %q", kind)
	}
	if to == "" {
		return Signal{}, errors.New("relaysync: destinataire du signal manquant")
	}
	if !json.Valid(payload) {
		return Signal{}, errors.New("relaysync: contenu de signal non JSON")
	}
	id := B64(randomBytes(16))
	from := identity.Kid()
	ct, err := Seal(key, payload, SignalAAD(room, id, from, to, kind, ts))
	if err != nil {
		return Signal{}, err
	}
	if len(ct) > MaxSignalCiphertext {
		return Signal{}, errors.New("relaysync: signal trop volumineux (16 Kio au plus)")
	}
	sig := identity.Sign(CanonicalSignal(room, id, from, to, kind, ts, ct))
	return Signal{ID: id, To: to, Kind: kind, TS: ts, Epoch: epoch, Domain: DomainCommon, CT: B64(ct), Sig: B64(sig)}, nil
}

func verifySignalSig(room string, signal Signal, authorSigPub []byte) error {
	ct, err := UnB64(signal.CT)
	if err != nil || len(ct) > MaxSignalCiphertext {
		return errors.New("relaysync: chiffré de signal mal encodé")
	}
	sig, err := UnB64(signal.Sig)
	if err != nil || KidOf(authorSigPub) != signal.From || !Verify(authorSigPub, CanonicalSignal(room, signal.ID, signal.From, signal.To, signal.Kind, signal.TS, ct), sig) {
		return errors.New("relaysync: signature de signal invalide")
	}
	return nil
}

// OpenSignal verifies a signal's signature with its author's key, then
// decrypts it with key.
func OpenSignal(room string, signal Signal, authorSigPub, key []byte) ([]byte, error) {
	if KidOf(authorSigPub) != signal.From {
		return nil, errors.New("relaysync: auteur du signal incohérent")
	}
	ct, err := UnB64(signal.CT)
	if err != nil || len(ct) > MaxSignalCiphertext {
		return nil, errors.New("relaysync: chiffré de signal mal encodé")
	}
	sig, err := UnB64(signal.Sig)
	if err != nil || !Verify(authorSigPub, CanonicalSignal(room, signal.ID, signal.From, signal.To, signal.Kind, signal.TS, ct), sig) {
		return nil, errors.New("relaysync: signature de signal invalide")
	}
	plaintext, err := Open(key, ct, SignalAAD(room, signal.ID, signal.From, signal.To, signal.Kind, signal.TS))
	if err != nil {
		return nil, errors.New("relaysync: déchiffrement du signal impossible")
	}
	if !json.Valid(plaintext) {
		return nil, errors.New("relaysync: contenu de signal illisible")
	}
	return plaintext, nil
}

// ---------------------------------------------------------------- client

// PostSignal sends a signal (POST /signals; "from" is set by the relay).
func (client *Client) PostSignal(ctx context.Context, signal Signal) error {
	signal.From = ""
	return client.do(ctx, http.MethodPost, client.roomPath("/signals"), nil, signal, nil)
}

// Signals returns the caller's pending signals after the cursor (a relay
// seq below 10^12, else a time in ms) and the relay's new cursor (0 from an
// older relay). The relay may answer a bare array or {"signals": [...]}.
func (client *Client) Signals(ctx context.Context, after int64) ([]Signal, int64, error) {
	var raw json.RawMessage
	query := url.Values{"after": {strconv.FormatInt(after, 10)}}
	if err := client.do(ctx, http.MethodGet, client.roomPath("/signals"), query, nil, &raw); err != nil {
		return nil, 0, err
	}
	raw = bytes.TrimSpace(raw)
	var list []Signal
	if len(raw) > 0 && raw[0] == '[' {
		err := json.Unmarshal(raw, &list)
		return list, 0, err
	}
	var envelope struct {
		Signals []Signal `json:"signals"`
		Cursor  int64    `json:"signalsCursor"`
	}
	err := json.Unmarshal(raw, &envelope)
	return envelope.Signals, envelope.Cursor, err
}

// signalCursor is the cursor sent to the relay: its seq when it gave one
// (exact, whatever the senders' clocks), else the newest signal time seen,
// floored at the relay's retention.
func (engine *Engine) signalCursor() int64 {
	engine.sigMu.Lock()
	defer engine.sigMu.Unlock()
	if engine.sigSeq > 0 {
		return engine.sigSeq
	}
	after := engine.sigAfter
	if floor := engine.now().Add(-SignalTTL - signalSkew).UnixMilli(); after < floor {
		after = floor
	}
	return after
}

// advanceSignalSeq moves the seq cursor (a relay seq only, never a time).
func (engine *Engine) advanceSignalSeq(seq int64) {
	if seq <= 0 || seq >= seqCursorLimit {
		return
	}
	engine.sigMu.Lock()
	defer engine.sigMu.Unlock()
	engine.sigSeq = max(engine.sigSeq, seq)
}

// seqCursorLimit: a cursor below it is a relay seq, above it a time (ms).
const seqCursorLimit = 1_000_000_000_000

// ---------------------------------------------------------------- engine

// HandleSignal registers the handler of a signal kind (replacing any
// previous one). Unhandled kinds are dropped after verification.
func (engine *Engine) HandleSignal(kind string, handler SignalHandler) {
	engine.sigMu.Lock()
	defer engine.sigMu.Unlock()
	if engine.sigHandlers == nil {
		engine.sigHandlers = map[string]SignalHandler{}
	}
	if handler == nil {
		delete(engine.sigHandlers, kind)
		return
	}
	engine.sigHandlers[kind] = handler
}

// SendSignal seals payload (any JSON value) for to (a member kid or "*")
// with the current common key and posts it.
func (engine *Engine) SendSignal(ctx context.Context, to, kind string, payload any) error {
	engine.mu.Lock()
	signal, err := engine.prepareSignal(to, kind, payload)
	engine.mu.Unlock()
	if err != nil {
		return err
	}
	return engine.client.PostSignal(ctx, signal)
}

// prepareSignal seals a signal (engine.mu held).
func (engine *Engine) prepareSignal(to, kind string, payload any) (Signal, error) {
	if engine.cfg.Status != StatusActive {
		return Signal{}, errors.New("cette instance n'est pas un membre actif du groupe")
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return Signal{}, err
	}
	epoch := engine.epoch
	if epoch == 0 {
		epoch = engine.cfg.maxEpoch()
	}
	key := engine.cfg.key(epoch)
	if key == nil {
		return Signal{}, fmt.Errorf("clé commune de l'époque %d indisponible", epoch)
	}
	return SealSignal(engine.identity, engine.cfg.Room, to, kind, engine.now().UnixMilli(), epoch, key, data)
}

// receiveSignal verifies a pushed or fetched signal and dispatches it.
func (engine *Engine) receiveSignal(ctx context.Context, signal Signal) {
	engine.mu.Lock()
	received, err := engine.acceptSignal(ctx, signal)
	engine.mu.Unlock()
	if err != nil {
		if !errors.Is(err, errSignalSeen) {
			engine.logf("relaysync: signal %s ignoré: %v", signal.Kind, err)
		}
		return
	}
	if received.Kind == "keys.rotated" {
		engine.mu.Lock()
		engine.wantKeys = true
		engine.mu.Unlock()
	}
	engine.sigMu.Lock()
	handler := engine.sigHandlers[received.Kind]
	engine.sigMu.Unlock()
	if handler != nil {
		go handler(context.WithoutCancel(ctx), received)
	}
}

var errSignalSeen = errors.New("signal déjà traité")

// acceptSignal applies every V3.1 check (engine.mu held).
func (engine *Engine) acceptSignal(ctx context.Context, signal Signal) (ReceivedSignal, error) {
	self := engine.identity.Kid()
	switch {
	case !ValidSignalKind(signal.Kind):
		return ReceivedSignal{}, errors.New("type invalide")
	case signal.Domain != DomainCommon:
		return ReceivedSignal{}, errors.New("domaine de clé invalide")
	case signal.From == "" || signal.From == self:
		return ReceivedSignal{}, errors.New("auteur invalide")
	case signal.To != SignalToAll && signal.To != self:
		return ReceivedSignal{}, errors.New("destinataire différent")
	}
	if raw, err := UnB64(signal.ID); err != nil || len(raw) != 16 {
		return ReceivedSignal{}, errors.New("identifiant invalide")
	}
	now := engine.now().UnixMilli()
	if signal.TS > now+signalSkew.Milliseconds() || signal.TS < now-(SignalTTL+signalSkew).Milliseconds() {
		return ReceivedSignal{}, errors.New("signal périmé ou daté dans le futur")
	}
	if engine.signalSeen(signal.ID) {
		return ReceivedSignal{}, errSignalSeen
	}
	author, ok := engine.roster.Members[signal.From]
	if _, revoked := engine.cfg.Revoked[signal.From]; !ok || revoked || author.Status != StatusActive {
		return ReceivedSignal{}, errors.New("auteur inconnu, non vérifié ou révoqué")
	}
	sigPub, err := UnB64(author.SigPub)
	if err != nil {
		return ReceivedSignal{}, err
	}
	// Signature first: an unsigned signal never triggers a refresh.
	if err := verifySignalSig(engine.cfg.Room, signal, sigPub); err != nil {
		return ReceivedSignal{}, err
	}
	key := engine.cfg.key(signal.Epoch)
	if key == nil && signal.Epoch > engine.epoch {
		// A rotation this instance has not seen yet: read the new keys once.
		engine.wantKeys = true
		if err := engine.refresh(ctx); err == nil {
			key = engine.cfg.key(signal.Epoch)
		}
	}
	if key == nil {
		return ReceivedSignal{}, fmt.Errorf("clé de l'époque %d indisponible", signal.Epoch)
	}
	payload, err := OpenSignal(engine.cfg.Room, signal, sigPub, key)
	if err != nil {
		return ReceivedSignal{}, err
	}
	engine.markSignalSeen(signal.ID, signal.TS)
	return ReceivedSignal{ID: signal.ID, From: signal.From, FromLabel: author.Label, To: signal.To, Kind: signal.Kind,
		TS: signal.TS, Payload: payload}, nil
}

func (engine *Engine) signalSeen(id string) bool {
	engine.sigMu.Lock()
	defer engine.sigMu.Unlock()
	_, seen := engine.sigSeen[id]
	return seen
}

// markSignalSeen records a handled id for longer than a signal can be
// replayed (TTL + skew); the oldest ids are dropped beyond the bound.
func (engine *Engine) markSignalSeen(id string, ts int64) {
	engine.sigMu.Lock()
	defer engine.sigMu.Unlock()
	if engine.sigSeen == nil {
		engine.sigSeen = map[string]int64{}
	}
	engine.sigSeen[id] = ts
	if ts > engine.sigAfter {
		engine.sigAfter = ts
	}
	if len(engine.sigSeen) <= maxSeenSignals {
		return
	}
	horizon := engine.now().UnixMilli() - (SignalTTL + 2*signalSkew).Milliseconds()
	for seenID, seenTS := range engine.sigSeen {
		if seenTS < horizon {
			delete(engine.sigSeen, seenID)
		}
	}
	for seenID := range engine.sigSeen { // still too many: drop arbitrary ones
		if len(engine.sigSeen) <= maxSeenSignals {
			break
		}
		delete(engine.sigSeen, seenID)
	}
}

// catchUpSignals reads the signals pushed while this instance was offline.
// Signals are additive: a relay without /signals does not stop the sync.
func (engine *Engine) catchUpSignals(ctx context.Context) {
	signals, cursor, err := engine.client.Signals(ctx, engine.signalCursor())
	if err != nil {
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.Status != http.StatusNotFound {
			engine.logf("relaysync: signaux en attente non lus: %v", err)
		}
		return
	}
	for _, signal := range signals {
		engine.receiveSignal(ctx, signal)
		engine.advanceSignalSeq(signal.Seq)
	}
	engine.advanceSignalSeq(cursor)
}
