package relaysync

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Device claims and authorisations of the fake relay (PROTOCOL.md V3.11).

type fakeDevice struct {
	id           string
	keys         MemberKeys
	kid          string
	pending      *MemberKeys
	pendingKid   string
	os           string
	discoverable bool
	firstSeen    int64
	lastSeen     int64
	auth         *fakeDeviceAuth
}

type fakeDeviceAuth struct {
	status string // authorized, revoked
	req    DeviceAuthorizeRequest
	by     string
	at     int64
}

func writeFake(w http.ResponseWriter, out any, err *relayError) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(err.status)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": err.code, "message": err.code})
		return
	}
	_ = json.NewEncoder(w).Encode(out)
}

// deviceSigPubs are the device keys a signed request may use (pinned or
// pending), for the silent-404 check.
func (relay *fakeRelay) deviceSigPubs(kid string) [][]byte {
	var keys [][]byte
	for _, device := range relay.devices {
		for _, k := range []*MemberKeys{&device.keys, device.pending} {
			if k == nil {
				continue
			}
			if pub, err := UnB64(k.SigPub); err == nil && KidOf(pub) == kid {
				keys = append(keys, pub)
			}
		}
	}
	return keys
}

var deviceInvitePath = regexp.MustCompile(`^/v1/devices/([0-9A-Z]{12})/invite$`)

func (relay *fakeRelay) deviceGlobal(r *http.Request, body []byte) (any, *relayError) {
	if relay.devices == nil {
		relay.devices = map[string]*fakeDevice{}
	}
	now := time.Now().UnixMilli()
	if r.URL.Path == "/v1/devices/claim" && r.Method == http.MethodPost {
		var req struct {
			DeviceID     string     `json:"deviceId"`
			Member       MemberKeys `json:"member"`
			OS           string     `json:"os"`
			Discoverable bool       `json:"discoverable"`
		}
		_ = json.Unmarshal(body, &req)
		sigPub, _ := UnB64(req.Member.SigPub)
		if _, err := relay.authenticate(r, body, sigPub); err != nil {
			return nil, err
		}
		kid := KidOf(sigPub)
		device := relay.devices[req.DeviceID]
		status := "pinned"
		switch {
		case device == nil:
			device = &fakeDevice{id: req.DeviceID, keys: req.Member, kid: kid, firstSeen: now}
			relay.devices[req.DeviceID] = device
		case device.kid == kid:
		default:
			keys := req.Member
			device.pending, device.pendingKid, status = &keys, kid, "reconfirm"
		}
		if device.kid == kid {
			device.keys.Label = req.Member.Label
		}
		device.os, device.discoverable, device.lastSeen = req.OS, req.Discoverable, now
		return map[string]any{"deviceId": device.id, "kid": device.kid, "status": status, "firstSeen": device.firstSeen, "lastSeen": device.lastSeen}, nil
	}
	m := deviceInvitePath.FindStringSubmatch(r.URL.Path)
	if m == nil || r.Method != http.MethodGet {
		return nil, fail(404, "not_found")
	}
	device := relay.devices[m[1]]
	if device == nil {
		return nil, fail(404, "device_unknown")
	}
	callerKid := r.Header.Get("X-Paie-Kid")
	if callerKid != device.kid && callerKid != device.pendingKid {
		return nil, fail(404, "not_found")
	}
	relay.nonces[r.Header.Get("X-Paie-Nonce")] = true
	out := DeviceInvites{Status: "waiting", Invites: []DeviceInvite{}}
	switch {
	case device.auth != nil && device.auth.status == "revoked":
		out.Status = "revoked"
	case callerKid == device.pendingKid && callerKid != device.kid:
		out.Status = "reconfirm"
	case device.auth != nil && device.auth.req.Kid == callerKid:
		out.Status = "authorized"
		out.Invites = append(out.Invites, DeviceInvite{Room: relay.room, Role: device.auth.req.Role, Sites: device.auth.req.Sites,
			Kind: device.auth.req.Kind, Sealed: device.auth.req.Sealed, AuthorizedAt: device.auth.at})
	}
	return out, nil
}

func (relay *fakeRelay) deviceRecord(device *fakeDevice) DeviceRecord {
	record := DeviceRecord{DeviceID: device.id, Label: device.keys.Label, OS: device.os, Kid: device.kid, Keys: device.keys,
		FirstSeen: device.firstSeen, LastSeen: device.lastSeen, PendingKid: device.pendingKid, PendingKeys: device.pending}
	if device.auth != nil {
		record.Authorization = &DeviceAuthorization{Status: device.auth.status, Role: device.auth.req.Role, Sites: device.auth.req.Sites,
			Kind: device.auth.req.Kind, Kid: device.auth.req.Kid, By: device.auth.by, At: device.auth.at}
	}
	return record
}

var deviceRoomPath = regexp.MustCompile(`^devices/([0-9A-Z]{12})(/authorize|/revoke)?$`)

func (relay *fakeRelay) deviceRoom(r *http.Request, rest string, caller *Member, body []byte) (any, *relayError) {
	if relay.devices == nil {
		relay.devices = map[string]*fakeDevice{}
	}
	isOwner := caller.Kid == relay.ownerKid
	if caller.Role != RoleOwner && caller.Role != RoleAdmin {
		return nil, fail(403, "forbidden")
	}
	if rest == "devices" && r.Method == http.MethodGet {
		out := []DeviceRecord{}
		for _, device := range relay.devices {
			if device.discoverable {
				out = append(out, relay.deviceRecord(device))
			}
		}
		return map[string]any{"devices": out}, nil
	}
	m := deviceRoomPath.FindStringSubmatch(rest)
	if m == nil {
		return nil, fail(404, "not_found")
	}
	device := relay.devices[m[1]]
	if device == nil {
		return nil, fail(404, "device_unknown")
	}
	switch m[2] {
	case "":
		return relay.deviceRecord(device), nil
	case "/revoke":
		device.auth = &fakeDeviceAuth{status: "revoked", by: caller.Kid, at: time.Now().UnixMilli()}
		return map[string]any{"deviceId": device.id, "status": "revoked"}, nil
	}
	var req DeviceAuthorizeRequest
	_ = json.Unmarshal(body, &req)
	if !CanGrantKind(caller.Role, caller.Sites, isOwner, req.Role, req.Sites, req.Kind) {
		return nil, fail(403, "forbidden_grant")
	}
	if req.Kid == device.pendingKid && device.pending != nil {
		device.keys, device.kid, device.pending, device.pendingKid = *device.pending, device.pendingKid, nil, ""
	}
	if req.Kid != device.kid {
		return nil, fail(409, "kid_mismatch")
	}
	if member := relay.members[device.kid]; member != nil && member.Status != StatusRevoked {
		return nil, fail(409, "member_exists")
	}
	keys, _ := Member{Kid: device.kid, SigPub: device.keys.SigPub, XPub: device.keys.XPub, KEMPub: device.keys.KEMPub}.Keys()
	claimSig, _ := UnB64(req.ClaimSig)
	callerPub, _ := UnB64(caller.SigPub)
	if !Verify(callerPub, CanonicalClaimV2(relay.room, req.Kid, req.Role, req.Sites, KeysHash(keys), caller.Kid, req.IAT, req.Kind), claimSig) {
		return nil, fail(400, "bad_claim")
	}
	common := 0
	for _, wrap := range req.Wraps {
		if !relay.verifyWrapV2(caller, req.Kid, wrap) {
			return nil, fail(400, "bad_wrap")
		}
		if wrap.Domain == DomainCommon {
			common++
		}
	}
	if common != int(relay.epoch) {
		return nil, fail(400, "missing_wraps")
	}
	device.auth = &fakeDeviceAuth{status: "authorized", req: req, by: caller.Kid, at: req.IAT}
	return map[string]any{"deviceId": device.id, "kid": req.Kid, "status": "authorized", "role": req.Role, "sites": req.Sites, "kind": req.Kind}, nil
}

func (relay *fakeRelay) joinDevice(r *http.Request, body []byte) (any, *relayError) {
	var req struct {
		DeviceID string     `json:"deviceId"`
		Member   MemberKeys `json:"member"`
	}
	_ = json.Unmarshal(body, &req)
	sigPub, _ := UnB64(req.Member.SigPub)
	if _, err := relay.authenticate(r, body, sigPub); err != nil {
		return nil, err
	}
	kid := KidOf(sigPub)
	device := relay.devices[req.DeviceID]
	switch {
	case device == nil || device.auth == nil:
		return nil, fail(403, "not_authorized")
	case device.auth.status == "revoked":
		return nil, fail(403, "device_revoked")
	case device.auth.req.Kid != kid || device.kid != kid:
		return nil, fail(403, "not_authorized")
	}
	auth := device.auth.req
	rejoin := false
	if member := relay.members[kid]; member != nil {
		// Re-authorised after its revocation (claim iat newer): back in.
		if member.Status != StatusRevoked || auth.IAT <= member.RevokeTS {
			if member.Status == StatusRevoked {
				return nil, fail(403, "revoked")
			}
			return map[string]any{"status": member.Status, "kid": kid, "kind": member.Kind}, nil
		}
		rejoin = true
	}
	maxCommon := int64(0)
	for _, wrap := range auth.Wraps {
		if wrap.Domain == DomainCommon {
			maxCommon = max(maxCommon, wrap.Epoch)
		}
	}
	status := StatusActive
	if maxCommon < relay.epoch {
		status = StatusPending
	}
	member := &Member{Kid: kid, Label: req.Member.Label, Role: auth.Role, Sites: auth.Sites, Kind: auth.Kind, Status: status,
		SigPub: req.Member.SigPub, XPub: req.Member.XPub, KEMPub: req.Member.KEMPub}
	if status == StatusActive {
		member.Issuer, member.IAT, member.ClaimSig = device.auth.by, auth.IAT, auth.ClaimSig
		for _, wrap := range auth.Wraps {
			if rejoin && relay.hasWrap(kid, wrap) {
				continue // keeps the wraps it had (first wrap wins)
			}
			wrap.By = device.auth.by
			relay.putWrap(kid, wrap)
		}
	} else {
		member.DeviceID = device.id
	}
	if rejoin {
		// Reactivated in place: revocation fields cleared, new claim set.
		member.JoinedAt = relay.members[kid].JoinedAt
		relay.members[kid] = member
	} else {
		relay.addMember(member)
	}
	relay.broadcast(Message{T: "member", Kid: kid, Status: status})
	if status == StatusPending {
		return map[string]any{"status": "pending", "kid": kid}, nil
	}
	return map[string]any{"status": "active", "kid": kid, "kind": auth.Kind}, nil
}

var _ = strings.TrimSpace

func (relay *fakeRelay) hasWrap(kid string, wrap KeyWrap) bool {
	for _, known := range relay.wraps[kid] {
		if known.Epoch == wrap.Epoch && known.Domain == wrap.Domain {
			return true
		}
	}
	return false
}

// wrapConflict: first wrap wins (V2.10), a different wrap of a held slot is
// refused with the slot named; an identical one passes.
func (relay *fakeRelay) wrapConflict(kid string, wraps []KeyWrap) *relayError {
	for _, wrap := range wraps {
		for _, known := range relay.wraps[kid] {
			if known.Epoch == wrap.Epoch && known.Domain == wrap.Domain && known.Wrap != wrap.Wrap {
				relay.wrapConflicts++
				return &relayError{status: 409, code: "wrap_exists", extra: map[string]any{"epoch": wrap.Epoch, "domain": wrap.Domain}}
			}
		}
	}
	return nil
}
