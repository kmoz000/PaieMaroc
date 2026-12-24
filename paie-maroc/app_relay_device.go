package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/deviceid"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Joining a sync group by device ID (relay protocol V3.11), no token:
//
//   - the joining poste shows its device ID and asks to join (« Rejoindre
//     mon groupe »): it claims the ID with its device keys, then checks every
//     30 s whether it was authorised;
//   - on the main site, an owner or all-sites administrator types that ID
//     (« Autoriser un poste »), checks the label, OS and first-seen date, and
//     authorises it as a clone or a branch with a role. The authorisation is
//     recorded in the group (device.authorize) and stays: the same poste
//     re-joins after leaving with no new action;
//   - the poste then joins through the usual path (migrate / replace with a
//     verified snapshot), active at once.

// deviceJoin is a join by device ID (RelayJoinInput.device).
type deviceJoin struct {
	ID       string
	Identity *relaysync.Identity
	Invite   relaysync.DeviceInvite
	RelayURL string
}

// RelayDeviceView is this poste's device ID and its request.
type RelayDeviceView struct {
	DeviceID string `json:"deviceId"` // XXXX-XXXX-XXXX
	OS       string `json:"os"`
	Label    string `json:"label"`
	// Fingerprint: short code of this poste's three keys (« 123 456 789 »),
	// shown next to the ID; the owner sees the same code before authorising.
	Fingerprint string `json:"fingerprint"`
	// Status: "" (not asked), waiting, authorized, revoked, reconfirm.
	Status string `json:"status"`
	Kind   string `json:"kind"`
	Role   string `json:"role"`
	Sites  string `json:"sites"`
	// Preview: what this poste holds, when authorised and a choice
	// (migrate / replace) is needed before joining.
	Preview *RelayJoinPreview `json:"preview,omitempty"`
}

func (app *App) deviceID() string {
	if app.relay == nil || app.relay.dataDir == "" {
		return ""
	}
	id, err := deviceid.Current(app.relay.dataDir)
	if err != nil {
		return ""
	}
	return id
}

func deviceOS() string {
	switch runtime.GOOS {
	case "windows":
		return "Windows"
	case "darwin":
		return "macOS"
	}
	return "Linux"
}

func deviceDefaultLabel() string {
	name, _ := os.Hostname()
	name = strings.TrimSuffix(strings.TrimSpace(name), ".local")
	if name == "" || len([]rune(name)) > 80 {
		return "Poste"
	}
	return name
}

// deviceRelayURL is the relay a device claims on (no token to carry one):
// the hosted relay, or PAIEMAROC_RELAY_URL (local tests).
func deviceRelayURL() (string, error) {
	return checkRelayURL(os.Getenv("PAIEMAROC_RELAY_URL"))
}

// RelayDeviceInfo returns this poste's device ID (window only; no account
// needed: the first-run wizard shows it before the administrator exists).
// The ID is not a secret: it is shown to be read out to the owner.
func (app *App) RelayDeviceInfo() (RelayDeviceView, error) {
	if app.principal != nil {
		return RelayDeviceView{}, errors.New("identifiant du poste réservé à la fenêtre de l'application")
	}
	if err := app.requireRelayReady(); err != nil {
		return RelayDeviceView{}, err
	}
	id, err := deviceid.Current(app.relay.dataDir)
	if err != nil {
		return RelayDeviceView{}, fmt.Errorf("identifiant du poste indisponible: %w", err)
	}
	identity, err := relaysync.LoadDeviceIdentity(app.relay.dataDir)
	if err != nil {
		return RelayDeviceView{}, err
	}
	return RelayDeviceView{DeviceID: deviceid.Format(id), OS: deviceOS(), Label: deviceDefaultLabel(),
		Fingerprint: deviceid.KeyFingerprint(relaysync.KeysHash(identity.Public()))}, nil
}

// RelayDeviceRequest asks to join a group with this poste's device ID
// (claim), then checks whether it was authorised; see RelayDeviceCheck.
func (app *App) RelayDeviceRequest(input RelayJoinInput) (RelayDeviceView, error) {
	return app.relayDevice(input, true)
}

// RelayDeviceCheck checks (without a new claim) whether this poste was
// authorised, and joins when it was. The window calls it every 30 s while
// waiting. input.Mode is required when the poste holds data.
func (app *App) RelayDeviceCheck(input RelayJoinInput) (RelayDeviceView, error) {
	return app.relayDevice(input, false)
}

func (app *App) relayDevice(input RelayJoinInput, claim bool) (RelayDeviceView, error) {
	if app.principal != nil {
		return RelayDeviceView{}, errors.New("adhésion réservée à la fenêtre de l'application")
	}
	if _, err := app.requireAdmin(); err != nil {
		return RelayDeviceView{}, err
	}
	view, err := app.RelayDeviceInfo()
	if err != nil {
		return view, err
	}
	if err := app.refuseIfConfigured(); err != nil {
		return view, err
	}
	label, err := checkRelayLabel(input.InstanceLabel, view.Label)
	if err != nil {
		return view, err
	}
	view.Label = label
	id, _ := deviceid.Parse(view.DeviceID)
	identity, err := relaysync.LoadDeviceIdentity(app.relay.dataDir)
	if err != nil {
		return view, err
	}
	relayURL, err := deviceRelayURL()
	if err != nil {
		return view, err
	}
	ctx, cancel := context.WithTimeout(app.ctx, 20*time.Second)
	defer cancel()
	if claim {
		if _, err := relaysync.ClaimDevice(ctx, relayURL, nil, identity, id, label, view.OS, true); err != nil {
			return view, err
		}
		if err := writeDeviceRequest(app.relay.dataDir, label); err != nil {
			log.Printf("relais: demande d'adhésion par identifiant non mémorisée: %v", err)
		}
		app.startDevicePoll(label)
	} else if _, asked := readDeviceRequest(app.relay.dataDir); !asked {
		return view, nil // nothing asked yet: no request to the relay
	}
	invites, err := relaysync.FetchDeviceInvites(ctx, relayURL, nil, identity, id)
	if relaysync.IsAPIError(err, "device_unknown") || relaysync.IsAPIError(err, "not_found") {
		view.Status = ""
		return view, nil // not asked yet (or the claim expired)
	}
	if err != nil {
		return view, err
	}
	view.Status = invites.Status
	if invites.Status == "revoked" {
		_ = os.Remove(deviceRequestPath(app.relay.dataDir))
	}
	if invites.Status != "authorized" || len(invites.Invites) == 0 {
		return view, nil
	}
	invite := slices.MaxFunc(invites.Invites, func(a, b relaysync.DeviceInvite) int {
		return int(a.AuthorizedAt - b.AuthorizedAt)
	})
	view.Kind, view.Role, view.Sites = invite.Kind, invite.Role, invite.Sites
	content, err := relaysync.OpenDeviceInvite(identity, id, invite)
	if err != nil {
		return view, err
	}
	if strings.TrimRight(content.RelayURL, "/") != strings.TrimRight(relayURL, "/") {
		// Anyone can seal to this poste's public keys: only the relay the
		// request went to is trusted to name the group.
		return view, errors.New("invitation refusée : elle désigne un autre relais que celui de la demande")
	}
	inventory, err := app.store.GroupJoinInventory(app.ctx)
	if err != nil {
		return view, err
	}
	if inventory.HasData && input.Mode != JoinMigrate && input.Mode != JoinReplace {
		view.Preview = &RelayJoinPreview{Employees: inventory.Employees, Periods: inventory.Periods,
			PayrollEntries: inventory.PayrollEntries, Navette: inventory.Navette, Leaves: inventory.Leaves,
			Punches: inventory.Punches, Talents: inventory.Talents, Sites: inventory.Sites, HasData: true, Kind: invite.Kind,
			RelayHost: relaysync.RelayHost(content.RelayURL), NeedsChoice: true}
		return view, nil
	}
	input.InstanceLabel = label
	input.device = &deviceJoin{ID: id, Identity: identity, Invite: invite, RelayURL: content.RelayURL}
	if _, err := app.relayJoin(input); err != nil {
		return view, err
	}
	_ = os.Remove(deviceRequestPath(app.relay.dataDir))
	emitRelayUI(relayDataReloadEvent, "device-joined")
	view.Status = "joined"
	return view, nil
}

// ---------------------------------------------------------------- owner side

// RelayDeviceAuthorizeInput authorises a poste by its device ID.
type RelayDeviceAuthorizeInput struct {
	DeviceID string `json:"deviceId"`
	Role     string `json:"role"`
	// Kind: clone (every site) or branch (its own site).
	Kind  string `json:"kind"`
	Sites string `json:"sites"`
	// ConfirmNewKeys: the poste was reinstalled and shows new keys.
	ConfirmNewKeys bool `json:"confirmNewKeys"`
}

// RelayDeviceRecordView is a claimed poste, for the owner to check.
type RelayDeviceRecordView struct {
	DeviceID  string `json:"deviceId"`
	Label     string `json:"label"`
	OS        string `json:"os"`
	FirstSeen int64  `json:"firstSeen"`
	LastSeen  int64  `json:"lastSeen"`
	NewKeys   bool   `json:"newKeys"`
	// Fingerprint: short code of the three keys an authorisation pins (the
	// new keys when NewKeys), derived from the keys themselves (KeysHash);
	// "" when the keys do not match their kid.
	Fingerprint  string `json:"fingerprint"`
	Status       string `json:"status"` // "", authorized, revoked
	Role         string `json:"role"`
	Sites        string `json:"sites"`
	Kind         string `json:"kind"`
	AuthorizedAt int64  `json:"authorizedAt"`
}

func deviceRecordView(record relaysync.DeviceRecord) RelayDeviceRecordView {
	view := RelayDeviceRecordView{DeviceID: deviceid.Format(record.DeviceID), Label: record.Label, OS: record.OS,
		FirstSeen: record.FirstSeen, LastSeen: record.LastSeen, NewKeys: record.PendingKid != ""}
	kid, keys := record.Kid, record.Keys
	if record.PendingKid != "" && record.PendingKeys != nil {
		kid, keys = record.PendingKid, *record.PendingKeys
	}
	if public, err := (relaysync.Member{Kid: kid, SigPub: keys.SigPub, XPub: keys.XPub, KEMPub: keys.KEMPub}).Keys(); err == nil {
		view.Fingerprint = deviceid.KeyFingerprint(relaysync.KeysHash(public))
	}
	if auth := record.Authorization; auth != nil {
		view.Status, view.Role, view.Sites, view.Kind, view.AuthorizedAt = auth.Status, auth.Role, auth.Sites, auth.Kind, auth.At
	}
	return view
}

func (app *App) deviceAdminEngine() (*relaysync.Engine, error) {
	if _, err := app.requireAdmin(); err != nil {
		return nil, err
	}
	engine := app.relayEngine()
	if engine == nil {
		return nil, errors.New("synchronisation non configurée sur ce poste")
	}
	status := engine.Snapshot()
	if status.Role != relaysync.RoleOwner && !(status.Role == relaysync.RoleAdmin && status.Sites == "*") {
		return nil, errors.New("seul le site principal (propriétaire ou administrateur de tous les sites) autorise un poste")
	}
	return engine, nil
}

// RelayLookupDevice reads a poste by the exact ID shown on it.
func (app *App) RelayLookupDevice(deviceID string) (RelayDeviceRecordView, error) {
	engine, err := app.deviceAdminEngine()
	if err != nil {
		return RelayDeviceRecordView{}, err
	}
	id, err := deviceid.Parse(deviceID)
	if err != nil {
		return RelayDeviceRecordView{}, err
	}
	ctx, cancel := context.WithTimeout(app.ctx, 20*time.Second)
	defer cancel()
	record, err := engine.LookupDevice(ctx, id)
	if err != nil {
		return RelayDeviceRecordView{}, err
	}
	return deviceRecordView(record), nil
}

// RelayNearbyDevices lists the postes asking to join from this network
// (a convenience: a branch on another network is added by its ID).
func (app *App) RelayNearbyDevices() ([]RelayDeviceRecordView, error) {
	engine, err := app.deviceAdminEngine()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(app.ctx, 20*time.Second)
	defer cancel()
	records, err := engine.NearbyDevices(ctx)
	if err != nil {
		return nil, err
	}
	views := make([]RelayDeviceRecordView, 0, len(records))
	for _, record := range records {
		views = append(views, deviceRecordView(record))
	}
	return views, nil
}

// RelayAuthorizeDevice authorises a poste as a clone or a branch.
func (app *App) RelayAuthorizeDevice(input RelayDeviceAuthorizeInput) (RelayDeviceRecordView, error) {
	engine, err := app.deviceAdminEngine()
	if err != nil {
		return RelayDeviceRecordView{}, err
	}
	id, err := deviceid.Parse(input.DeviceID)
	if err != nil {
		return RelayDeviceRecordView{}, err
	}
	kind := input.Kind
	if kind != relaysync.InstallBranch {
		kind = relaysync.InstallClone
	}
	sites := strings.TrimSpace(input.Sites)
	if sites == "" {
		sites = "*" // a clone of every site
	}
	if !relaysync.ValidRole(input.Role) || input.Role == relaysync.RoleOwner {
		return RelayDeviceRecordView{}, errors.New("rôle invalide")
	}
	ctx, cancel := context.WithTimeout(app.ctx, 60*time.Second)
	defer cancel()
	record, err := engine.AuthorizeDevice(ctx, id, input.Role, sites, kind, input.ConfirmNewKeys)
	if err != nil {
		return RelayDeviceRecordView{}, err
	}
	auth := record.Authorization
	app.recordDevice(store.RelayDevice{DeviceID: id, Kid: record.Kid, Role: auth.Role, Sites: auth.Sites, Kind: auth.Kind,
		Label: record.Label, OS: record.OS, Status: "authorized", At: auth.At, By: auth.By})
	return deviceRecordView(record), nil
}

// RelayRevokeDevice withdraws a poste's authorisation (a poste already in
// the group is removed with « Révoquer » on its member line).
func (app *App) RelayRevokeDevice(deviceID string) error {
	engine, err := app.deviceAdminEngine()
	if err != nil {
		return err
	}
	id, err := deviceid.Parse(deviceID)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(app.ctx, 20*time.Second)
	defer cancel()
	if err := engine.RevokeDevice(ctx, id); err != nil {
		return err
	}
	previous := store.RelayDevice{DeviceID: id}
	if list, err := app.store.ListRelayDevices(app.ctx); err == nil {
		for _, device := range list {
			if device.DeviceID == id {
				previous = device
			}
		}
	}
	// After the authorisation it withdraws, whatever the clock says.
	previous.Status, previous.At, previous.By = "revoked", max(relaysync.CorrectedNow().UnixMilli(), previous.At+1), engine.Snapshot().Kid
	if previous.Kid == "" {
		previous.Kid = "-"
	}
	app.recordDevice(previous)
	return nil
}

// RelayAuthorizedDevices lists the postes authorised or revoked in the group.
func (app *App) RelayAuthorizedDevices() ([]store.RelayDevice, error) {
	if _, err := app.requireAdmin(); err != nil {
		return nil, err
	}
	list, err := app.store.ListRelayDevices(app.ctx)
	for i := range list {
		list[i].DeviceID = deviceid.Format(list[i].DeviceID)
	}
	return list, err
}

// recordDevice keeps the allowlist entry locally and sends it to the group.
func (app *App) recordDevice(device store.RelayDevice) {
	if err := app.store.SaveRelayDevice(app.ctx, device); err != nil {
		log.Printf("relais: poste %s non enregistré localement: %v", device.DeviceID, err)
	}
	engine := app.relayEngine()
	if engine == nil {
		return
	}
	change, err := relaysync.NewChange(relaysync.KindDeviceAuthorize, "*", relaysync.DeviceGrant{DeviceID: device.DeviceID,
		Kid: device.Kid, Role: device.Role, Sites: device.Sites, Kind: device.Kind, Label: device.Label, OS: device.OS,
		Status: device.Status, At: device.At})
	if err == nil {
		err = engine.Enqueue(app.ctx, change)
	}
	if err != nil {
		log.Printf("relais: autorisation du poste %s non envoyée au groupe: %v", device.DeviceID, err)
	}
}

// deviceAuthorized returns the group's allowlist entry of a device for these
// keys (a pending device member is admitted when it matches).
func (app *App) deviceAuthorized(deviceID, kid string) (relaysync.DeviceGrant, bool, error) {
	list, err := app.store.ListRelayDevices(app.ctx)
	if err != nil {
		return relaysync.DeviceGrant{}, false, err
	}
	for _, device := range list {
		if device.DeviceID == deviceID && device.Kid == kid {
			return relaysync.DeviceGrant{DeviceID: device.DeviceID, Kid: device.Kid, Role: device.Role, Sites: device.Sites,
				Kind: device.Kind, Status: device.Status, At: device.At}, true, nil
		}
	}
	return relaysync.DeviceGrant{}, false, nil
}

// ---------------------------------------------------------------- polling

func deviceRequestPath(dataDir string) string {
	return filepath.Join(dataDir, "relay", "device-request.json")
}

type deviceRequest struct {
	Label string `json:"label"`
	At    string `json:"at"`
}

func writeDeviceRequest(dataDir, label string) error {
	raw, err := json.Marshal(deviceRequest{Label: label, At: time.Now().UTC().Format(time.RFC3339)})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(deviceRequestPath(dataDir)), 0o700); err != nil {
		return err
	}
	return os.WriteFile(deviceRequestPath(dataDir), raw, 0o600)
}

func readDeviceRequest(dataDir string) (deviceRequest, bool) {
	raw, err := os.ReadFile(deviceRequestPath(dataDir))
	if err != nil {
		return deviceRequest{}, false
	}
	var request deviceRequest
	return request, json.Unmarshal(raw, &request) == nil
}

var devicePollRunning atomic.Bool

// devicePollEvery is the interval of the background check (one request in
// flight; the relay allows far more).
var devicePollEvery = 30 * time.Second

// resumeDevicePoll restarts the background check of a request sent before
// the application was closed.
func (app *App) resumeDevicePoll() {
	if request, ok := readDeviceRequest(app.relay.dataDir); ok {
		app.startDevicePoll(request.Label)
	}
}

// startDevicePoll checks in the background, every 30 s, whether this poste
// was authorised, and joins when it holds no data (with data, the window
// asks « migrer » or « repartir »). It stops once joined, revoked, the
// request withdrawn, or the application closed. Single-flight.
func (app *App) startDevicePoll(label string) {
	if !devicePollRunning.CompareAndSwap(false, true) {
		return
	}
	ctx := app.relay.ctx
	go func() {
		defer devicePollRunning.Store(false)
		for {
			wait := devicePollEvery + time.Duration(rand.Int64N(int64(5*time.Second)))
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			if app.relayEngine() != nil {
				return // joined (here or from the window)
			}
			if _, asked := readDeviceRequest(app.relay.dataDir); !asked {
				return
			}
			view, err := app.relayDevice(RelayJoinInput{InstanceLabel: label}, false)
			switch {
			case err != nil:
				log.Printf("relais: vérification de l'autorisation du poste: %v", err)
			case view.Status == "joined" || view.Status == "revoked":
				return
			case view.Preview != nil:
				emitRelayUI(relayDataReloadEvent, "device-authorized")
			}
		}
	}()
}
