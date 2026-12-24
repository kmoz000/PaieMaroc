package relaysync

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Member statuses.
const (
	StatusPending = "pending"
	StatusActive  = "active"
	StatusRevoked = "revoked"
)

// Member is a room member as published by the relay.
type Member struct {
	Kid        string `json:"kid"`
	Label      string `json:"label"`
	Role       string `json:"role"`
	Sites      string `json:"sites"`
	Status     string `json:"status"`
	SigPub     string `json:"sigPub"`
	XPub       string `json:"xPub"`
	KEMPub     string `json:"kemPub"`
	Issuer     string `json:"issuer"`
	IAT        int64  `json:"iat"`
	ClaimSig   string `json:"claimSig"`
	TokenID    string `json:"tokenId"`
	JoinMAC    string `json:"joinMac"`
	JoinedAt   int64  `json:"joinedAt"`
	LastSeenAt int64  `json:"lastSeenAt"`
	// Signed revocation statement (PROTOCOL.md §4), empty unless revoked.
	RevokedBy   string `json:"revokedBy,omitempty"`
	RevokeAfter int64  `json:"revokeAfter,omitempty"`
	RevokeTS    int64  `json:"revokeTs,omitempty"`
	RevokeSig   string `json:"revokeSig,omitempty"`
	// Kind is the installation kind of a v2 claim (main, clone, branch).
	Kind string `json:"kind,omitempty"`
	// DeviceID: the member joined by device ID (V3.11); a pending one is
	// completed by the admin poste that holds its authorisation (new epoch).
	DeviceID string `json:"deviceId,omitempty"`
}

// Keys decodes the member's public keys.
func (member Member) Keys() (PublicKeys, error) {
	sig, err1 := UnB64(member.SigPub)
	x, err2 := UnB64(member.XPub)
	kem, err3 := UnB64(member.KEMPub)
	if err := errors.Join(err1, err2, err3); err != nil {
		return PublicKeys{}, errBadKey
	}
	keys := PublicKeys{Sig: sig, X: x, KEM: kem}
	if err := keys.Validate(); err != nil {
		return PublicKeys{}, err
	}
	if KidOf(sig) != member.Kid {
		return PublicKeys{}, errors.New("relaysync: identifiant de membre incohérent")
	}
	return keys, nil
}

// CanGrant applies the claim grant rules of PROTOCOL.md §4.
func CanGrant(issuerRole, issuerSites, role, sites string) bool {
	switch role {
	case RoleAdmin:
		if issuerRole != RoleOwner {
			return false
		}
	case RolePaie, RoleLecteur:
		if issuerRole != RoleOwner && issuerRole != RoleAdmin {
			return false
		}
	default:
		return false
	}
	return SitesSubset(sites, issuerSites)
}

// CanGrantKind applies the v2 grant rules (V2.1): the v1 rules, a kind of
// clone or branch, and a branch only from the owner, with explicit sites
// other than the main site.
func CanGrantKind(issuerRole, issuerSites string, issuerIsOwner bool, role, sites, kind string) bool {
	if !CanGrant(issuerRole, issuerSites, role, sites) {
		return false
	}
	switch kind {
	case InstallClone:
		return true
	case InstallBranch:
		return issuerIsOwner && validBranchSites(sites)
	}
	return false
}

// validBranchSites: a branch names its sites, never "*" nor SITE-01.
func validBranchSites(sites string) bool {
	return sites != "*" && sites != "" && !slices.Contains(strings.Split(sites, ","), MainSite)
}

// AllSites reports whether a member covers every site (owner or "*" claim).
func (member Member) AllSites() bool { return member.Sites == "*" }

// Roster is the verified view of a room's members.
type Roster struct {
	Room     string
	OwnerKid string
	Members  map[string]Member // only members whose claim chains to the owner
	// Revoked maps a kid to the last seq it may author, from verified
	// revocation statements (plus the engine's own sticky record).
	Revoked map[string]int64
	// RevokedTS: the signed time of each verified revocation.
	RevokedTS map[string]int64
	keys      map[string]PublicKeys
}

// CanRevoke applies the revocation rules: the owner revokes anyone but
// itself; an admin revokes paie/lecteur members within its sites.
func CanRevoke(revokerRole, revokerSites, targetRole, targetSites string) bool {
	if targetRole == RoleOwner {
		return false
	}
	if revokerRole == RoleOwner {
		return true
	}
	return revokerRole == RoleAdmin && (targetRole == RolePaie || targetRole == RoleLecteur) && SitesSubset(targetSites, revokerSites)
}

// SignRevocation produces the statement sent with a revocation.
func SignRevocation(revoker *Identity, room, kid string, afterSeq, ts int64) string {
	return B64(revoker.Sign(CanonicalRevocation(room, kid, revoker.Kid(), afterSeq, ts)))
}

// KeysOf returns the verified public keys of a member.
func (roster Roster) KeysOf(kid string) (PublicKeys, bool) {
	keys, ok := roster.keys[kid]
	return keys, ok
}

// VerifyRoster keeps only members whose claims chain back to the owner pinned
// by the room id (PROTOCOL.md §3–4). Pending members are not included.
func VerifyRoster(room, salt, ownerKid string, members []Member) (Roster, error) {
	return VerifyRosterWithPolicy(room, salt, ownerKid, members, nil)
}

// AdmitWindow is a period during which only the owner may admit members
// (owner-signed ownerOnlyAdmit policy): From is the "on" statement's ts, To
// the following "off" statement's ts (0 while still on).
type AdmitWindow struct {
	From int64 `json:"from"`
	To   int64 `json:"to,omitempty"`
}

// PolicyClockMargin tolerates clock skew between the owner (policy ts) and
// an admin (claim iat) for an admission racing the policy (the relay's
// request skew bound).
var PolicyClockMargin int64 = 5 * 60 * 1000

// admittedDuringOwnerOnly reports whether a claim issued by a non-owner falls
// in an owner-only window.
func admittedDuringOwnerOnly(member Member, ownerKid string, windows []AdmitWindow) bool {
	if member.Issuer == ownerKid {
		return false
	}
	for _, window := range windows {
		if member.IAT > window.From+PolicyClockMargin && (window.To == 0 || member.IAT < window.To) {
			return true
		}
	}
	return false
}

// AdmissionPolicy is the owner-only admission history a roster is checked
// against: legacy v1 windows and the verified v2 policy chain.
type AdmissionPolicy struct {
	Windows []AdmitWindow
	Chain   []PolicyStatement
}

// refusedByOwnerOnly reports whether a claim issued by a non-owner breaks the
// owner-only admission policy. For every v2 "on" statement, a non-owner claim
// must be listed in that statement's snapshot unless its iat is after the
// next statement of the chain (the period was closed when it was issued);
// while the period is still open, iat does not matter. A backdated iat
// therefore never helps: the snapshot, not the date, decides.
func refusedByOwnerOnly(member Member, ownerKid string, policy AdmissionPolicy) bool {
	if member.Issuer == ownerKid {
		return false
	}
	if admittedDuringOwnerOnly(member, ownerKid, policy.Windows) {
		return true
	}
	for index, statement := range policy.Chain {
		if statement.Name != PolicyOwnerOnlyAdmit || statement.Value != "1" || slices.Contains(statement.Admitted, member.Kid) {
			continue
		}
		var closedAt int64
		for _, next := range policy.Chain[index+1:] {
			if next.Name == statement.Name {
				closedAt = next.TS
				break
			}
		}
		if closedAt == 0 || member.IAT <= closedAt {
			return true
		}
	}
	return false
}

// VerifyRosterWithPolicy is VerifyRoster that also refuses claims issued by
// an admin while only the owner could admit (legacy v1 windows).
func VerifyRosterWithPolicy(room, salt, ownerKid string, members []Member, windows []AdmitWindow) (Roster, error) {
	return VerifyRosterWithAdmission(room, salt, ownerKid, members, AdmissionPolicy{Windows: windows})
}

// VerifyRosterWithAdmission is VerifyRoster that also refuses non-owner
// claims breaking the owner-only admission policy, so a relay (or a stolen
// admin key) cannot bring a member in while only the owner admits.
func VerifyRosterWithAdmission(room, salt, ownerKid string, members []Member, policy AdmissionPolicy) (Roster, error) {
	return verifyRoster(room, salt, ownerKid, members, policy, 1)
}

// VerifyRosterV2 verifies the claim2 chain of a v2 room (kinds included).
func VerifyRosterV2(room, salt, ownerKid string, members []Member, policy AdmissionPolicy) (Roster, error) {
	return verifyRoster(room, salt, ownerKid, members, policy, ProtocolV2)
}

func verifyRoster(room, salt, ownerKid string, members []Member, policy AdmissionPolicy, protocol int) (Roster, error) {
	v2 := protocol == ProtocolV2
	saltBytes, err := UnB64(salt)
	if err != nil {
		return Roster{}, errors.New("relaysync: sel de salle invalide")
	}
	roster := Roster{Room: room, OwnerKid: ownerKid, Members: map[string]Member{}, Revoked: map[string]int64{}, RevokedTS: map[string]int64{}, keys: map[string]PublicKeys{}}
	pending := map[string]Member{}
	for _, member := range members {
		if member.Status == StatusActive || member.Status == StatusRevoked {
			pending[member.Kid] = member
		}
	}
	owner, ok := pending[ownerKid]
	if !ok {
		return Roster{}, errors.New("relaysync: propriétaire de la salle introuvable")
	}
	ownerKeys, err := owner.Keys()
	if err != nil {
		return Roster{}, err
	}
	if RoomID(ownerKeys.Sig, saltBytes) != room {
		return Roster{}, errors.New("relaysync: la salle n'appartient pas à ce propriétaire")
	}
	if owner.Role != RoleOwner || owner.Sites != "*" || owner.Issuer != ownerKid || (v2 && owner.Kind != InstallMain) ||
		!verifyClaimP(room, protocol, owner, ownerKeys, ownerKeys.Sig) {
		return Roster{}, errors.New("relaysync: revendication du propriétaire invalide")
	}
	roster.Members[ownerKid] = owner
	roster.keys[ownerKid] = ownerKeys
	delete(pending, ownerKid)
	for progress := true; progress && len(pending) > 0; {
		progress = false
		for kid, member := range pending {
			issuer, ok := roster.Members[member.Issuer]
			if !ok {
				continue
			}
			keys, err := member.Keys()
			granted := CanGrant(issuer.Role, issuer.Sites, member.Role, member.Sites)
			if v2 {
				granted = CanGrantKind(issuer.Role, issuer.Sites, issuer.Kid == ownerKid, member.Role, member.Sites, member.Kind)
			}
			if err != nil || refusedByOwnerOnly(member, ownerKid, policy) || !granted ||
				!verifyClaimP(room, protocol, member, keys, roster.keys[member.Issuer].Sig) {
				delete(pending, kid)
				continue
			}
			roster.Members[kid] = member
			roster.keys[kid] = keys
			delete(pending, kid)
			progress = true
		}
	}
	// Revocations count only when signed by a verified owner/admin allowed
	// to revoke that member; the relay's "revoked" flag alone is not trusted.
	for _, member := range members {
		if member.Status != StatusRevoked || member.RevokedBy == "" {
			continue
		}
		revoker, ok := roster.Members[member.RevokedBy]
		sig, err := UnB64(member.RevokeSig)
		if !ok || err != nil || !CanRevoke(revoker.Role, revoker.Sites, member.Role, member.Sites) ||
			!Verify(roster.keys[member.RevokedBy].Sig, CanonicalRevocation(room, member.Kid, member.RevokedBy, member.RevokeAfter, member.RevokeTS), sig) {
			continue
		}
		roster.Revoked[member.Kid] = member.RevokeAfter
		roster.RevokedTS[member.Kid] = member.RevokeTS
	}
	return roster, nil
}

func verifyClaim(room string, member Member, keys PublicKeys, issuerSigPub []byte) bool {
	return verifyClaimP(room, 1, member, keys, issuerSigPub)
}

func verifyClaimP(room string, protocol int, member Member, keys PublicKeys, issuerSigPub []byte) bool {
	sig, err := UnB64(member.ClaimSig)
	if err != nil {
		return false
	}
	canonical := CanonicalClaim(room, member.Kid, member.Role, member.Sites, KeysHash(keys), member.Issuer, member.IAT)
	if protocol == ProtocolV2 {
		canonical = CanonicalClaimV2(room, member.Kid, member.Role, member.Sites, KeysHash(keys), member.Issuer, member.IAT, member.Kind)
	}
	return Verify(issuerSigPub, canonical, sig)
}

// SignClaimV2 issues a v2 claim (with the installation kind).
func SignClaimV2(issuer *Identity, room, kid, role, sites string, keys PublicKeys, iat int64, kind string) []byte {
	return issuer.Sign(CanonicalClaimV2(room, kid, role, sites, KeysHash(keys), issuer.Kid(), iat, kind))
}

// WrapForV2 wraps the key of (epoch, domain) and signs the wrap.
func WrapForV2(wrapper *Identity, recipient PublicKeys, room string, epoch int64, domain string, key []byte) (wrap, sig string, err error) {
	kid := KidOf(recipient.Sig)
	raw, err := WrapKeyV2(recipient, room, epoch, domain, kid, key)
	if err != nil {
		return "", "", err
	}
	return B64(raw), B64(wrapper.Sign(CanonicalWrapSigV2(room, epoch, domain, kid, raw))), nil
}

// VerifyWrapV2 checks a v2 wrap signature: only the owner or an all-sites
// admin generates and wraps domain keys (V2.3).
func VerifyWrapV2(roster Roster, by, room string, epoch int64, domain, recipient string, wrap []byte, sig string) error {
	member, ok := roster.Members[by]
	_, revoked := roster.Revoked[by]
	if !ok || revoked || member.Status != StatusActive || !(member.Role == RoleOwner || (member.Role == RoleAdmin && member.AllSites())) {
		return fmt.Errorf("relaysync: clé emballée par un membre non autorisé (%s)", by)
	}
	signature, err := UnB64(sig)
	if err != nil || !Verify(roster.keys[by].Sig, CanonicalWrapSigV2(room, epoch, domain, recipient, wrap), signature) {
		return errors.New("relaysync: signature de clé invalide")
	}
	return nil
}

// SignClaim issues a claim for a member.
func SignClaim(issuer *Identity, room, kid, role, sites string, keys PublicKeys, iat int64) []byte {
	return issuer.Sign(CanonicalClaim(room, kid, role, sites, KeysHash(keys), issuer.Kid(), iat))
}

// WrapFor wraps a content key and signs the wrap.
func WrapFor(wrapper *Identity, recipient PublicKeys, room string, epoch int64, key []byte) (wrap, sig string, err error) {
	kid := KidOf(recipient.Sig)
	raw, err := WrapKey(recipient, room, epoch, kid, key)
	if err != nil {
		return "", "", err
	}
	return B64(raw), B64(wrapper.Sign(CanonicalWrapSig(room, epoch, kid, raw))), nil
}

// VerifyWrap checks a wrap signature by a verified owner/admin.
func VerifyWrap(roster Roster, by string, room string, epoch int64, recipient string, wrap []byte, sig string) error {
	member, ok := roster.Members[by]
	_, revoked := roster.Revoked[by]
	if !ok || revoked || member.Status != StatusActive || (member.Role != RoleOwner && member.Role != RoleAdmin) {
		return fmt.Errorf("relaysync: clé emballée par un membre non autorisé (%s)", by)
	}
	signature, err := UnB64(sig)
	if err != nil || !Verify(roster.keys[by].Sig, CanonicalWrapSig(room, epoch, recipient, wrap), signature) {
		return errors.New("relaysync: signature de clé invalide")
	}
	return nil
}
