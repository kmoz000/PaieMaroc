package relaysync

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// fixedIdentity returns a deterministic identity for known-answer tests.
func fixedIdentity(t testing.TB, fill byte) *Identity {
	t.Helper()
	identity, err := IdentityFromSeeds(IdentitySeeds{
		Ed25519: bytes.Repeat([]byte{fill}, 32),
		X25519:  bytes.Repeat([]byte{fill + 1}, 32),
		MLKEM:   bytes.Repeat([]byte{fill + 2}, 64),
	})
	if err != nil {
		t.Fatal(err)
	}
	return identity
}

// vectors is shared with relay/test/vectors.json so the Worker proves it
// verifies exactly what the Go client signs.
type vectors struct {
	SigPub       string `json:"sigPub"`
	XPub         string `json:"xPub"`
	KEMPub       string `json:"kemPub"`
	Kid          string `json:"kid"`
	KeysHash     string `json:"keysHash"`
	Salt         string `json:"salt"`
	Room         string `json:"room"`
	RequestPath  string `json:"requestPath"`
	RequestQuery string `json:"requestQuery"`
	RequestBody  string `json:"requestBody"`
	RequestTS    int64  `json:"requestTs"`
	RequestNonce string `json:"requestNonce"`
	RequestCanon string `json:"requestCanonical"`
	RequestSig   string `json:"requestSig"`
	ClaimIAT     int64  `json:"claimIat"`
	ClaimCanon   string `json:"claimCanonical"`
	ClaimSig     string `json:"claimSig"`
	EventCT      string `json:"eventCt"`
	EventTS      int64  `json:"eventTs"`
	EventCanon   string `json:"eventCanonical"`
	EventSig     string `json:"eventSig"`
	EventHash    string `json:"eventHash"`
	WrapCanon    string `json:"wrapCanonical"`
	WrapSig      string `json:"wrapSig"`
	RevokeCanon  string `json:"revokeCanonical"`
	RevokeSig    string `json:"revokeSig"`
	PolicyCanon  string `json:"policyCanonical"`
	PolicySig    string `json:"policySig"`
	// Policy chain v2: an "on" statement with a two-member snapshot linked
	// to the v1 statement above, then an "off" with an empty snapshot.
	PolicyV2OnCanon   string `json:"policyV2OnCanonical"`
	PolicyV2OnSig     string `json:"policyV2OnSig"`
	PolicyV2OnHash    string `json:"policyV2OnHash"`
	PolicyV2OffCanon  string `json:"policyV2OffCanonical"`
	PolicyV2OffSig    string `json:"policyV2OffSig"`
	PolicyV2EmptyHash string `json:"policyV2EmptyAdmittedHash"`
	PolicyV1LinkHash  string `json:"policyV1Hash"`
	// Known answer for the hybrid KEM: Wrap was produced once by WrapKey
	// (randomised) and must keep unwrapping to WrapKey with the fixed seeds.
	Wrap       string `json:"wrap"`
	WrappedKey string `json:"wrappedKey"`
}

func computeVectors(t *testing.T) vectors {
	identity := fixedIdentity(t, 7)
	keys := identity.Public()
	salt := bytes.Repeat([]byte{9}, 16)
	room := RoomID(keys.Sig, salt)
	v := vectors{
		SigPub: B64(keys.Sig), XPub: B64(keys.X), KEMPub: B64(keys.KEM),
		Kid: identity.Kid(), KeysHash: KeysHash(keys), Salt: B64(salt), Room: room,
		RequestPath: "/v1/rooms/" + room + "/events", RequestQuery: "after=0&limit=200",
		RequestBody: `{"x":1}`, RequestTS: 1765500000000, RequestNonce: B64(bytes.Repeat([]byte{3}, 16)),
		ClaimIAT: 1765500000001, EventTS: 1765500000002,
	}
	v.RequestCanon = CanonicalRequest("GET", v.RequestPath, v.RequestQuery, v.RequestTS, v.RequestNonce, []byte(v.RequestBody))
	v.RequestSig = B64(identity.Sign(v.RequestCanon))
	v.ClaimCanon = CanonicalClaim(room, v.Kid, RoleOwner, "*", v.KeysHash, v.Kid, v.ClaimIAT)
	v.ClaimSig = B64(identity.Sign(v.ClaimCanon))
	ct := bytes.Repeat([]byte{0xAB}, 40)
	v.EventCT = B64(ct)
	v.EventCanon = CanonicalEvent(room, 1, GenesisHash, v.Kid, v.EventTS, 1, ScopePayroll, ct)
	eventSig := identity.Sign(v.EventCanon)
	v.EventSig = B64(eventSig)
	v.EventHash = EventHash(v.EventCanon, eventSig)
	wrapBytes := bytes.Repeat([]byte{0x5A}, wrapSize)
	v.WrapCanon = CanonicalWrapSig(room, 1, v.Kid, wrapBytes)
	v.WrapSig = B64(identity.Sign(v.WrapCanon))
	v.RevokeCanon = CanonicalRevocation(room, v.Kid, v.Kid, 41, 1765500000003)
	v.RevokeSig = SignRevocation(identity, room, v.Kid, 41, 1765500000003)
	v.PolicyCanon = CanonicalPolicy(room, PolicyOwnerOnlyAdmit, "1", 1765500000004)
	v.PolicySig = B64(identity.Sign(v.PolicyCanon))
	v.PolicyV1LinkHash = PolicyHash(v.PolicyCanon)
	on := PolicyStatement{V: 2, Seq: 1, Prev: v.PolicyV1LinkHash, Name: PolicyOwnerOnlyAdmit, Value: "1", TS: 1765500000005,
		Admitted: []string{"0123456789abcdef0123456789abcdef", "fedcba9876543210fedcba9876543210"}}
	v.PolicyV2OnCanon = on.Canonical(room)
	v.PolicyV2OnSig = B64(identity.Sign(v.PolicyV2OnCanon))
	v.PolicyV2OnHash = on.Hash(room)
	off := PolicyStatement{V: 2, Seq: 2, Prev: v.PolicyV2OnHash, Name: PolicyOwnerOnlyAdmit, Value: "0", TS: 1765500000006, Admitted: []string{}}
	v.PolicyV2OffCanon = off.Canonical(room)
	v.PolicyV2OffSig = B64(identity.Sign(v.PolicyV2OffCanon))
	v.PolicyV2EmptyHash = AdmittedHash(nil)
	return v
}

func TestProtocolVectors(t *testing.T) {
	got := computeVectors(t)
	path := filepath.Join("testdata", "vectors.json")
	if os.Getenv("PAIE_UPDATE_VECTORS") == "1" {
		identity := fixedIdentity(t, 7)
		key := bytes.Repeat([]byte{0x42}, 32)
		wrap, err := WrapKey(identity.Public(), got.Room, 1, got.Kid, key)
		if err != nil {
			t.Fatal(err)
		}
		got.Wrap, got.WrappedKey = B64(wrap), hex.EncodeToString(key)
		data, _ := json.MarshalIndent(got, "", "  ")
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		for _, target := range []string{path, filepath.Join("..", "..", "..", "relay", "test", "vectors.json")} {
			if err := os.WriteFile(target, append(data, '\n'), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		got.Wrap, got.WrappedKey = "", ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("vectors missing (run with PAIE_UPDATE_VECTORS=1): %v", err)
	}
	var want vectors
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	wrap, key := want.Wrap, want.WrappedKey
	want.Wrap, want.WrappedKey = "", ""
	if got != want {
		t.Fatalf("protocol vectors changed:\n got %+v\nwant %+v", got, want)
	}
	// Known-answer decapsulation with the fixed seeds.
	rawWrap, err := UnB64(wrap)
	if err != nil {
		t.Fatal(err)
	}
	unwrapped, err := fixedIdentity(t, 7).UnwrapKey(rawWrap, got.Room, 1)
	if err != nil {
		t.Fatalf("known-answer unwrap: %v", err)
	}
	if hex.EncodeToString(unwrapped) != key {
		t.Fatalf("known-answer key mismatch")
	}
}

func TestWrapRoundTripAndTamper(t *testing.T) {
	recipient := NewIdentity()
	other := NewIdentity()
	key := NewContentKey()
	room := "0123456789abcdef0123456789abcdef"
	wrap, err := WrapKey(recipient.Public(), room, 3, recipient.Kid(), key)
	if err != nil {
		t.Fatal(err)
	}
	if len(wrap) != wrapSize {
		t.Fatalf("wrap size %d", len(wrap))
	}
	got, err := recipient.UnwrapKey(wrap, room, 3)
	if err != nil || !bytes.Equal(got, key) {
		t.Fatalf("round trip failed: %v", err)
	}
	cases := map[string]func() ([]byte, error){
		"wrong recipient": func() ([]byte, error) { return other.UnwrapKey(wrap, room, 3) },
		"wrong epoch":     func() ([]byte, error) { return recipient.UnwrapKey(wrap, room, 4) },
		"wrong room":      func() ([]byte, error) { return recipient.UnwrapKey(wrap, "ffffffffffffffffffffffffffffffff", 3) },
		"truncated":       func() ([]byte, error) { return recipient.UnwrapKey(wrap[:len(wrap)-1], room, 3) },
	}
	for _, offset := range []int{1, 40, 33 + 1087, len(wrap) - 1} {
		tampered := bytes.Clone(wrap)
		tampered[offset] ^= 1
		cases["flip byte "+itoa(int64(offset))] = func() ([]byte, error) { return recipient.UnwrapKey(tampered, room, 3) }
	}
	for name, unwrap := range cases {
		if _, err := unwrap(); err == nil {
			t.Errorf("%s: expected failure", name)
		}
	}
}

func TestIdentitySeedsRoundTrip(t *testing.T) {
	identity := NewIdentity()
	again, err := IdentityFromSeeds(identity.Seeds())
	if err != nil {
		t.Fatal(err)
	}
	if again.Kid() != identity.Kid() || KeysHash(again.Public()) != KeysHash(identity.Public()) {
		t.Fatal("identity changed after reload")
	}
	if _, err := IdentityFromSeeds(IdentitySeeds{Ed25519: []byte{1}}); err == nil {
		t.Fatal("short seed accepted")
	}
}

func TestEventSealVerifyAndTamper(t *testing.T) {
	author := NewIdentity()
	key := NewContentKey()
	room := "0123456789abcdef0123456789abcdef"
	plain := []byte(`{"v":1,"id":"x","changes":[]}`)
	event, err := SealEvent(author, room, Head{Seq: 4, Hash: GenesisHash}, 1000, 2, key, ScopePayroll, plain)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyEvent(room, event, author.Public().Sig); err != nil {
		t.Fatal(err)
	}
	if err := VerifyLink(Head{Seq: 4, Hash: GenesisHash}, event); err != nil {
		t.Fatal(err)
	}
	if payload, err := OpenEvent(room, event, key); err != nil || payload.ID != "x" {
		t.Fatalf("open: %v", err)
	}
	mutations := map[string]func(*Event){
		"seq":   func(e *Event) { e.Seq++ },
		"prev":  func(e *Event) { e.Prev = HexSHA256([]byte("x")) },
		"scope": func(e *Event) { e.Scope = ScopeSettings },
		"epoch": func(e *Event) { e.Epoch++ },
		"ts":    func(e *Event) { e.TS++ },
		"ct": func(e *Event) {
			ct, _ := UnB64(e.CT)
			ct[20] ^= 1
			e.CT = B64(ct)
		},
		"sig": func(e *Event) {
			sig, _ := UnB64(e.Sig)
			sig[0] ^= 1
			e.Sig = B64(sig)
		},
	}
	for name, mutate := range mutations {
		tampered := event
		mutate(&tampered)
		if VerifyEvent(room, tampered, author.Public().Sig) == nil {
			t.Errorf("%s tamper accepted by signature check", name)
		}
		// Even with a recomputed hash and a valid signature from someone
		// else, the payload AAD binds the header.
		if name != "sig" && name != "ts" && name != "prev" {
			if _, err := OpenEvent(room, tampered, key); err == nil {
				t.Errorf("%s tamper decrypted", name)
			}
		}
	}
	if VerifyEvent(room, event, NewIdentity().Public().Sig) == nil {
		t.Error("foreign key accepted")
	}
	if VerifyLink(Head{Seq: 5, Hash: GenesisHash}, event) == nil {
		t.Error("fork accepted")
	}
}

type testRoom struct {
	room    string
	salt    []byte
	owner   *Identity
	members []Member
}

func newTestRoom(t *testing.T) *testRoom {
	owner := NewIdentity()
	salt := randomBytes(16)
	room := &testRoom{room: RoomID(owner.Public().Sig, salt), salt: salt, owner: owner}
	room.add(owner, owner, RoleOwner, "*")
	return room
}

func (room *testRoom) add(identity, issuer *Identity, role, sites string) Member {
	keys := identity.Public()
	member := Member{
		Kid: identity.Kid(), Role: role, Sites: sites, Status: StatusActive,
		SigPub: B64(keys.Sig), XPub: B64(keys.X), KEMPub: B64(keys.KEM),
		Issuer: issuer.Kid(), IAT: 5,
		ClaimSig: B64(SignClaim(issuer, room.room, identity.Kid(), role, sites, keys, 5)),
	}
	room.members = append(room.members, member)
	return member
}

func (room *testRoom) roster(t *testing.T) Roster {
	roster, err := VerifyRoster(room.room, B64(room.salt), room.owner.Kid(), room.members)
	if err != nil {
		t.Fatal(err)
	}
	return roster
}

func TestRosterClaimChain(t *testing.T) {
	room := newTestRoom(t)
	admin := NewIdentity()
	paie := NewIdentity()
	siteAdmin := NewIdentity()
	siteClerk := NewIdentity()
	rogueAdmin := NewIdentity()
	wideClerk := NewIdentity()
	outsider := NewIdentity()
	room.add(admin, room.owner, RoleAdmin, "*")
	room.add(paie, admin, RolePaie, "*")
	room.add(siteAdmin, room.owner, RoleAdmin, "SITE-02")
	room.add(siteClerk, siteAdmin, RolePaie, "SITE-02")
	room.add(rogueAdmin, admin, RoleAdmin, "*")      // only the owner grants admin
	room.add(wideClerk, siteAdmin, RolePaie, "*")    // wider than its issuer
	room.add(NewIdentity(), outsider, RolePaie, "*") // issuer not a member
	forged := room.add(NewIdentity(), room.owner, RolePaie, "*")
	room.members[len(room.members)-1].Role = RoleAdmin // altered after signing
	roster := room.roster(t)
	for _, kid := range []string{room.owner.Kid(), admin.Kid(), paie.Kid(), siteAdmin.Kid(), siteClerk.Kid()} {
		if _, ok := roster.Members[kid]; !ok {
			t.Errorf("valid member %s rejected", kid)
		}
	}
	for _, kid := range []string{rogueAdmin.Kid(), wideClerk.Kid(), forged.Kid} {
		if _, ok := roster.Members[kid]; ok {
			t.Errorf("invalid member %s accepted", kid)
		}
	}
	if len(roster.Members) != 5 {
		t.Errorf("roster size %d", len(roster.Members))
	}
	// A relay cannot swap the owner: the room id pins the owner's key.
	impostor := NewIdentity()
	fake := &testRoom{room: room.room, salt: room.salt, owner: impostor}
	fake.add(impostor, impostor, RoleOwner, "*")
	if _, err := VerifyRoster(fake.room, B64(fake.salt), impostor.Kid(), fake.members); err == nil {
		t.Fatal("impostor owner accepted")
	}
}

func TestWrapSignature(t *testing.T) {
	room := newTestRoom(t)
	paie := NewIdentity()
	room.add(paie, room.owner, RolePaie, "*")
	roster := room.roster(t)
	key := NewContentKey()
	wrap, sig, err := WrapFor(room.owner, paie.Public(), room.room, 1, key)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := UnB64(wrap)
	if err := VerifyWrap(roster, room.owner.Kid(), room.room, 1, paie.Kid(), raw, sig); err != nil {
		t.Fatal(err)
	}
	if VerifyWrap(roster, paie.Kid(), room.room, 1, paie.Kid(), raw, sig) == nil {
		t.Fatal("wrap by a paie member accepted")
	}
	if VerifyWrap(roster, room.owner.Kid(), room.room, 2, paie.Kid(), raw, sig) == nil {
		t.Fatal("wrap signature replayed for another epoch")
	}
	roster.Revoked[room.owner.Kid()] = 0
	if VerifyWrap(roster, room.owner.Kid(), room.room, 1, paie.Kid(), raw, sig) == nil {
		t.Fatal("wrap by a revoked member accepted")
	}
}

func TestRevocationStatementsAreVerified(t *testing.T) {
	room := newTestRoom(t)
	siteAdmin, clerk1, clerk2, clerk3 := NewIdentity(), NewIdentity(), NewIdentity(), NewIdentity()
	room.add(siteAdmin, room.owner, RoleAdmin, "SITE-02")
	room.add(clerk1, room.owner, RolePaie, "SITE-01")
	room.add(clerk2, room.owner, RolePaie, "SITE-02")
	room.add(clerk3, room.owner, RolePaie, "SITE-02")
	revoke := func(i int, by *Identity, after int64, sig string) {
		m := &room.members[i]
		m.Status, m.RevokedBy, m.RevokeAfter, m.RevokeTS = StatusRevoked, by.Kid(), after, 9
		m.RevokeSig = sig
		if sig == "" {
			m.RevokeSig = SignRevocation(by, room.room, m.Kid, after, 9)
		}
	}
	revoke(2, siteAdmin, 4, "")                                                         // clerk1: outside the admin's sites
	revoke(3, siteAdmin, 5, "")                                                         // clerk2: valid
	revoke(4, room.owner, 6, SignRevocation(room.owner, room.room, clerk3.Kid(), 7, 9)) // signature over another seq
	roster := room.roster(t)
	if len(roster.Revoked) != 1 || roster.Revoked[clerk2.Kid()] != 5 {
		t.Fatalf("verified revocations %v", roster.Revoked)
	}
	if !CanRevoke(RoleOwner, "*", RoleAdmin, "*") || CanRevoke(RoleAdmin, "*", RoleAdmin, "*") || CanRevoke(RoleOwner, "*", RoleOwner, "*") {
		t.Fatal("CanRevoke rules")
	}
}

func TestJoinTokenAndGrant(t *testing.T) {
	token := NewJoinToken("https://relay.valorisystems.com", "0123456789abcdef0123456789abcdef")
	parsed, err := ParseJoinToken(" " + token.String()[:20] + "\n" + token.String()[20:])
	if err != nil || parsed != token {
		t.Fatalf("parse: %v", err)
	}
	for _, bad := range []string{"", "paie1.", "paie1.!!!", "paie2." + token.String()[6:]} {
		if _, err := ParseJoinToken(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	key := NewContentKey()
	sealed, err := SealGrant(key, token.Room, token.TokenID, TokenGrant{MACSecret: token.MACSecret, Role: RolePaie, Sites: "SITE-02"})
	if err != nil {
		t.Fatal(err)
	}
	grant, err := OpenGrant(key, token.Room, token.TokenID, sealed)
	if err != nil || grant.Role != RolePaie || grant.MACSecret != token.MACSecret {
		t.Fatalf("grant: %v %+v", err, grant)
	}
	if _, err := OpenGrant(key, token.Room, "other", sealed); err == nil {
		t.Fatal("grant moved to another token")
	}
	joiner := NewIdentity()
	secret, _ := UnB64(token.MACSecret)
	mac := B64(JoinMAC(secret, token.Room, token.TokenID, joiner.Kid(), KeysHash(joiner.Public())))
	if !CheckJoinMAC(grant.MACSecret, token.Room, token.TokenID, joiner.Kid(), KeysHash(joiner.Public()), mac) {
		t.Fatal("valid join MAC rejected")
	}
	// A relay substituting its own keys cannot reuse the MAC.
	relayKeys := NewIdentity()
	if CheckJoinMAC(grant.MACSecret, token.Room, token.TokenID, relayKeys.Kid(), KeysHash(relayKeys.Public()), mac) {
		t.Fatal("join MAC accepted for substituted keys")
	}
}

func TestSites(t *testing.T) {
	if SitesString([]string{"site-02", " SITE-01", "SITE-02"}) != "SITE-01,SITE-02" || SitesString(nil) != "*" || SitesString([]string{"ALL"}) != "*" {
		t.Fatal("SitesString")
	}
	if !SitesCover("SITE-01,SITE-02", "") || SitesCover("SITE-02", "SITE-01") || !SitesCover("*", "X") || SitesCover("SITE-01", "*") {
		t.Fatal("SitesCover")
	}
	if !SitesSubset("SITE-02", "*") || SitesSubset("*", "SITE-02") || !SitesSubset("SITE-02", "SITE-01,SITE-02") {
		t.Fatal("SitesSubset")
	}
}
