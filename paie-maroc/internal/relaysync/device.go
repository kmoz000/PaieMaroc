package relaysync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/atomicfile"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Joining a group by device ID (PROTOCOL.md V3.11): no invitation token to
// copy. The poste claims its device ID with its member keys (pinned to that
// ID by the relay at the first claim); an owner or all-sites admin of the
// main site types that ID, checks the label, OS and first-seen date, and
// authorises it once as a clone or a branch with a user role: the admin
// signs the member claim over the pinned keys and sends the wraps of every
// epoch, as at an admission. The poste then joins with its device ID and is
// active at once. The authorisation stands: the same poste re-joins after
// leaving or a reinstall (same keys, or keys re-confirmed by the admin).

// DeviceKeysFile keeps the device's member keys in the data folder.
const DeviceKeysFile = "device-keys.json"

// LoadDeviceIdentity returns the device keys of dataDir, created on first
// use (a reinstall that lost the folder makes new keys: the admin
// re-confirms them).
func LoadDeviceIdentity(dataDir string) (*Identity, error) {
	path := filepath.Join(dataDir, DeviceKeysFile)
	if raw, err := os.ReadFile(path); err == nil {
		var seeds IdentitySeeds
		if err := json.Unmarshal(raw, &seeds); err != nil {
			return nil, fmt.Errorf("clés du poste illisibles: %w", err)
		}
		return IdentityFromSeeds(seeds)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	identity := NewIdentity()
	raw, err := json.Marshal(identity.Seeds())
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	temp, err := os.CreateTemp(dataDir, ".device-keys-*.json")
	if err != nil {
		return nil, err
	}
	defer os.Remove(temp.Name())
	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return nil, err
	}
	if _, err := temp.Write(raw); err != nil {
		temp.Close()
		return nil, err
	}
	if err := temp.Close(); err != nil {
		return nil, err
	}
	if err := atomicfile.Replace(temp.Name(), path); err != nil {
		return nil, err
	}
	return identity, nil
}

// DeviceClaimStatus is the relay's answer to a claim.
type DeviceClaimStatus struct {
	DeviceID  string `json:"deviceId"`
	Kid       string `json:"kid"`
	Status    string `json:"status"` // pinned, reconfirm
	FirstSeen int64  `json:"firstSeen"`
	LastSeen  int64  `json:"lastSeen"`
}

// DeviceInvite is one group that authorised this device.
type DeviceInvite struct {
	Room         string `json:"room"`
	Role         string `json:"role"`
	Sites        string `json:"sites"`
	Kind         string `json:"kind"`
	Sealed       string `json:"sealed"`
	AuthorizedAt int64  `json:"authorizedAt"`
}

// DeviceInvites is GET /v1/devices/{id}/invite.
type DeviceInvites struct {
	Status  string         `json:"status"` // waiting, authorized, revoked, reconfirm
	Invites []DeviceInvite `json:"invites"`
}

// DeviceRecord is what the relay knows of a claimed device (owner/admin).
type DeviceRecord struct {
	DeviceID      string               `json:"deviceId"`
	Label         string               `json:"label"`
	OS            string               `json:"os"`
	Kid           string               `json:"kid"`
	Keys          MemberKeys           `json:"keys"`
	FirstSeen     int64                `json:"firstSeen"`
	LastSeen      int64                `json:"lastSeen"`
	PendingKid    string               `json:"pendingKid,omitempty"`
	PendingKeys   *MemberKeys          `json:"pendingKeys,omitempty"`
	Authorization *DeviceAuthorization `json:"authorization,omitempty"`
}

// DeviceAuthorization is the standing authorisation of a device.
type DeviceAuthorization struct {
	Status string `json:"status"` // authorized, revoked
	Role   string `json:"role"`
	Sites  string `json:"sites"`
	Kind   string `json:"kind"`
	Kid    string `json:"kid"`
	By     string `json:"by"`
	At     int64  `json:"at"`
}

// DeviceAuthorizeRequest is POST /v1/rooms/{room}/devices/{id}/authorize.
type DeviceAuthorizeRequest struct {
	Kid      string    `json:"kid"`
	Role     string    `json:"role"`
	Sites    string    `json:"sites"`
	Kind     string    `json:"kind"`
	IAT      int64     `json:"iat"`
	ClaimSig string    `json:"claimSig"`
	Wraps    []KeyWrap `json:"wraps"`
	Sealed   string    `json:"sealed"`
}

// DeviceSealed is the invite content sealed to the device's keys.
type DeviceSealed struct {
	RelayURL   string `json:"relayUrl"`
	Room       string `json:"room"`
	GroupLabel string `json:"groupLabel,omitempty"`
	AuthorKid  string `json:"by"`
}

// maxDeviceSealed is the relay's bound on the sealed invite.
const maxDeviceSealed = 8 << 10

func deviceClient(relayURL string, identity *Identity, httpc *http.Client) *Client {
	return &Client{BaseURL: relayURL, Identity: identity, HTTP: httpc, AppProof: ReleaseSigner()}
}

// ClaimDevice posts this device's claim (self-signed by its keys).
func ClaimDevice(ctx context.Context, relayURL string, httpc *http.Client, identity *Identity, deviceID, label, osName string, discoverable bool) (DeviceClaimStatus, error) {
	body := map[string]any{
		"deviceId": deviceID, "member": KeysFor(identity, label), "os": clipPrintable(osName, 40), "discoverable": discoverable,
	}
	var status DeviceClaimStatus
	err := deviceClient(relayURL, identity, httpc).do(ctx, http.MethodPost, "/v1/devices/claim", nil, body, &status)
	return status, err
}

// FetchDeviceInvites reads the groups that authorised this device.
func FetchDeviceInvites(ctx context.Context, relayURL string, httpc *http.Client, identity *Identity, deviceID string) (DeviceInvites, error) {
	var invites DeviceInvites
	err := deviceClient(relayURL, identity, httpc).do(ctx, http.MethodGet, "/v1/devices/"+url.PathEscape(deviceID)+"/invite", nil, nil, &invites)
	return invites, err
}

func clipPrintable(text string, max int) string {
	var out strings.Builder
	for _, r := range text {
		if r < 0x20 || r == 0x7f {
			continue
		}
		if out.Len()+len(string(r)) > max {
			break
		}
		out.WriteRune(r)
	}
	return out.String()
}

func deviceSealContext(room, deviceID, kid string) string {
	return lines("PAIE-DEVICE-INVITE-v1", room, deviceID, kid)
}

// sealForDevice seals the invite content to the device's keys: a fresh key
// wrapped like a group key (hybrid X25519 + ML-KEM), then the content.
func sealForDevice(keys PublicKeys, room, deviceID, kid string, content DeviceSealed) (string, error) {
	raw, err := json.Marshal(content)
	if err != nil {
		return "", err
	}
	key := randomBytes(32)
	context := deviceSealContext(room, deviceID, kid)
	wrap, err := wrapWithContext(keys, context, key)
	if err != nil {
		return "", err
	}
	sealed, err := Seal(key, raw, []byte(context))
	if err != nil {
		return "", err
	}
	out := B64(append(wrap, sealed...))
	if len(out) > maxDeviceSealed {
		return "", errors.New("invitation trop volumineuse")
	}
	return out, nil
}

// OpenDeviceInvite opens the sealed content of an invite addressed to this
// device's keys.
func OpenDeviceInvite(identity *Identity, deviceID string, invite DeviceInvite) (DeviceSealed, error) {
	raw, err := UnB64(invite.Sealed)
	if err != nil || len(raw) <= wrapSize {
		return DeviceSealed{}, errors.New("invitation illisible")
	}
	context := deviceSealContext(invite.Room, deviceID, identity.Kid())
	key, err := identity.unwrapWithContext(raw[:wrapSize], context)
	if err != nil {
		return DeviceSealed{}, errors.New("invitation illisible (adressée à d'autres clés)")
	}
	plain, err := Open(key, raw[wrapSize:], []byte(context))
	if err != nil {
		return DeviceSealed{}, errors.New("invitation illisible")
	}
	var content DeviceSealed
	if err := json.Unmarshal(plain, &content); err != nil {
		return DeviceSealed{}, err
	}
	if content.Room != invite.Room {
		return DeviceSealed{}, errors.New("invitation incohérente (groupe)")
	}
	if parsed, err := url.Parse(content.RelayURL); err != nil || parsed.Host == "" {
		return DeviceSealed{}, errors.New("invitation incohérente (relais)")
	}
	return content, nil
}

// JoinGroupByDevice joins the group of an invite with the device's keys
// (POST /join with the device ID): active at once when the authorisation's
// wraps cover the current epoch, else pending until an admin completes it.
func JoinGroupByDevice(ctx context.Context, options Options, identity *Identity, deviceID string, invite DeviceInvite, memberLabel string) (*Engine, error) {
	content, err := OpenDeviceInvite(identity, deviceID, invite)
	if err != nil {
		return nil, err
	}
	if invite.Kind != InstallClone && invite.Kind != InstallBranch {
		return nil, fmt.Errorf("invitation de type inconnu (%q)", invite.Kind)
	}
	client := &Client{BaseURL: content.RelayURL, Room: invite.Room, Identity: identity, HTTP: options.HTTP, Now: options.Now, AppProof: ReleaseSigner()}
	body := map[string]any{"deviceId": deviceID, "member": KeysFor(identity, memberLabel)}
	if err := client.do(ctx, http.MethodPost, client.roomPath("/join"), nil, body, nil); err != nil {
		return nil, err
	}
	cfg := &Config{
		Version: 1, RelayURL: content.RelayURL, Room: invite.Room, Label: memberLabel, Seeds: identity.Seeds(),
		Enabled: true, Status: StatusPending, Keys: map[string]string{},
		Protocol: ProtocolV2, Kind: invite.Kind,
	}
	if err := SaveConfig(options.ConfigPath, cfg); err != nil {
		return nil, err
	}
	return newEngine(options, cfg)
}

// LookupDevice reads a claimed device by its exact ID (owner/admin).
func (engine *Engine) LookupDevice(ctx context.Context, deviceID string) (DeviceRecord, error) {
	engine.mu.Lock()
	client := engine.client
	engine.mu.Unlock()
	var record DeviceRecord
	err := client.do(ctx, http.MethodGet, client.roomPath("/devices/"+url.PathEscape(deviceID)), nil, nil, &record)
	if IsAPIError(err, "device_unknown") {
		return DeviceRecord{}, errors.New("aucun poste n'a encore demandé à rejoindre avec cet identifiant : sur le poste, ouvrez Paramètres › Synchronisation et cliquez « Rejoindre mon groupe »")
	}
	return record, err
}

// NearbyDevices lists the postes asking to join from the same network
// (a convenience; the exact ID is the main path).
func (engine *Engine) NearbyDevices(ctx context.Context) ([]DeviceRecord, error) {
	engine.mu.Lock()
	client := engine.client
	engine.mu.Unlock()
	var out struct {
		Devices []DeviceRecord `json:"devices"`
	}
	err := client.do(ctx, http.MethodGet, client.roomPath("/devices"), url.Values{"nearby": {"1"}}, nil, &out)
	return out.Devices, err
}

// AuthorizeDevice authorises a claimed device as a clone or a branch with a
// user role. confirmNewKeys accepts keys that changed since the first
// claim (« nouvelle installation »); without it such a device is refused.
func (engine *Engine) AuthorizeDevice(ctx context.Context, deviceID, role, sites, kind string, confirmNewKeys bool) (DeviceRecord, error) {
	record, err := engine.LookupDevice(ctx, deviceID)
	if err != nil {
		return DeviceRecord{}, err
	}
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if !engine.cfg.v2() {
		return DeviceRecord{}, errors.New("groupe de l'ancien protocole : l'ajout par identifiant de poste demande un groupe récent")
	}
	if !engine.keyMaster() {
		return DeviceRecord{}, errors.New("seul le site principal (propriétaire ou administrateur de tous les sites) autorise un poste")
	}
	kid, keysText := record.Kid, record.Keys
	if record.PendingKid != "" && record.PendingKeys != nil {
		if !confirmNewKeys {
			return record, errors.New("ce poste présente de nouvelles clés depuis sa première demande : confirmez seulement s'il a été réinstallé (case « nouvelle installation »)")
		}
		kid, keysText = record.PendingKid, *record.PendingKeys
	}
	keys, err := Member{Kid: kid, SigPub: keysText.SigPub, XPub: keysText.XPub, KEMPub: keysText.KEMPub}.Keys()
	if err != nil {
		return DeviceRecord{}, errors.New("clés du poste incohérentes : autorisation refusée")
	}
	sites = SitesString(strings.Split(sites, ","))
	if kind == InstallBranch && sites == "*" {
		return DeviceRecord{}, errors.New("un site succursale doit avoir son propre site")
	}
	if !CanGrantKind(engine.cfg.Role, engine.cfg.Sites, engine.cfg.Role == RoleOwner, role, sites, kind) {
		return DeviceRecord{}, errors.New("ce rôle ou ces sites ne peuvent pas être accordés depuis ce poste")
	}
	if sites != "*" {
		for _, site := range strings.Split(sites, ",") {
			if _, err := engine.ensureDomainKey(ctx, site); err != nil {
				return DeviceRecord{}, err
			}
		}
	}
	if engine.epoch < 1 {
		return DeviceRecord{}, errors.New("synchronisation pas encore prête : réessayez dans un instant")
	}
	room := engine.cfg.Room
	// After any revocation of these keys held here (re-authorisation, V3.11).
	iat := max(engine.now().UnixMilli(), engine.latestPolicyTS()+1, engine.cfg.RevokedTS[kid]+1)
	request := DeviceAuthorizeRequest{
		Kid: kid, Role: role, Sites: sites, Kind: kind, IAT: iat,
		ClaimSig: B64(SignClaimV2(engine.identity, room, kid, role, sites, keys, iat, kind)),
	}
	for epoch := int64(1); epoch <= engine.epoch; epoch++ {
		for _, domain := range engine.memberDomains(sites, epoch) {
			key := engine.cfg.domainKey(epoch, domain)
			if key == nil {
				if domain == DomainCommon {
					return DeviceRecord{}, fmt.Errorf("clé de l'époque %d indisponible", epoch)
				}
				continue
			}
			wrap, sig, err := WrapForV2(engine.identity, keys, room, epoch, domain, key)
			if err != nil {
				return DeviceRecord{}, err
			}
			request.Wraps = append(request.Wraps, KeyWrap{Epoch: epoch, Domain: domain, Wrap: wrap, Sig: sig})
		}
	}
	request.Sealed, err = sealForDevice(keys, room, deviceID, kid, DeviceSealed{
		RelayURL: engine.cfg.RelayURL, Room: room, AuthorKid: engine.identity.Kid(),
	})
	if err != nil {
		return DeviceRecord{}, err
	}
	err = engine.client.do(ctx, http.MethodPost, engine.client.roomPath("/devices/"+url.PathEscape(deviceID)+"/authorize"), nil, request, nil)
	if IsAPIError(err, "member_exists") {
		return DeviceRecord{}, errors.New("ce poste est déjà membre du groupe")
	}
	if err != nil {
		return DeviceRecord{}, err
	}
	record.Kid, record.Keys = kid, keysText
	record.PendingKid, record.PendingKeys = "", nil
	record.Authorization = &DeviceAuthorization{Status: "authorized", Role: role, Sites: sites, Kind: kind, Kid: kid,
		By: engine.identity.Kid(), At: iat}
	engine.logf("relaysync: poste %s autorisé (%s, %s, %s)", deviceID, kind, role, sites)
	return record, nil
}

// RevokeDevice withdraws a device's authorisation (an existing member is
// revoked separately).
func (engine *Engine) RevokeDevice(ctx context.Context, deviceID string) error {
	engine.mu.Lock()
	client := engine.client
	engine.mu.Unlock()
	return client.do(ctx, http.MethodPost, client.roomPath("/devices/"+url.PathEscape(deviceID)+"/revoke"), nil, map[string]any{}, nil)
}

// admitAuthorizedDevice completes a device member left pending because the
// key epoch rotated since its authorisation (claim2 and wraps again, as an
// admission), when this poste holds its authorisation.
func (engine *Engine) admitAuthorizedDevice(ctx context.Context, member Member) error {
	if !CanGrantKind(engine.cfg.Role, engine.cfg.Sites, engine.cfg.Role == RoleOwner, member.Role, member.Sites, member.Kind) {
		return nil
	}
	_, revoked := engine.cfg.Revoked[member.Kid]
	if revoked && engine.deviceAuthorized == nil {
		return nil
	}
	if check := engine.deviceAuthorized; check != nil {
		grant, ok, err := check(member.DeviceID, member.Kid)
		if err != nil {
			return fmt.Errorf("poste %s : liste des postes autorisés illisible, admission reportée: %w", member.Kid, err)
		}
		if !ok || grant.Status != "authorized" {
			return nil // authorised from another admin poste, or not at all
		}
		if grant.Role != member.Role || grant.Sites != member.Sites || grant.Kind != member.Kind {
			engine.logf("relaysync: poste %s refusé : rôle ou sites différents de l'autorisation (%s/%s/%s, relais %s/%s/%s)",
				member.DeviceID, grant.Role, grant.Sites, grant.Kind, member.Role, member.Sites, member.Kind)
			return nil
		}
		if revoked && engine.cfg.revokedSince(member.Kid, grant.At) {
			// Re-joining after a revocation: only an authorisation given
			// after that revocation lets it back in.
			return nil
		}
	}
	keys, err := member.Keys()
	if err != nil {
		return fmt.Errorf("poste %s : clés incohérentes, non admis", member.Kid)
	}
	return engine.admitWithClaim(ctx, member, keys)
}

// DeviceGrant is the data of device.authorize.
type DeviceGrant struct {
	DeviceID string `json:"deviceId"`
	Kid      string `json:"kid"`
	Role     string `json:"role"`
	Sites    string `json:"sites"`
	Kind     string `json:"kind"`
	Label    string `json:"label"`
	OS       string `json:"os"`
	Status   string `json:"status"` // authorized, revoked
	At       int64  `json:"at"`
}

// DeviceTarget keeps the allowlist (implemented by *store.Store).
type DeviceTarget interface {
	SaveRelayDevice(ctx context.Context, device store.RelayDevice) error
}

var errNotKeyMaster = errors.New("seul le site principal (propriétaire ou administrateur de tous les sites) autorise un poste")

func (applier StoreApplier) applyDeviceGrant(ctx context.Context, author Member, change Change) error {
	if author.Role != RoleOwner && !(author.Role == RoleAdmin && author.Sites == "*") {
		return errNotKeyMaster
	}
	target, ok := applier.Target.(DeviceTarget)
	if !ok {
		return fmt.Errorf("type de modification non pris en charge: %s", change.Kind)
	}
	var grant DeviceGrant
	if err := json.Unmarshal(change.Data, &grant); err != nil {
		return err
	}
	return target.SaveRelayDevice(ctx, store.RelayDevice{DeviceID: grant.DeviceID, Kid: grant.Kid, Role: grant.Role,
		Sites: grant.Sites, Kind: grant.Kind, Label: grant.Label, OS: grant.OS, Status: grant.Status, At: grant.At, By: author.Kid})
}
