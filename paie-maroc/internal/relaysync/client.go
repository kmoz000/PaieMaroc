package relaysync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// Client talks to the relay on behalf of one identity in one room.
type Client struct {
	BaseURL  string
	Room     string
	Identity *Identity
	HTTP     *http.Client
	Now      func() time.Time
	// AppProof, when set, adds the per-release app proof (PROTOCOL.md V3.8) to
	// every signed request. Nil on dev builds.
	AppProof *AppReleaseSigner
}

// APIError is a non-2xx relay answer.
type APIError struct {
	Status     int
	Code       string
	Message    string
	Head       *Head
	RetryAfter time.Duration
	// Epoch / Domain: the key slot named by 409 wrap_exists (V2.10).
	Epoch  int64
	Domain string
}

func (err *APIError) Error() string {
	if err.Message != "" {
		return fmt.Sprintf("relais: %s (%s)", err.Message, err.Code)
	}
	return fmt.Sprintf("relais: HTTP %d %s", err.Status, err.Code)
}

// IsAPIError reports whether err is a relay error with the given code.
func IsAPIError(err error, code string) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Code == code
}

// RoomSettings are the operator-controlled settings.
type RoomSettings struct {
	RateLimitBps     int64 `json:"rateLimitBps"`
	TokenMaxUses     int64 `json:"tokenMaxUses"`
	BackupEnabled    bool  `json:"backupEnabled"`
	BackupQuotaBytes int64 `json:"backupQuotaBytes"`
	BackupUsedBytes  int64 `json:"backupUsedBytes"`
	Suspended        bool  `json:"suspended"`
}

// RoomState is GET /state.
type RoomState struct {
	Room     string       `json:"room"`
	OwnerKid string       `json:"ownerKid"`
	Salt     string       `json:"salt"`
	Label    string       `json:"label"`
	Epoch    int64        `json:"epoch"`
	Head     Head         `json:"head"`
	Settings RoomSettings `json:"settings"`
	Me       Member       `json:"me"`
	Members  []Member     `json:"members"`
	// Owner-signed policy statements (absent on relays older than policies).
	Policies []Policy `json:"policies"`
	// The whole owner policy chain, oldest first (absent on older relays).
	PolicyChain []PolicyStatement `json:"policyChain"`
	// Protocol of the room (absent or 1: v1).
	Protocol int `json:"protocol"`
	// Limits and Usage are published for v2 rooms (V2.2).
	Limits *RoomLimits `json:"limits,omitempty"`
	Usage  *RoomUsage  `json:"usage,omitempty"`
}

// RoomLimits are the operator-set limits of a v2 room (V2.2).
type RoomLimits struct {
	MaxClonesPerSite        int `json:"maxClonesPerSite"`
	MaxBranchSites          int `json:"maxBranchSites"`
	MaxUsersPerInstallation int `json:"maxUsersPerInstallation"`
}

// RoomUsage is the room's current use of its limits (V2.2): active members
// per site set ("*" for main-site devices) and distinct branch site ids.
type RoomUsage struct {
	Clones      map[string]int `json:"clones"`
	BranchSites int            `json:"branchSites"`
}

// DefaultMaxUsersPerInstallation applies without a group or before /state.
const DefaultMaxUsersPerInstallation = 10

// KeyWrap is one wrapped content key.
type KeyWrap struct {
	Epoch int64 `json:"epoch"`
	// Domain is the v2 key domain ("*" or a site id; empty in v1 rooms).
	Domain string `json:"domain,omitempty"`
	Kid    string `json:"kid,omitempty"`
	Wrap   string `json:"wrap"`
	By     string `json:"by,omitempty"`
	Sig    string `json:"sig"`
}

// TokenInfo is a join token as listed by the relay.
type TokenInfo struct {
	ID          string `json:"id"`
	SecretHash  string `json:"secretHash,omitempty"`
	Role        string `json:"role"`
	Sites       string `json:"sites"`
	MaxUses     int64  `json:"maxUses"`
	Uses        int64  `json:"uses"`
	ExpiresAt   int64  `json:"expiresAt"`
	TTLSeconds  int64  `json:"ttlSeconds,omitempty"`
	CreatedBy   string `json:"createdBy,omitempty"`
	Revoked     bool   `json:"revoked"`
	Sealed      string `json:"sealed"`
	SealedEpoch int64  `json:"sealedEpoch"`
	// Kind is the installation kind of a v2 token (clone or branch).
	Kind string `json:"kind,omitempty"`
}

// MemberKeys is the public part sent on register/join.
type MemberKeys struct {
	SigPub string `json:"sigPub"`
	XPub   string `json:"xPub"`
	KEMPub string `json:"kemPub"`
	Label  string `json:"label"`
}

// KeysFor encodes an identity's public keys.
func KeysFor(identity *Identity, label string) MemberKeys {
	keys := identity.Public()
	return MemberKeys{SigPub: B64(keys.Sig), XPub: B64(keys.X), KEMPub: B64(keys.KEM), Label: label}
}

// EventsPage is GET /events.
type EventsPage struct {
	Events []Event `json:"events"`
	Head   Head    `json:"head"`
	More   bool    `json:"more"`
}

func (client *Client) now() time.Time {
	if client.Now != nil {
		return client.Now()
	}
	return CorrectedNow()
}

func (client *Client) httpClient() *http.Client {
	if client.HTTP != nil {
		return client.HTTP
	}
	return defaultHTTPClient()
}

func (client *Client) roomPath(suffix string) string {
	return "/v1/rooms/" + client.Room + suffix
}

func (client *Client) signedHeaders(method, path, rawQuery string, body []byte) http.Header {
	ts := client.now().UnixMilli()
	tsStr := strconv.FormatInt(ts, 10)
	nonce := B64(randomBytes(16))
	header := http.Header{}
	header.Set("X-Paie-Kid", client.Identity.Kid())
	header.Set("X-Paie-Ts", tsStr)
	header.Set("X-Paie-Nonce", nonce)
	header.Set("X-Paie-Sig", B64(client.Identity.Sign(CanonicalRequest(method, path, rawQuery, ts, nonce, body))))
	if client.AppProof != nil {
		pathAndQuery := path
		if rawQuery != "" {
			pathAndQuery = path + "?" + rawQuery
		}
		header.Set("X-Radex-App", client.AppProof.Kid())
		header.Set("X-Radex-App-Proof", client.AppProof.proof(method, client.host(), pathAndQuery, tsStr, nonce, body))
	}
	return header
}

// host is the URL authority used against the relay, as the app proof signs it.
func (client *Client) host() string {
	if u, err := url.Parse(client.BaseURL); err == nil {
		return u.Host
	}
	return ""
}

func (client *Client) do(ctx context.Context, method, path string, query url.Values, payload, out any) error {
	var body []byte
	if payload != nil {
		var err error
		if body, err = json.Marshal(payload); err != nil {
			return err
		}
	}
	return client.doRaw(ctx, method, path, query, body, "application/json", out)
}

func (client *Client) doRaw(ctx context.Context, method, path string, query url.Values, body []byte, contentType string, out any) error {
	rawQuery := query.Encode()
	target := strings.TrimRight(client.BaseURL, "/") + path
	if rawQuery != "" {
		target += "?" + rawQuery
	}
	request, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header = client.signedHeaders(method, path, rawQuery, body)
	if body != nil {
		request.Header.Set("Content-Type", contentType)
	}
	response, err := client.httpClient().Do(request)
	if err != nil {
		return fmt.Errorf("relais injoignable: %w", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		return err
	}
	if response.StatusCode >= 300 {
		apiErr := decodeAPIError(response, data)
		// A refusal for the request's time (clock_skew, or the silent 404 of
		// an app proof out of its window) right when the relay's clock shows
		// this poste is off: signed again once with the corrected time.
		if client.Now == nil && learnClock(response, time.Now()) && !retried(ctx) && skewRefusal(apiErr) {
			return client.doRaw(context.WithValue(ctx, retriedKey{}, true), method, path, query, body, contentType, out)
		}
		if warning := ClockWarning(); warning != "" && skewRefusal(apiErr) {
			return fmt.Errorf("%s (%w)", warning, apiErr)
		}
		return apiErr
	}
	if client.Now == nil {
		learnClock(response, time.Now())
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("réponse du relais illisible: %w", err)
		}
	}
	return nil
}

type retriedKey struct{}

func retried(ctx context.Context) bool { done, _ := ctx.Value(retriedKey{}).(bool); return done }

// skewRefusal: a refusal that a wrong clock explains.
func skewRefusal(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && (apiErr.Code == "clock_skew" || apiErr.Code == "refused")
}

// ErrRelayRefused is the silent relay's answer (V3.6): an empty 404 to any
// request it does not accept (unsigned, unknown member, unknown route).
const silentRefusal = "relais injoignable ou requête refusée"

func decodeAPIError(response *http.Response, data []byte) error {
	apiErr := &APIError{Status: response.StatusCode}
	if response.StatusCode == http.StatusNotFound && len(bytes.TrimSpace(data)) == 0 {
		apiErr.Code, apiErr.Message = "refused", silentRefusal
		return apiErr
	}
	var decoded struct {
		Error   string `json:"error"`
		Message string `json:"message"`
		Head    *Head  `json:"head"`
		Epoch   int64  `json:"epoch"`
		Domain  string `json:"domain"`
	}
	if json.Unmarshal(data, &decoded) == nil {
		apiErr.Code, apiErr.Message, apiErr.Head = decoded.Error, decoded.Message, decoded.Head
		apiErr.Epoch, apiErr.Domain = decoded.Epoch, decoded.Domain
	}
	if seconds, err := strconv.Atoi(response.Header.Get("Retry-After")); err == nil {
		apiErr.RetryAfter = time.Duration(seconds) * time.Second
	}
	return apiErr
}

// RegisterRequest is the body of POST /register.
type RegisterRequest struct {
	Salt   string     `json:"salt"`
	Label  string     `json:"label"`
	Member MemberKeys `json:"member"`
	Claim  struct {
		IAT int64  `json:"iat"`
		Sig string `json:"sig"`
	} `json:"claim"`
	Wrap struct {
		Wrap string `json:"wrap"`
		Sig  string `json:"sig"`
	} `json:"wrap"`
}

// Register creates the room. It returns the content key of epoch 1.
func (client *Client) Register(ctx context.Context, salt []byte, roomLabel, memberLabel string) ([]byte, error) {
	keys := client.Identity.Public()
	if RoomID(keys.Sig, salt) != client.Room {
		return nil, errors.New("relaysync: identifiant de salle incohérent")
	}
	contentKey := NewContentKey()
	var body RegisterRequest
	body.Salt = B64(salt)
	body.Label = roomLabel
	body.Member = KeysFor(client.Identity, memberLabel)
	body.Claim.IAT = client.now().UnixMilli()
	body.Claim.Sig = B64(SignClaim(client.Identity, client.Room, client.Identity.Kid(), RoleOwner, "*", keys, body.Claim.IAT))
	wrap, sig, err := WrapFor(client.Identity, keys, client.Room, 1, contentKey)
	if err != nil {
		return nil, err
	}
	body.Wrap.Wrap, body.Wrap.Sig = wrap, sig
	if err := client.do(ctx, http.MethodPost, client.roomPath("/register"), nil, body, nil); err != nil {
		return nil, err
	}
	return contentKey, nil
}

// RegisterRequestV2 is the body of POST /register for a v2 room (V2.7).
type RegisterRequestV2 struct {
	Salt     string     `json:"salt"`
	Label    string     `json:"label"`
	Protocol int        `json:"protocol"`
	Kind     string     `json:"kind"`
	Member   MemberKeys `json:"member"`
	Claim    struct {
		IAT int64  `json:"iat"`
		Sig string `json:"sig"`
	} `json:"claim"`
	Wraps []KeyWrap `json:"wraps"`
}

// RegisterV2 creates a v2 room (kind main, claim2) and returns the common
// domain key of epoch 1; site domain keys are added later with POST /wraps.
func (client *Client) RegisterV2(ctx context.Context, salt []byte, roomLabel, memberLabel string) ([]byte, error) {
	keys := client.Identity.Public()
	if RoomID(keys.Sig, salt) != client.Room {
		return nil, errors.New("relaysync: identifiant de salle incohérent")
	}
	contentKey := NewContentKey()
	body := RegisterRequestV2{Salt: B64(salt), Label: roomLabel, Protocol: ProtocolV2, Kind: InstallMain, Member: KeysFor(client.Identity, memberLabel)}
	body.Claim.IAT = client.now().UnixMilli()
	body.Claim.Sig = B64(SignClaimV2(client.Identity, client.Room, client.Identity.Kid(), RoleOwner, "*", keys, body.Claim.IAT, InstallMain))
	wrap, sig, err := WrapForV2(client.Identity, keys, client.Room, 1, DomainCommon, contentKey)
	if err != nil {
		return nil, err
	}
	body.Wraps = []KeyWrap{{Domain: DomainCommon, Wrap: wrap, Sig: sig}}
	if err := client.do(ctx, http.MethodPost, client.roomPath("/register"), nil, body, nil); err != nil {
		return nil, err
	}
	return contentKey, nil
}

// AddWraps publishes wraps of existing epochs (POST /wraps, V2.3).
func (client *Client) AddWraps(ctx context.Context, wraps []KeyWrap) error {
	return client.do(ctx, http.MethodPost, client.roomPath("/wraps"), nil, map[string]any{"wraps": wraps}, nil)
}

// RegrantRequest is the body of POST /members/<kid>/regrant (V2.5, V2.7).
type RegrantRequest struct {
	Role     string `json:"role"`
	Sites    string `json:"sites"`
	Kind     string `json:"kind"`
	IAT      int64  `json:"iat"`
	ClaimSig string `json:"claimSig"`
}

// Regrant replaces an active member's claim.
func (client *Client) Regrant(ctx context.Context, kid string, request RegrantRequest) error {
	return client.do(ctx, http.MethodPost, client.roomPath("/members/"+kid+"/regrant"), nil, request, nil)
}

// Join presents a token; the member stays pending until an admin admits it.
func (client *Client) Join(ctx context.Context, token JoinToken, label string) error {
	macSecret, err := UnB64(token.MACSecret)
	if err != nil {
		return err
	}
	keys := client.Identity.Public()
	body := map[string]any{
		"tokenId": token.TokenID,
		"secret":  token.RelaySecret,
		"member":  KeysFor(client.Identity, label),
		"joinMac": B64(JoinMAC(macSecret, client.Room, token.TokenID, client.Identity.Kid(), KeysHash(keys))),
	}
	return client.do(ctx, http.MethodPost, client.roomPath("/join"), nil, body, nil)
}

// State fetches the room state.
func (client *Client) State(ctx context.Context) (RoomState, error) {
	var state RoomState
	err := client.do(ctx, http.MethodGet, client.roomPath("/state"), nil, nil, &state)
	return state, err
}

// Keys fetches the wraps addressed to this member.
func (client *Client) Keys(ctx context.Context) ([]KeyWrap, error) {
	var out struct {
		Wraps []KeyWrap `json:"wraps"`
	}
	err := client.do(ctx, http.MethodGet, client.roomPath("/keys"), nil, nil, &out)
	return out.Wraps, err
}

// Rekey publishes a new epoch.
func (client *Client) Rekey(ctx context.Context, epoch int64, wraps []KeyWrap) error {
	return client.do(ctx, http.MethodPost, client.roomPath("/keys"), nil, map[string]any{"epoch": epoch, "wraps": wraps}, nil)
}

// CreateToken registers a join token.
func (client *Client) CreateToken(ctx context.Context, token TokenInfo) (TokenInfo, error) {
	var out TokenInfo
	err := client.do(ctx, http.MethodPost, client.roomPath("/tokens"), nil, token, &out)
	return out, err
}

// Tokens lists join tokens.
func (client *Client) Tokens(ctx context.Context) ([]TokenInfo, error) {
	var out struct {
		Tokens []TokenInfo `json:"tokens"`
	}
	err := client.do(ctx, http.MethodGet, client.roomPath("/tokens"), nil, nil, &out)
	return out.Tokens, err
}

// RevokeToken disables a token.
func (client *Client) RevokeToken(ctx context.Context, id string) error {
	return client.do(ctx, http.MethodDelete, client.roomPath("/tokens/"+url.PathEscape(id)), nil, nil, nil)
}

// Policy is an owner-signed group policy statement (PROTOCOL.md §4).
type Policy struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	TS    int64  `json:"ts"`
	Sig   string `json:"sig"`
}

// PolicyStatement is an owner-signed statement of the policy chain
// (PAIE-POLICY-v2, PROTOCOL.md §4). Admitted is the sorted snapshot of
// admin-admitted members taken when ownerOnlyAdmit is turned on (empty for
// "0").
type PolicyStatement struct {
	V        int      `json:"v"`
	Seq      int64    `json:"seq"`
	Prev     string   `json:"prev"`
	Name     string   `json:"name"`
	Value    string   `json:"value"`
	TS       int64    `json:"ts"`
	Admitted []string `json:"admitted"`
	Sig      string   `json:"sig"`
}

// Canonical is the signed form of the statement.
func (statement PolicyStatement) Canonical(room string) string {
	return CanonicalPolicyV2(room, statement.Seq, statement.Prev, statement.Name, statement.Value, statement.TS, AdmittedHash(statement.Admitted))
}

// Hash links the next statement to this one.
func (statement PolicyStatement) Hash(room string) string {
	return PolicyHash(statement.Canonical(room))
}

// PolicyOwnerOnlyAdmit: "1" when only the owner may admit new instances.
const PolicyOwnerOnlyAdmit = "ownerOnlyAdmit"

// SetPolicy publishes an owner-signed policy statement.
func (client *Client) SetPolicy(ctx context.Context, policy Policy) error {
	return client.do(ctx, http.MethodPost, client.roomPath("/policy"), nil, policy, nil)
}

// AppendPolicy publishes the next statement of the owner policy chain.
func (client *Client) AppendPolicy(ctx context.Context, statement PolicyStatement) error {
	return client.do(ctx, http.MethodPost, client.roomPath("/policy"), nil, statement, nil)
}

// AdmitRequest is the body of POST /members/<kid>/admit.
type AdmitRequest struct {
	Role     string    `json:"role"`
	Sites    string    `json:"sites"`
	Kind     string    `json:"kind,omitempty"` // v2 rooms
	IAT      int64     `json:"iat"`
	ClaimSig string    `json:"claimSig"`
	Wraps    []KeyWrap `json:"wraps"`
}

// Admit activates a pending member.
func (client *Client) Admit(ctx context.Context, kid string, request AdmitRequest) error {
	return client.do(ctx, http.MethodPost, client.roomPath("/members/"+kid+"/admit"), nil, request, nil)
}

// Revoke removes a member with a signed statement: kid may author nothing after afterSeq.
func (client *Client) Revoke(ctx context.Context, kid string, afterSeq, ts int64) error {
	body := map[string]any{"afterSeq": afterSeq, "ts": ts, "sig": SignRevocation(client.Identity, client.Room, kid, afterSeq, ts)}
	return client.do(ctx, http.MethodPost, client.roomPath("/members/"+kid+"/revoke"), nil, body, nil)
}

// PostEvent appends an event; a fork returns an *APIError with code "conflict".
func (client *Client) PostEvent(ctx context.Context, event Event) (Event, error) {
	body := event
	body.Author, body.Hash = "", ""
	var out struct {
		Event Event `json:"event"`
	}
	err := client.do(ctx, http.MethodPost, client.roomPath("/events"), nil, body, &out)
	return out.Event, err
}

// Events fetches the chain after seq.
func (client *Client) Events(ctx context.Context, after int64, limit int) (EventsPage, error) {
	var page EventsPage
	query := url.Values{"after": {strconv.FormatInt(after, 10)}, "limit": {strconv.Itoa(limit)}}
	err := client.do(ctx, http.MethodGet, client.roomPath("/events"), query, nil, &page)
	return page, err
}

// Message is a WebSocket push.
type Message struct {
	T      string `json:"t"`
	Head   *Head  `json:"head,omitempty"`
	Event  *Event `json:"event,omitempty"`
	Epoch  int64  `json:"epoch,omitempty"`
	Kid    string `json:"kid,omitempty"`
	Status string `json:"status,omitempty"`
	// Signal is a V3.1 push ({"t":"signal","signal":{…}}).
	Signal *Signal `json:"signal,omitempty"`
}

// WebSocket liveness: a ping every wsPingEvery; a socket silent for
// wsSilenceLimit (two pongs missed) is closed.
var (
	wsPingEvery    = 30 * time.Second
	wsSilenceLimit = 75 * time.Second
)

// Subscribe opens the push channel. Messages are delivered until ctx ends or
// the connection drops; the returned channel is then closed.
func (client *Client) Subscribe(ctx context.Context) (<-chan Message, error) {
	path := client.roomPath("/ws")
	target := strings.TrimRight(client.BaseURL, "/") + path
	target = strings.Replace(strings.Replace(target, "https://", "wss://", 1), "http://", "ws://", 1)
	conn, response, err := websocket.Dial(ctx, target, &websocket.DialOptions{
		HTTPClient: tcpClient(client.httpClient()),
		HTTPHeader: client.signedHeaders(http.MethodGet, path, "", nil),
	})
	if client.Now == nil {
		learnClock(response, time.Now())
	}
	if err != nil {
		return nil, fmt.Errorf("connexion temps réel: %w", err)
	}
	conn.SetReadLimit(2 << 20)
	messages := make(chan Message, 16)
	go func() {
		defer close(messages)
		defer conn.CloseNow()
		pingCtx, stop := context.WithCancel(ctx)
		defer stop()
		// The relay answers every "ping" (auto-response). Nothing read for
		// wsSilenceLimit: the socket is half-open (sleep/resume, a NAT or
		// proxy dropped it) and would never deliver again; close it so the
		// session reconnects.
		var lastRead atomic.Int64
		lastRead.Store(time.Now().UnixNano())
		go func() {
			ticker := time.NewTicker(wsPingEvery)
			defer ticker.Stop()
			for {
				select {
				case <-pingCtx.Done():
					return
				case <-ticker.C:
					if time.Since(time.Unix(0, lastRead.Load())) > wsSilenceLimit {
						conn.CloseNow()
						return
					}
					writeCtx, cancel := context.WithTimeout(pingCtx, 10*time.Second)
					_ = conn.Write(writeCtx, websocket.MessageText, []byte("ping"))
					cancel()
				}
			}
		}()
		for {
			kind, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			lastRead.Store(time.Now().UnixNano())
			if kind != websocket.MessageText || string(data) == "pong" {
				continue
			}
			var message Message
			if json.Unmarshal(data, &message) != nil {
				continue
			}
			select {
			case messages <- message:
			case <-ctx.Done():
				return
			}
		}
	}()
	return messages, nil
}
