package relaysync

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// fakeRelay implements the relay contract of PROTOCOL.md in-process (one room).
type fakeRelay struct {
	t      *testing.T
	server *httptest.Server

	mu       sync.Mutex
	room     string
	salt     string
	ownerKid string
	label    string
	epoch    int64
	order    []string
	members  map[string]*Member
	tokens   map[string]*TokenInfo
	wraps    map[string][]KeyWrap
	events   []Event
	head     Head
	nonces   map[string]bool
	subs     map[*websocket.Conn]string

	// Fault injection.
	tamperSeq        int64                  // flip a ciphertext byte of this event when served
	breakLinkSeq     int64                  // serve this event with a wrong prev
	rateLimitPosts   int                    // answer 429 to the next N event posts
	dropEventAnswers int                    // append the next N posted events, then lose the answer (502)
	replays          int                    // requests refused for a nonce already seen
	devices          map[string]*fakeDevice // V3.11 device claims
	substituteJoin   *Identity
	posts            int
	failRekeys       int  // answer 503 to the next N rekeys
	accepts          int  // WebSocket connections accepted
	hideRevocation   bool // keep listing revoked members as active
	wrapConflicts    int  // 409 wrap_exists answered
	acceptRevoked    bool // let revoked members post (malicious relay)
	fakeEpoch        int64

	policies     map[string]Policy
	hidePolicies bool // serve /state without policy statements (malicious relay)
	policyChain  []PolicyStatement
	// chainView, when set, replaces the chain served by /state (a relay
	// hiding, dropping or rewriting statements).
	chainView       func([]PolicyStatement) []PolicyStatement
	ignoreOwnerOnly bool // accept an admin's admit despite ownerOnlyAdmit (malicious relay)
	backupEnabled   bool
	backups         map[string][]byte
	backupMeta      map[string]BackupInfo

	// Protocol v2 (PROTOCOL.md "Protocol v2").
	protocol   int
	limits     RoomLimits
	keyBackup  []byte
	failWraps  int // answer 503 to the next N POST /wraps
	failKeys   int // answer 503 to the next N GET /keys
	wrapPosts  int // accepted POST /wraps
	loseWraps  int // store the next N POST /wraps, then answer 503 (lost response)
	regrantErr string

	// Protocol v3 signals (V3.1).
	signals       []Signal
	signalSeqs    bool  // newer relay: a seq per signal and signalsCursor
	signalSeq     int64 // last seq given
	tamperSignals bool  // flip a ciphertext byte of every signal pushed or served
	pushTwice     bool  // push every signal twice (dedupe)
	forgeFrom     string

	// V3.6 silent relay / V3.7 long-poll.
	unsigned      int  // requests without a valid signature (answered by an empty 404)
	allowUnsigned bool // the test sends unsigned requests on purpose
	keyBackupPubs int  // key backup reads signed with a throwaway key
	wake          chan struct{}
	polls         int
	pollMaxWait   int
	noPoll        bool // a relay without V3.7 long-poll (silent 404)
}

func newFakeRelay(t *testing.T) *fakeRelay {
	relay := &fakeRelay{
		t: t, members: map[string]*Member{}, tokens: map[string]*TokenInfo{}, wraps: map[string][]KeyWrap{},
		head: Head{Hash: GenesisHash}, nonces: map[string]bool{}, subs: map[*websocket.Conn]string{}, epoch: 1,
		policies: map[string]Policy{}, backups: map[string][]byte{}, backupMeta: map[string]BackupInfo{},
		protocol: 1, limits: RoomLimits{MaxClonesPerSite: 5, MaxBranchSites: 3, MaxUsersPerInstallation: 10},
	}
	relay.wake = make(chan struct{})
	relay.pollMaxWait = 25
	relay.server = httptest.NewServer(http.HandlerFunc(relay.serve))
	t.Cleanup(relay.server.Close)
	t.Cleanup(func() {
		relay.mu.Lock()
		defer relay.mu.Unlock()
		if relay.unsigned > 0 && !relay.allowUnsigned {
			t.Errorf("le client a envoyé %d requête(s) non signée(s) au relais", relay.unsigned)
		}
	})
	return relay
}

type relayError struct {
	status int
	code   string
	extra  map[string]any
}

func fail(status int, code string) *relayError { return &relayError{status: status, code: code} }

var roomPath = regexp.MustCompile(`^/v1/rooms/([0-9a-f]{32})/(.+)$`)

func (relay *fakeRelay) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	// Silent relay (V3.6): anything not correctly signed gets an empty 404.
	relay.mu.Lock()
	signed := relay.signedRequest(r, body)
	if !signed {
		relay.unsigned++
	}
	relay.mu.Unlock()
	if !signed {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if room, ok := strings.CutPrefix(r.URL.Path, "/v1/keybackup/"); ok && r.Method == http.MethodGet {
		relay.mu.Lock()
		if r.Header.Get("X-Paie-Pub") != "" {
			relay.keyBackupPubs++
		}
		relay.mu.Unlock()
		relay.mu.Lock()
		blob := relay.keyBackup
		relay.mu.Unlock()
		if room != relay.room || blob == nil {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not_found"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(blob)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/v1/devices/") {
		relay.mu.Lock()
		out, err := relay.deviceGlobal(r, body)
		relay.mu.Unlock()
		writeFake(w, out, err)
		return
	}
	match := roomPath.FindStringSubmatch(r.URL.Path)
	if match == nil {
		http.NotFound(w, r)
		return
	}
	if match[2] == "ws" {
		relay.websocket(w, r)
		return
	}
	if match[2] == "poll" {
		relay.poll(w, r)
		return
	}
	relay.mu.Lock()
	out, err := relay.handle(r, match[1], match[2], body)
	lose := err == nil && match[2] == "events" && r.Method == http.MethodPost && relay.dropEventAnswers > 0
	if lose {
		relay.dropEventAnswers--
	}
	relay.mu.Unlock()
	if lose {
		w.WriteHeader(http.StatusBadGateway) // appended, but the answer never arrives
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		if err.code == "rate_limited" {
			w.Header().Set("Retry-After", "1")
		}
		payload := map[string]any{"error": err.code, "message": err.code}
		for k, v := range err.extra {
			payload[k] = v
		}
		w.WriteHeader(err.status)
		_ = json.NewEncoder(w).Encode(payload)
		return
	}
	if raw, ok := out.([]byte); ok {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(raw)
		return
	}
	_ = json.NewEncoder(w).Encode(out)
}

func (relay *fakeRelay) authenticate(r *http.Request, body []byte, selfKey []byte) (*Member, *relayError) {
	kid := r.Header.Get("X-Paie-Kid")
	ts, _ := strconv.ParseInt(r.Header.Get("X-Paie-Ts"), 10, 64)
	nonce := r.Header.Get("X-Paie-Nonce")
	sig, err := UnB64(r.Header.Get("X-Paie-Sig"))
	if relay.nonces[nonce] {
		relay.replays++
	}
	if err != nil || relay.nonces[nonce] {
		return nil, fail(401, "unauthenticated")
	}
	key := selfKey
	member := relay.members[kid]
	if key == nil {
		if member == nil {
			return nil, fail(401, "unknown_member")
		}
		key, _ = UnB64(member.SigPub)
	}
	if !Verify(key, CanonicalRequest(r.Method, r.URL.Path, r.URL.RawQuery, ts, nonce, body), sig) || KidOf(key) != kid {
		return nil, fail(401, "bad_signature")
	}
	relay.nonces[nonce] = true
	return member, nil
}

func (relay *fakeRelay) handle(r *http.Request, room, rest string, body []byte) (any, *relayError) {
	if rest == "register" {
		var probe struct {
			Protocol int `json:"protocol"`
		}
		_ = json.Unmarshal(body, &probe)
		if probe.Protocol == 2 {
			return relay.registerV2(r, room, body)
		}
		var req RegisterRequest
		_ = json.Unmarshal(body, &req)
		sigPub, _ := UnB64(req.Member.SigPub)
		if _, err := relay.authenticate(r, body, sigPub); err != nil {
			return nil, err
		}
		salt, _ := UnB64(req.Salt)
		if relay.room != "" || RoomID(sigPub, salt) != room {
			return nil, fail(409, "room_exists")
		}
		kid := KidOf(sigPub)
		relay.room, relay.salt, relay.ownerKid, relay.label = room, req.Salt, kid, req.Label
		relay.addMember(&Member{Kid: kid, Label: req.Member.Label, Role: RoleOwner, Sites: "*", Status: StatusActive,
			SigPub: req.Member.SigPub, XPub: req.Member.XPub, KEMPub: req.Member.KEMPub, Issuer: kid, IAT: req.Claim.IAT, ClaimSig: req.Claim.Sig})
		relay.wraps[kid] = []KeyWrap{{Epoch: 1, Wrap: req.Wrap.Wrap, By: kid, Sig: req.Wrap.Sig}}
		return map[string]any{"room": room}, nil
	}
	if room != relay.room {
		return nil, fail(404, "room_not_found")
	}
	if rest == "join" && strings.Contains(string(body), `"deviceId"`) {
		return relay.joinDevice(r, body)
	}
	if rest == "join" {
		var req struct {
			TokenID string     `json:"tokenId"`
			Secret  string     `json:"secret"`
			Member  MemberKeys `json:"member"`
			JoinMAC string     `json:"joinMac"`
		}
		_ = json.Unmarshal(body, &req)
		sigPub, _ := UnB64(req.Member.SigPub)
		if _, err := relay.authenticate(r, body, sigPub); err != nil {
			return nil, err
		}
		token := relay.tokens[req.TokenID]
		secret, _ := UnB64(req.Secret)
		if token == nil || subtle.ConstantTimeCompare([]byte(token.SecretHash), []byte(HexSHA256(secret))) != 1 {
			return nil, fail(403, "bad_token")
		}
		if token.Uses >= token.MaxUses {
			return nil, fail(403, "token_exhausted")
		}
		token.Uses++
		keys := req.Member
		if relay.substituteJoin != nil { // a malicious relay swaps in its own keys
			keys = KeysFor(relay.substituteJoin, keys.Label)
			sigPub, _ = UnB64(keys.SigPub)
		}
		relay.addMember(&Member{Kid: KidOf(sigPub), Label: keys.Label, Role: token.Role, Sites: token.Sites, Status: StatusPending,
			SigPub: keys.SigPub, XPub: keys.XPub, KEMPub: keys.KEMPub, TokenID: token.ID, JoinMAC: req.JoinMAC, Kind: token.Kind})
		relay.broadcast(Message{T: "member", Kid: KidOf(sigPub), Status: StatusPending})
		return map[string]any{"status": "pending"}, nil
	}
	caller, err := relay.authenticate(r, body, nil)
	if err != nil {
		return nil, err
	}
	if caller.Status == StatusRevoked && !relay.acceptRevoked {
		return nil, fail(403, "revoked")
	}
	if strings.HasPrefix(rest, "devices") {
		return relay.deviceRoom(r, rest, caller, body)
	}
	switch {
	case rest == "state" && r.Method == http.MethodGet:
		members := make([]Member, 0, len(relay.order))
		for _, kid := range relay.order {
			member := *relay.members[kid]
			if relay.hideRevocation && member.Status == StatusRevoked {
				member.Status, member.RevokedBy, member.RevokeSig = StatusActive, "", ""
			}
			members = append(members, member)
		}
		epoch := relay.epoch
		if relay.fakeEpoch > 0 {
			epoch = relay.fakeEpoch
		}
		policies := []Policy{}
		for _, policy := range relay.policies {
			if !relay.hidePolicies {
				policies = append(policies, policy)
			}
		}
		chain := slices.Clone(relay.policyChain)
		if relay.hidePolicies {
			chain = nil
		}
		if relay.chainView != nil {
			chain = relay.chainView(chain)
		}
		var used int64
		for _, data := range relay.backups {
			used += int64(len(data))
		}
		state := RoomState{Room: relay.room, OwnerKid: relay.ownerKid, Salt: relay.salt, Label: relay.label, Epoch: epoch,
			Head: relay.head, Settings: RoomSettings{RateLimitBps: 102400, TokenMaxUses: 3, BackupEnabled: relay.backupEnabled,
				BackupQuotaBytes: 1 << 30, BackupUsedBytes: used}, Me: *caller, Members: members, Policies: policies, PolicyChain: chain,
			Protocol: relay.protocol}
		if relay.protocol == 2 {
			limits, usage := relay.limits, relay.usage()
			state.Limits, state.Usage = &limits, &usage
		}
		return state, nil
	case rest == "keys" && r.Method == http.MethodGet:
		if relay.failKeys > 0 {
			relay.failKeys--
			return nil, fail(503, "unavailable")
		}
		return map[string]any{"wraps": relay.wraps[caller.Kid]}, nil
	}
	if caller.Status != StatusActive && !(relay.acceptRevoked && caller.Status == StatusRevoked) {
		return nil, fail(403, "pending")
	}
	isAdmin := caller.Role == RoleOwner || caller.Role == RoleAdmin
	roomWide := caller.Role == RoleOwner || (caller.Role == RoleAdmin && caller.Sites == "*")
	if rest == "backups" && r.Method == http.MethodGet {
		list := []BackupInfo{}
		for _, info := range relay.backupMeta {
			list = append(list, info)
		}
		return map[string]any{"backups": list, "usedBytes": 0, "quotaBytes": 1 << 30}, nil
	}
	if strings.HasPrefix(rest, "backups/") {
		name := strings.TrimPrefix(rest, "backups/")
		switch r.Method {
		case http.MethodPut, http.MethodDelete:
			if !relay.backupEnabled {
				return nil, fail(403, "backup_disabled")
			}
			if !roomWide {
				return nil, fail(403, "forbidden")
			}
			if r.Method == http.MethodDelete {
				delete(relay.backups, name)
				delete(relay.backupMeta, name)
				return map[string]any{"deleted": name}, nil
			}
			relay.backups[name] = body
			relay.backupMeta[name] = BackupInfo{Name: name, Size: int64(len(body)), CreatedAt: time.Now().UnixMilli(), CreatedBy: caller.Kid}
			return map[string]any{"name": name}, nil
		case http.MethodGet:
			data, ok := relay.backups[name]
			if !ok {
				return nil, fail(404, "not_found")
			}
			return data, nil
		}
	}
	if relay.protocol == 2 {
		if out, err, handled := relay.handleV2(r, rest, caller, body); handled {
			return out, err
		}
	}
	switch {
	case rest == "policy" && r.Method == http.MethodPost:
		var probe struct {
			V int `json:"v"`
		}
		_ = json.Unmarshal(body, &probe)
		if probe.V == 2 {
			return relay.appendPolicy(caller, body)
		}
		var policy Policy
		_ = json.Unmarshal(body, &policy)
		sig, _ := UnB64(policy.Sig)
		sigPub, _ := UnB64(caller.SigPub)
		if caller.Kid != relay.ownerKid || !Verify(sigPub, CanonicalPolicy(relay.room, policy.Name, policy.Value, policy.TS), sig) {
			return nil, fail(403, "forbidden")
		}
		if len(relay.policyChain) > 0 {
			return nil, fail(409, "policy_v2")
		}
		if known, ok := relay.policies[policy.Name]; ok && known.TS >= policy.TS {
			return nil, fail(409, "stale_policy")
		}
		relay.policies[policy.Name] = policy
		return policy, nil
	case rest == "tokens" && r.Method == http.MethodPost:
		var token TokenInfo
		_ = json.Unmarshal(body, &token)
		if !isAdmin || !CanGrant(caller.Role, caller.Sites, token.Role, token.Sites) {
			return nil, fail(403, "forbidden_grant")
		}
		if token.MaxUses == 0 {
			token.MaxUses = 3
		}
		relay.tokens[token.ID] = &token
		return token, nil
	case rest == "tokens" && r.Method == http.MethodGet:
		list := []TokenInfo{}
		for _, token := range relay.tokens {
			copy := *token
			copy.SecretHash = ""
			list = append(list, copy)
		}
		return map[string]any{"tokens": list}, nil
	case rest == "keys" && r.Method == http.MethodPost:
		var req struct {
			Epoch int64     `json:"epoch"`
			Wraps []KeyWrap `json:"wraps"`
		}
		_ = json.Unmarshal(body, &req)
		if relay.failRekeys > 0 {
			relay.failRekeys--
			return nil, fail(503, "unavailable")
		}
		if !isAdmin || req.Epoch != relay.epoch+1 {
			return nil, fail(409, "epoch_conflict")
		}
		for _, wrap := range req.Wraps {
			wrap.By = caller.Kid
			kid := wrap.Kid
			wrap.Kid = ""
			relay.wraps[kid] = append(relay.wraps[kid], wrap)
		}
		relay.epoch = req.Epoch
		relay.broadcast(Message{T: "rekey", Epoch: req.Epoch})
		return map[string]any{"epoch": req.Epoch}, nil
	case rest == "signals" && r.Method == http.MethodPost:
		return relay.postSignal(caller, body)
	case rest == "signals" && r.Method == http.MethodGet:
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		out := []Signal{}
		for _, signal := range relay.signals {
			if relay.signalAfter(signal, after) && signal.From != caller.Kid && (signal.To == SignalToAll || signal.To == caller.Kid) {
				out = append(out, relay.servedSignal(signal))
			}
		}
		if relay.signalSeqs {
			return map[string]any{"signals": out, "signalsCursor": relay.signalSeq}, nil
		}
		return map[string]any{"signals": out}, nil
	case rest == "events" && r.Method == http.MethodPost:
		relay.posts++
		if relay.rateLimitPosts > 0 {
			relay.rateLimitPosts--
			return nil, fail(429, "rate_limited")
		}
		var event Event
		_ = json.Unmarshal(body, &event)
		if !RoleAllows(caller.Role, event.Scope) {
			return nil, fail(403, "forbidden_scope")
		}
		if event.Epoch != relay.epoch && !relay.acceptRevoked {
			return nil, &relayError{409, "stale_epoch", map[string]any{"epoch": relay.epoch}}
		}
		if event.Seq != relay.head.Seq+1 || event.Prev != relay.head.Hash {
			return nil, &relayError{409, "conflict", map[string]any{"head": relay.head}}
		}
		event.Author = caller.Kid
		ct, _ := UnB64(event.CT)
		sig, _ := UnB64(event.Sig)
		canonical := CanonicalEvent(relay.room, event.Seq, event.Prev, event.Author, event.TS, event.Epoch, event.Scope, ct)
		if relay.protocol == 2 {
			if event.Domain == "" || !ClaimCoversDomain(caller.Sites, event.Domain) {
				return nil, fail(403, "domain_not_covered")
			}
			canonical = CanonicalEventV2(relay.room, event.Seq, event.Prev, event.Author, event.TS, event.Epoch, event.Scope, event.Domain, ct)
		}
		sigPub, _ := UnB64(caller.SigPub)
		if !Verify(sigPub, canonical, sig) {
			return nil, fail(400, "bad_signature")
		}
		event.Hash = EventHash(canonical, sig)
		relay.events = append(relay.events, event)
		relay.head = Head{Seq: event.Seq, Hash: event.Hash}
		relay.broadcast(Message{T: "event", Event: &event})
		return map[string]any{"event": event}, nil
	case rest == "events" && r.Method == http.MethodGet:
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		page := []Event{}
		for _, event := range relay.events {
			if event.Seq > after && len(page) < limit {
				page = append(page, relay.served(event))
			}
		}
		more := len(page) > 0 && page[len(page)-1].Seq < relay.head.Seq
		return EventsPage{Events: page, Head: relay.head, More: more}, nil
	}
	if m := regexp.MustCompile(`^members/([0-9a-f]{32})/(admit|revoke)$`).FindStringSubmatch(rest); m != nil {
		if !isAdmin {
			return nil, fail(403, "forbidden")
		}
		if m[2] == "admit" && relay.ownerOnlyAdmit() && caller.Kid != relay.ownerKid && !relay.ignoreOwnerOnly {
			return nil, fail(403, "owner_only_admission")
		}
		target := relay.members[m[1]]
		if target == nil || (m[2] == "revoke" && target.Status == StatusRevoked) {
			return nil, fail(404, "not_member")
		}
		if m[2] == "revoke" {
			var statement struct {
				AfterSeq int64  `json:"afterSeq"`
				TS       int64  `json:"ts"`
				Sig      string `json:"sig"`
			}
			_ = json.Unmarshal(body, &statement)
			target.Status = StatusRevoked
			target.RevokedBy, target.RevokeAfter, target.RevokeTS, target.RevokeSig = caller.Kid, statement.AfterSeq, statement.TS, statement.Sig
			for conn, kid := range relay.subs {
				if kid == target.Kid {
					conn.CloseNow()
				}
			}
			relay.broadcast(Message{T: "member", Kid: target.Kid, Status: StatusRevoked})
			return map[string]any{"status": "revoked"}, nil
		}
		var req AdmitRequest
		_ = json.Unmarshal(body, &req)
		if target.Status != StatusPending {
			return nil, fail(409, "not_pending")
		}
		if req.Role != target.Role || req.Sites != target.Sites || !CanGrant(caller.Role, caller.Sites, req.Role, req.Sites) ||
			len(req.Wraps) != int(relay.epoch) {
			return nil, fail(403, "grant_mismatch")
		}
		target.Status, target.Issuer, target.IAT, target.ClaimSig = StatusActive, caller.Kid, req.IAT, req.ClaimSig
		for _, wrap := range req.Wraps {
			wrap.By = caller.Kid
			relay.wraps[target.Kid] = append(relay.wraps[target.Kid], wrap)
		}
		relay.broadcast(Message{T: "member", Kid: target.Kid, Status: StatusActive})
		return map[string]any{"status": "active"}, nil
	}
	return nil, fail(404, "not_found")
}

func (relay *fakeRelay) served(event Event) Event {
	if event.Seq == relay.tamperSeq {
		ct, _ := UnB64(event.CT)
		ct[len(ct)-1] ^= 1
		event.CT = B64(ct)
	}
	if event.Seq == relay.breakLinkSeq {
		event.Prev = strings.Repeat("e", 64)
	}
	return event
}

func (relay *fakeRelay) addMember(member *Member) {
	member.JoinedAt = time.Now().UnixMilli()
	relay.members[member.Kid] = member
	relay.order = append(relay.order, member.Kid)
}

func (relay *fakeRelay) wakePolls() {
	close(relay.wake)
	relay.wake = make(chan struct{})
}

func (relay *fakeRelay) broadcast(message Message) {
	relay.wakePolls()
	data, _ := json.Marshal(message)
	for conn := range relay.subs {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = conn.Write(ctx, websocket.MessageText, data)
		cancel()
	}
}

func (relay *fakeRelay) websocket(w http.ResponseWriter, r *http.Request) {
	relay.mu.Lock()
	caller, err := relay.authenticate(r, nil, nil)
	if err == nil && caller.Status != StatusActive {
		err = fail(403, "pending")
	}
	if err != nil {
		relay.mu.Unlock()
		http.Error(w, err.code, err.status)
		return
	}
	relay.mu.Unlock()
	conn, acceptErr := websocket.Accept(w, r, nil)
	if acceptErr != nil {
		return
	}
	relay.mu.Lock()
	relay.accepts++
	relay.subs[conn] = caller.Kid
	hello, _ := json.Marshal(Message{T: "hello", Head: &relay.head, Epoch: relay.epoch})
	_ = conn.Write(r.Context(), websocket.MessageText, hello)
	relay.mu.Unlock()
	defer func() {
		relay.mu.Lock()
		delete(relay.subs, conn)
		relay.mu.Unlock()
		conn.CloseNow()
	}()
	for {
		if _, _, err := conn.Read(r.Context()); err != nil {
			return
		}
	}
}

func (relay *fakeRelay) ownerOnlyAdmit() bool {
	if chain := relay.policyChain; len(chain) > 0 {
		return chain[len(chain)-1].Value == "1"
	}
	return relay.policies[PolicyOwnerOnlyAdmit].Value == "1"
}

// appendPolicy mirrors relay/src/room.ts: owner-signed, next seq, linked to
// the head (or to the last v1 statement), newer ts, and for "1" a snapshot
// equal to the admin-admitted members the relay lists.
func (relay *fakeRelay) appendPolicy(caller *Member, body []byte) (any, *relayError) {
	var statement PolicyStatement
	if err := json.Unmarshal(body, &statement); err != nil {
		return nil, fail(400, "bad_request")
	}
	sig, _ := UnB64(statement.Sig)
	sigPub, _ := UnB64(caller.SigPub)
	if caller.Kid != relay.ownerKid || !Verify(sigPub, statement.Canonical(relay.room), sig) {
		return nil, fail(403, "forbidden")
	}
	prev, prevTS := GenesisHash, int64(0)
	if legacy, ok := relay.policies[PolicyOwnerOnlyAdmit]; ok {
		prev, prevTS = PolicyHash(CanonicalPolicy(relay.room, legacy.Name, legacy.Value, legacy.TS)), legacy.TS
	}
	if n := len(relay.policyChain); n > 0 {
		prev, prevTS = relay.policyChain[n-1].Hash(relay.room), relay.policyChain[n-1].TS
	}
	if statement.Seq != int64(len(relay.policyChain)+1) || statement.Prev != prev || statement.TS <= prevTS {
		return nil, fail(409, "stale_policy")
	}
	want := []string{}
	if statement.Value == "1" {
		for _, member := range relay.members {
			if member.Issuer != "" && member.Issuer != relay.ownerKid && (member.Status == StatusActive || member.Status == StatusRevoked) {
				want = append(want, member.Kid)
			}
		}
		slices.Sort(want)
	}
	if !slices.Equal(want, statement.Admitted) && !(len(want) == 0 && len(statement.Admitted) == 0) {
		return nil, fail(409, "policy_snapshot")
	}
	relay.policyChain = append(relay.policyChain, statement)
	return statement, nil
}

// ---------------------------------------------------------------- v2

func (relay *fakeRelay) registerV2(r *http.Request, room string, body []byte) (any, *relayError) {
	var req RegisterRequestV2
	_ = json.Unmarshal(body, &req)
	sigPub, _ := UnB64(req.Member.SigPub)
	if _, err := relay.authenticate(r, body, sigPub); err != nil {
		return nil, err
	}
	salt, _ := UnB64(req.Salt)
	if relay.room != "" || RoomID(sigPub, salt) != room || req.Kind != InstallMain || len(req.Wraps) == 0 {
		return nil, fail(409, "room_exists")
	}
	kid := KidOf(sigPub)
	relay.protocol = 2
	relay.room, relay.salt, relay.ownerKid, relay.label = room, req.Salt, kid, req.Label
	relay.addMember(&Member{Kid: kid, Label: req.Member.Label, Role: RoleOwner, Sites: "*", Status: StatusActive, Kind: InstallMain,
		SigPub: req.Member.SigPub, XPub: req.Member.XPub, KEMPub: req.Member.KEMPub, Issuer: kid, IAT: req.Claim.IAT, ClaimSig: req.Claim.Sig})
	for _, wrap := range req.Wraps {
		relay.putWrap(kid, KeyWrap{Epoch: 1, Domain: wrap.Domain, Wrap: wrap.Wrap, By: kid, Sig: wrap.Sig})
	}
	return map[string]any{"room": room, "protocol": 2}, nil
}

// putWrap stores a wrap, replacing the one of the same (epoch, domain).
func (relay *fakeRelay) putWrap(kid string, wrap KeyWrap) {
	wrap.Kid = ""
	list := relay.wraps[kid]
	for i, known := range list {
		if known.Epoch == wrap.Epoch && known.Domain == wrap.Domain {
			list[i] = wrap
			return
		}
	}
	relay.wraps[kid] = append(list, wrap)
}

func (relay *fakeRelay) usage() RoomUsage {
	usage := RoomUsage{Clones: map[string]int{}}
	branchSites := map[string]bool{}
	for _, member := range relay.members {
		if member.Status != StatusActive {
			continue
		}
		usage.Clones[member.Sites]++
		if member.Kind == InstallBranch {
			for _, site := range strings.Split(member.Sites, ",") {
				branchSites[site] = true
			}
		}
	}
	usage.BranchSites = len(branchSites)
	return usage
}

// checkLimits mirrors V2.2 for kid taking (sites, kind).
func (relay *fakeRelay) checkLimits(kid, sites, kind string) *relayError {
	clones := 1
	branchSites := map[string]bool{}
	for _, member := range relay.members {
		if member.Status != StatusActive || member.Kid == kid {
			continue
		}
		if member.Sites == sites {
			clones++
		}
		if member.Kind == InstallBranch {
			for _, site := range strings.Split(member.Sites, ",") {
				branchSites[site] = true
			}
		}
	}
	if kind == InstallBranch {
		for _, site := range strings.Split(sites, ",") {
			branchSites[site] = true
		}
	}
	if clones > relay.limits.MaxClonesPerSite {
		return fail(409, "limit_clones")
	}
	if len(branchSites) > relay.limits.MaxBranchSites {
		return fail(409, "limit_branches")
	}
	return nil
}

func (relay *fakeRelay) verifyWrapV2(caller *Member, kid string, wrap KeyWrap) bool {
	raw, err1 := UnB64(wrap.Wrap)
	sig, err2 := UnB64(wrap.Sig)
	sigPub, _ := UnB64(caller.SigPub)
	return err1 == nil && err2 == nil && Verify(sigPub, CanonicalWrapSigV2(relay.room, wrap.Epoch, wrap.Domain, kid, raw), sig)
}

// handleV2 serves the v2 routes and the v2 forms of tokens, admit and keys.
func (relay *fakeRelay) handleV2(r *http.Request, rest string, caller *Member, body []byte) (any, *relayError, bool) {
	roomWide := caller.Role == RoleOwner || (caller.Role == RoleAdmin && caller.Sites == "*")
	isAdmin := caller.Role == RoleOwner || caller.Role == RoleAdmin
	switch {
	case rest == "keybackup" && (r.Method == http.MethodPut || r.Method == http.MethodDelete):
		if caller.Kid != relay.ownerKid {
			return nil, fail(403, "forbidden"), true
		}
		if r.Method == http.MethodDelete {
			relay.keyBackup = nil
			return map[string]any{"deleted": true}, nil, true
		}
		if len(body) > 16<<10 {
			return nil, fail(413, "too_large"), true
		}
		relay.keyBackup = slices.Clone(body)
		return map[string]any{"stored": true}, nil, true
	case rest == "tokens" && r.Method == http.MethodPost:
		var token TokenInfo
		_ = json.Unmarshal(body, &token)
		isOwner := caller.Kid == relay.ownerKid
		if !isAdmin || !CanGrantKind(caller.Role, caller.Sites, isOwner, token.Role, token.Sites, token.Kind) {
			return nil, fail(403, "forbidden_grant"), true
		}
		if token.MaxUses == 0 {
			token.MaxUses = 3
		}
		relay.tokens[token.ID] = &token
		return token, nil, true
	case rest == "wraps" && r.Method == http.MethodPost:
		if !roomWide {
			return nil, fail(403, "forbidden"), true
		}
		if relay.failWraps > 0 {
			relay.failWraps--
			return nil, fail(503, "unavailable"), true
		}
		var req struct {
			Wraps []KeyWrap `json:"wraps"`
		}
		_ = json.Unmarshal(body, &req)
		for _, wrap := range req.Wraps {
			target := relay.members[wrap.Kid]
			if target == nil || target.Status != StatusActive || wrap.Epoch > relay.epoch || wrap.Epoch < 1 {
				return nil, fail(409, "not_active"), true
			}
			if !ClaimCoversDomain(target.Sites, wrap.Domain) {
				return nil, fail(403, "domain_not_covered"), true
			}
			if !relay.verifyWrapV2(caller, wrap.Kid, wrap) {
				return nil, fail(400, "bad_wrap"), true
			}
		}
		for _, wrap := range req.Wraps {
			wrap.By = caller.Kid
			relay.putWrap(wrap.Kid, wrap)
		}
		relay.wrapPosts++
		if relay.loseWraps > 0 {
			relay.loseWraps--
			return nil, fail(503, "unavailable"), true
		}
		return map[string]any{"count": len(req.Wraps)}, nil, true
	case rest == "keys" && r.Method == http.MethodPost:
		var req struct {
			Epoch int64     `json:"epoch"`
			Wraps []KeyWrap `json:"wraps"`
		}
		_ = json.Unmarshal(body, &req)
		if relay.failRekeys > 0 {
			relay.failRekeys--
			return nil, fail(503, "unavailable"), true
		}
		if !roomWide || req.Epoch != relay.epoch+1 {
			return nil, fail(409, "epoch_conflict"), true
		}
		domains := map[string]bool{DomainCommon: true}
		for _, wrap := range req.Wraps {
			domains[wrap.Domain] = true
		}
		for _, member := range relay.members {
			if member.Status == StatusActive && member.Sites != "*" {
				for _, site := range strings.Split(member.Sites, ",") {
					domains[site] = true
				}
			}
		}
		var expected, given []string
		for domain := range domains {
			for _, member := range relay.members {
				if member.Status == StatusActive && ClaimCoversDomain(member.Sites, domain) {
					expected = append(expected, domain+"/"+member.Kid)
				}
			}
		}
		for _, wrap := range req.Wraps {
			given = append(given, wrap.Domain+"/"+wrap.Kid)
		}
		slices.Sort(expected)
		slices.Sort(given)
		if !slices.Equal(expected, given) {
			return nil, fail(409, "members_changed"), true
		}
		for _, wrap := range req.Wraps {
			kid := wrap.Kid
			wrap.Epoch, wrap.By = req.Epoch, caller.Kid
			relay.putWrap(kid, wrap)
		}
		relay.epoch = req.Epoch
		relay.broadcast(Message{T: "rekey", Epoch: req.Epoch})
		return map[string]any{"epoch": req.Epoch}, nil, true
	}
	m := regexp.MustCompile(`^members/([0-9a-f]{32})/(admit|regrant)$`).FindStringSubmatch(rest)
	if m == nil {
		return nil, nil, false
	}
	if !isAdmin {
		return nil, fail(403, "forbidden"), true
	}
	if relay.ownerOnlyAdmit() && caller.Kid != relay.ownerKid && !relay.ignoreOwnerOnly {
		return nil, fail(403, "owner_only_admission"), true
	}
	target := relay.members[m[1]]
	isOwner := caller.Kid == relay.ownerKid
	if m[2] == "regrant" {
		var req RegrantRequest
		_ = json.Unmarshal(body, &req)
		if relay.regrantErr != "" {
			return nil, fail(409, relay.regrantErr), true
		}
		if target == nil || target.Status != StatusActive {
			return nil, fail(409, "not_active"), true
		}
		if !CanRevoke(caller.Role, caller.Sites, target.Role, target.Sites) || (target.Kind == InstallBranch && !isOwner) ||
			!CanGrantKind(caller.Role, caller.Sites, isOwner, req.Role, req.Sites, req.Kind) {
			return nil, fail(403, "forbidden_grant"), true
		}
		if req.IAT <= target.IAT {
			return nil, fail(409, "stale_claim"), true
		}
		if err := relay.checkLimits(target.Kid, req.Sites, req.Kind); err != nil {
			return nil, err, true
		}
		target.Role, target.Sites, target.Kind, target.Issuer, target.IAT, target.ClaimSig = req.Role, req.Sites, req.Kind, caller.Kid, req.IAT, req.ClaimSig
		relay.broadcast(Message{T: "member", Kid: target.Kid, Status: StatusActive})
		return map[string]any{"status": "active"}, nil, true
	}
	var req AdmitRequest
	_ = json.Unmarshal(body, &req)
	if target == nil || target.Status != StatusPending {
		return nil, fail(409, "not_pending"), true
	}
	if req.Role != target.Role || req.Sites != target.Sites || req.Kind != target.Kind ||
		!CanGrantKind(caller.Role, caller.Sites, isOwner, req.Role, req.Sites, req.Kind) {
		return nil, fail(403, "grant_mismatch"), true
	}
	commons := map[int64]bool{}
	for _, wrap := range req.Wraps {
		if wrap.Epoch > relay.epoch || !ClaimCoversDomain(req.Sites, wrap.Domain) || !relay.verifyWrapV2(caller, target.Kid, wrap) {
			return nil, fail(400, "bad_wrap"), true
		}
		if wrap.Domain == DomainCommon {
			commons[wrap.Epoch] = true
		}
	}
	if err := relay.wrapConflict(target.Kid, req.Wraps); err != nil {
		return nil, err, true
	}
	// A re-joining member keeps the wraps it had: only the missing ones come.
	for _, known := range relay.wraps[target.Kid] {
		if known.Domain == DomainCommon {
			commons[known.Epoch] = true
		}
	}
	for epoch := int64(1); epoch <= relay.epoch; epoch++ {
		if !commons[epoch] {
			return nil, fail(400, "bad_request"), true
		}
	}
	if err := relay.checkLimits(target.Kid, req.Sites, req.Kind); err != nil {
		return nil, err, true
	}
	target.Status, target.Issuer, target.IAT, target.ClaimSig = StatusActive, caller.Kid, req.IAT, req.ClaimSig
	for _, wrap := range req.Wraps {
		wrap.By = caller.Kid
		relay.putWrap(target.Kid, wrap)
	}
	relay.broadcast(Message{T: "member", Kid: target.Kid, Status: StatusActive})
	return map[string]any{"status": "active"}, nil, true
}

// postSignal implements POST /signals (V3.1) for the fake relay.
func (relay *fakeRelay) postSignal(caller *Member, body []byte) (any, *relayError) {
	if caller.Status != StatusActive {
		return nil, fail(403, "forbidden")
	}
	var signal Signal
	if err := json.Unmarshal(body, &signal); err != nil || signal.From != "" {
		return nil, fail(400, "bad_request")
	}
	if !ValidSignalKind(signal.Kind) || signal.Domain != DomainCommon {
		return nil, fail(400, "bad_kind")
	}
	if signal.To != SignalToAll {
		if target := relay.members[signal.To]; target == nil || target.Status != StatusActive {
			return nil, fail(404, "unknown_recipient")
		}
	}
	ct, err := UnB64(signal.CT)
	if err != nil || len(ct) > MaxSignalCiphertext {
		return nil, fail(413, "too_large")
	}
	sig, _ := UnB64(signal.Sig)
	sigPub, _ := UnB64(caller.SigPub)
	if !Verify(sigPub, CanonicalSignal(relay.room, signal.ID, caller.Kid, signal.To, signal.Kind, signal.TS, ct), sig) {
		return nil, fail(400, "bad_signature")
	}
	signal.From = caller.Kid
	if relay.signalSeqs {
		relay.signalSeq++
		signal.Seq = relay.signalSeq
	}
	if relay.forgeFrom != "" {
		signal.From = relay.forgeFrom
	}
	relay.signals = append(relay.signals, signal)
	relay.wakePolls()
	if len(relay.signals) > 500 {
		relay.signals = relay.signals[1:]
	}
	served := relay.servedSignal(signal)
	data, _ := json.Marshal(Message{T: "signal", Signal: &served})
	for conn, kid := range relay.subs {
		if kid == caller.Kid || (signal.To != SignalToAll && signal.To != kid) {
			continue
		}
		for range 1 + boolCount(relay.pushTwice) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = conn.Write(ctx, websocket.MessageText, data)
			cancel()
		}
	}
	return map[string]any{"id": signal.ID}, nil
}

func (relay *fakeRelay) servedSignal(signal Signal) Signal {
	if relay.tamperSignals {
		ct, _ := UnB64(signal.CT)
		ct[len(ct)-1] ^= 1
		signal.CT = B64(ct)
	}
	return signal
}

func boolCount(b bool) int {
	if b {
		return 1
	}
	return 0
}

// signedRequest checks the signature headers of any request (relay.mu held):
// a member's key, a self-signed register/join body key, or a throwaway key
// in X-Paie-Pub (key backup read). The nonce is consumed by authenticate.
func (relay *fakeRelay) signedRequest(r *http.Request, body []byte) bool {
	kid := r.Header.Get("X-Paie-Kid")
	ts, err := strconv.ParseInt(r.Header.Get("X-Paie-Ts"), 10, 64)
	nonce := r.Header.Get("X-Paie-Nonce")
	sig, sigErr := UnB64(r.Header.Get("X-Paie-Sig"))
	if kid == "" || err != nil || nonce == "" || sigErr != nil {
		return false
	}
	var keys [][]byte
	if member := relay.members[kid]; member != nil {
		key, _ := UnB64(member.SigPub)
		keys = append(keys, key)
	}
	if pub, err := UnB64(r.Header.Get("X-Paie-Pub")); err == nil && len(pub) > 0 {
		keys = append(keys, pub)
	}
	keys = append(keys, relay.deviceSigPubs(kid)...)
	var probe struct {
		Member MemberKeys `json:"member"`
	}
	if json.Unmarshal(body, &probe) == nil && probe.Member.SigPub != "" {
		key, _ := UnB64(probe.Member.SigPub)
		keys = append(keys, key)
	}
	canonical := CanonicalRequest(r.Method, r.URL.Path, r.URL.RawQuery, ts, nonce, body)
	for _, key := range keys {
		if len(key) == 32 && KidOf(key) == kid && Verify(key, canonical, sig) {
			return true
		}
	}
	return false
}

// poll implements GET /poll (V3.7): waits for events after `after` or
// signals for the caller after `signalsAfter`, up to `wait` seconds.
func (relay *fakeRelay) poll(w http.ResponseWriter, r *http.Request) {
	relay.mu.Lock()
	caller, err := relay.authenticate(r, nil, nil)
	if err == nil && caller.Status != StatusActive {
		err = fail(403, "forbidden")
	}
	if err != nil {
		relay.mu.Unlock()
		w.WriteHeader(http.StatusNotFound)
		return
	}
	relay.polls++
	if relay.noPoll {
		relay.mu.Unlock()
		w.WriteHeader(http.StatusNotFound)
		return
	}
	query := r.URL.Query()
	after, _ := strconv.ParseInt(query.Get("after"), 10, 64)
	signalsAfter, _ := strconv.ParseInt(query.Get("signalsAfter"), 10, 64)
	wait, _ := strconv.Atoi(query.Get("wait"))
	wait = min(max(wait, 0), relay.pollMaxWait)
	relay.mu.Unlock()
	deadline := time.After(time.Duration(wait) * time.Second)
	for {
		relay.mu.Lock()
		result := PollResult{Events: []Event{}, Signals: []Signal{}, Head: relay.head, Epoch: relay.epoch}
		for _, event := range relay.events {
			if event.Seq > after && len(result.Events) < 200 {
				result.Events = append(result.Events, relay.served(event))
			}
		}
		result.More = len(result.Events) == 200
		for _, signal := range relay.signals {
			if relay.signalAfter(signal, signalsAfter) && signal.From != caller.Kid && (signal.To == SignalToAll || signal.To == caller.Kid) {
				result.Signals = append(result.Signals, relay.servedSignal(signal))
			}
		}
		if relay.signalSeqs {
			result.SignalsCursor = relay.signalSeq
		}
		wake := relay.wake
		relay.mu.Unlock()
		if len(result.Events) > 0 || len(result.Signals) > 0 {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(result)
			return
		}
		select {
		case <-wake:
		case <-deadline:
			result.Head, result.Epoch = Head{}, 0
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(result)
			return
		case <-r.Context().Done():
			return
		}
	}
}

// signalAfter: a cursor below 10^12 is a seq (newer relay), else a time.
func (relay *fakeRelay) signalAfter(signal Signal, after int64) bool {
	if relay.signalSeqs && after < seqCursorLimit {
		return signal.Seq > after
	}
	return signal.TS > after
}
