package relaysync

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/deviceid"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

type devicePoste struct {
	dir      string
	identity *Identity
	id       string
}

func newDevicePoste(t *testing.T, machine string) *devicePoste {
	t.Helper()
	dir := t.TempDir()
	identity, err := LoadDeviceIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	return &devicePoste{dir: dir, identity: identity, id: deviceid.Derive(machine)}
}

func (d *devicePoste) claim(t *testing.T, relay *fakeRelay, label string) DeviceClaimStatus {
	t.Helper()
	status, err := ClaimDevice(context.Background(), relay.server.URL, nil, d.identity, d.id, label, "windows", true)
	if err != nil {
		t.Fatal(err)
	}
	return status
}

// join reads the invite and joins with a fresh config folder (as after a
// leave or a reinstall that kept the keys).
func (d *devicePoste) join(t *testing.T, relay *fakeRelay) (*node, error) {
	t.Helper()
	invites, err := FetchDeviceInvites(context.Background(), relay.server.URL, nil, d.identity, d.id)
	if err != nil {
		return nil, err
	}
	if invites.Status != "authorized" || len(invites.Invites) != 1 {
		return nil, errors.New("invite status " + invites.Status)
	}
	options, state, rec, dir := nodeOptions(t)
	engine, err := JoinGroupByDevice(context.Background(), options, d.identity, d.id, invites.Invites[0], "Poste "+d.id[:4])
	if err != nil {
		return nil, err
	}
	n := &node{engine, state, rec, dir}
	if err := engine.SyncOnce(context.Background()); err != nil {
		return n, err
	}
	return n, nil
}

func TestDeviceKeysAreKeptInTheDataFolder(t *testing.T) {
	dir := t.TempDir()
	first, err := LoadDeviceIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := LoadDeviceIdentity(dir)
	if first.Kid() != again.Kid() {
		t.Fatal("device keys not kept")
	}
	if other, _ := LoadDeviceIdentity(t.TempDir()); other.Kid() == first.Kid() {
		t.Fatal("two folders share keys")
	}
}

// Claim, authorise as a clone, join (active at once, data received), then
// re-join after leaving with no action from the owner.
func TestDeviceClaimAuthoriseJoinAndRejoin(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwnerV2(t, relay)
	owner.sync(t)
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "E1", "Amina"))
	owner.sync(t)
	device := newDevicePoste(t, "machine-clone")
	if status := device.claim(t, relay, "PC compta"); status.Status != "pinned" || status.Kid != device.identity.Kid() {
		t.Fatalf("claim %+v", status)
	}
	if invites, _ := FetchDeviceInvites(context.Background(), relay.server.URL, nil, device.identity, device.id); invites.Status != "waiting" {
		t.Fatalf("before authorisation: %+v", invites)
	}
	record, err := owner.engine.LookupDevice(context.Background(), device.id)
	if err != nil || record.Label != "PC compta" || record.OS != "windows" || record.FirstSeen == 0 {
		t.Fatalf("lookup %+v %v", record, err)
	}
	if _, err := owner.engine.AuthorizeDevice(context.Background(), device.id, RolePaie, "*", InstallClone, false); err != nil {
		t.Fatal(err)
	}
	clone, err := device.join(t, relay)
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	status := clone.engine.Status(context.Background())
	if status.Membership != StatusActive || status.Kind != InstallClone || status.Role != RolePaie || status.Sites != "*" {
		t.Fatalf("clone status %+v", status)
	}
	if clone.value(KindEmployeeSave+"/E1") != "Amina" {
		t.Fatalf("clone missed the group data: %v", clone.rec.values)
	}
	// Left (local reset), then « Rejoindre mon groupe » again: no owner action.
	again, err := device.join(t, relay)
	if err != nil {
		t.Fatalf("re-join: %v", err)
	}
	if again.engine.Status(context.Background()).Membership != StatusActive || again.value(KindEmployeeSave+"/E1") != "Amina" {
		t.Fatal("re-join not active or without data")
	}
}

// A branch gets its own site only; an unknown site domain key is created.
func TestDeviceBranchGetsItsSite(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwnerV2(t, relay)
	owner.sync(t)
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "E1", "Siège"), change(t, KindEmployeeSave, "SITE-02", "E2", "Agadir"))
	owner.sync(t)
	device := newDevicePoste(t, "machine-branch")
	device.claim(t, relay, "Agadir")
	if _, err := owner.engine.AuthorizeDevice(context.Background(), device.id, RoleAdmin, "*", InstallBranch, false); err == nil {
		t.Fatal("branch authorised on every site")
	}
	if _, err := owner.engine.AuthorizeDevice(context.Background(), device.id, RoleAdmin, "SITE-02", InstallBranch, false); err != nil {
		t.Fatal(err)
	}
	branch, err := device.join(t, relay)
	if err != nil {
		t.Fatal(err)
	}
	status := branch.engine.Status(context.Background())
	if status.Kind != InstallBranch || status.Sites != "SITE-02" {
		t.Fatalf("branch status %+v", status)
	}
	if branch.value(KindEmployeeSave+"/E2") != "Agadir" || branch.value(KindEmployeeSave+"/E1") != "" {
		t.Fatalf("branch data %v", branch.rec.values)
	}
}

func TestDeviceRevokedIsRefused(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwnerV2(t, relay)
	owner.sync(t)
	device := newDevicePoste(t, "machine-revoked")
	device.claim(t, relay, "Ancien PC")
	if _, err := owner.engine.AuthorizeDevice(context.Background(), device.id, RolePaie, "*", InstallClone, false); err != nil {
		t.Fatal(err)
	}
	before, err := FetchDeviceInvites(context.Background(), relay.server.URL, nil, device.identity, device.id)
	if err != nil || len(before.Invites) != 1 {
		t.Fatalf("invite before revocation: %+v %v", before, err)
	}
	if err := owner.engine.RevokeDevice(context.Background(), device.id); err != nil {
		t.Fatal(err)
	}
	invites, err := FetchDeviceInvites(context.Background(), relay.server.URL, nil, device.identity, device.id)
	if err != nil || invites.Status != "revoked" || len(invites.Invites) != 0 {
		t.Fatalf("revoked device still invited: %+v %v", invites, err)
	}
	// An invite read before the revocation no longer opens the group.
	options, _, _, _ := nodeOptions(t)
	if _, err := JoinGroupByDevice(context.Background(), options, device.identity, device.id, before.Invites[0], "PC"); !IsAPIError(err, "device_revoked") {
		t.Fatalf("revoked device joined: %v", err)
	}
}

// Another poste claiming the same device ID with other keys (a copy of the
// ID, or a reinstall that lost the keys) is not invited until the owner
// re-confirms with « nouvelle installation ».
func TestDeviceKeyMismatchNeedsReconfirmation(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwnerV2(t, relay)
	owner.sync(t)
	device := newDevicePoste(t, "machine-shared")
	device.claim(t, relay, "PC original")
	if _, err := owner.engine.AuthorizeDevice(context.Background(), device.id, RolePaie, "*", InstallClone, false); err != nil {
		t.Fatal(err)
	}
	impostor := &devicePoste{dir: t.TempDir(), identity: NewIdentity(), id: device.id}
	if status := impostor.claim(t, relay, "PC original"); status.Status != "reconfirm" {
		t.Fatalf("other keys pinned silently: %+v", status)
	}
	if invites, err := FetchDeviceInvites(context.Background(), relay.server.URL, nil, impostor.identity, impostor.id); err != nil || len(invites.Invites) != 0 {
		t.Fatalf("other keys invited without the owner: %+v %v", invites, err)
	}
	if _, err := owner.engine.AuthorizeDevice(context.Background(), device.id, RolePaie, "*", InstallClone, false); err == nil ||
		!strings.Contains(err.Error(), "nouvelle installation") {
		t.Fatalf("new keys accepted without confirmation: %v", err)
	}
	if _, err := owner.engine.AuthorizeDevice(context.Background(), device.id, RolePaie, "*", InstallClone, true); err != nil {
		t.Fatal(err)
	}
	reinstalled, err := impostor.join(t, relay)
	if err != nil {
		t.Fatalf("re-confirmed keys: %v", err)
	}
	if reinstalled.engine.Status(context.Background()).Membership != StatusActive {
		t.Fatal("re-confirmed poste not active")
	}
}

// The key epoch rotated between authorisation and join: the device member is
// pending until an admin completes it (automatic on the owner's poste).
func TestDeviceAuthorisedBeforeARekeyIsCompletedByTheOwner(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwnerV2(t, relay)
	owner.sync(t)
	device := newDevicePoste(t, "machine-rekey")
	device.claim(t, relay, "PC")
	if _, err := owner.engine.AuthorizeDevice(context.Background(), device.id, RolePaie, "*", InstallClone, false); err != nil {
		t.Fatal(err)
	}
	owner.engine.mu.Lock()
	err := owner.engine.rekey(context.Background())
	owner.engine.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	clone, err := device.join(t, relay)
	if !errors.Is(err, errPending) {
		t.Fatalf("join after a rekey: %v", err)
	}
	owner.sync(t) // admits the authorised device
	clone.sync(t)
	if clone.engine.Status(context.Background()).Membership != StatusActive {
		t.Fatal("authorised device not completed by the owner")
	}
}

// A pending device member is admitted only by a poste whose allowlist holds
// its authorisation with the same role, sites and kind; an unreadable
// allowlist postpones it (retried at the next sync).
func TestDevicePendingAdmissionFollowsTheAllowlist(t *testing.T) {
	cases := []struct {
		name  string
		hook  func(id, kid string) (DeviceGrant, bool, error)
		admit bool
	}{
		{"not listed", func(string, string) (DeviceGrant, bool, error) { return DeviceGrant{}, false, nil }, false},
		{"relay raised the role", func(string, string) (DeviceGrant, bool, error) {
			return DeviceGrant{Status: "authorized", Role: RoleLecteur, Sites: "*", Kind: InstallClone}, true, nil
		}, false},
		{"revoked", func(string, string) (DeviceGrant, bool, error) {
			return DeviceGrant{Status: "revoked", Role: RolePaie, Sites: "*", Kind: InstallClone}, true, nil
		}, false},
		{"allowlist unreadable", func(string, string) (DeviceGrant, bool, error) {
			return DeviceGrant{}, false, errors.New("connexion perdue")
		}, false},
		{"listed", func(string, string) (DeviceGrant, bool, error) {
			return DeviceGrant{Status: "authorized", Role: RolePaie, Sites: "*", Kind: InstallClone}, true, nil
		}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			relay := newFakeRelay(t)
			owner := newOwnerV2(t, relay)
			owner.sync(t)
			device := newDevicePoste(t, "machine-"+tc.name)
			device.claim(t, relay, "PC")
			if _, err := owner.engine.AuthorizeDevice(context.Background(), device.id, RolePaie, "*", InstallClone, false); err != nil {
				t.Fatal(err)
			}
			owner.engine.mu.Lock()
			err := owner.engine.rekey(context.Background())
			owner.engine.deviceAuthorized = tc.hook
			owner.engine.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			clone, err := device.join(t, relay)
			if !errors.Is(err, errPending) {
				t.Fatalf("join after a rekey: %v", err)
			}
			_ = owner.engine.SyncOnce(context.Background())
			err = clone.engine.SyncOnce(context.Background())
			if admitted := err == nil; admitted != tc.admit {
				t.Fatalf("admitted=%v, want %v (%v)", admitted, tc.admit, err)
			}
		})
	}
}

type deviceSink struct {
	Target
	saved []store.RelayDevice
}

func (sink *deviceSink) SaveRelayDevice(_ context.Context, device store.RelayDevice) error {
	sink.saved = append(sink.saved, device)
	return nil
}

func TestDeviceGrantAppliesOnlyFromTheMainSite(t *testing.T) {
	sink := &deviceSink{}
	applier := StoreApplier{Target: sink}
	grant := DeviceGrant{DeviceID: deviceid.Derive("m"), Kid: strings.Repeat("b", 32), Role: RolePaie, Sites: "*", Kind: InstallClone, Status: "authorized", At: 5}
	change, err := NewChange(KindDeviceAuthorize, "*", grant)
	if err != nil {
		t.Fatal(err)
	}
	if err := applier.applyDeviceGrant(context.Background(), Member{Kid: "x", Role: RoleAdmin, Sites: "SITE-02"}, change); err == nil {
		t.Fatal("branch admin wrote the allowlist")
	}
	if err := applier.applyDeviceGrant(context.Background(), Member{Kid: "o", Role: RoleOwner, Sites: "*"}, change); err != nil {
		t.Fatal(err)
	}
	if len(sink.saved) != 1 || sink.saved[0].By != "o" || sink.saved[0].Status != "authorized" {
		t.Fatalf("saved %+v", sink.saved)
	}
}

// The fingerprint vectors (shared with the frontend) start from public
// keys: KeysHash must give the hash they list.
func TestDeviceFingerprintVectorsUseKeysHash(t *testing.T) {
	raw, err := os.ReadFile("../deviceid/testdata/fingerprint_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct {
		KeysHash    string `json:"keysHash"`
		Fingerprint string `json:"fingerprint"`
		SigPubHex   string `json:"sigPubHex"`
		XPubHex     string `json:"xPubHex"`
		KEMPubHex   string `json:"kemPubHex"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, vector := range vectors {
		if vector.SigPubHex == "" {
			continue
		}
		sig, err1 := hex.DecodeString(vector.SigPubHex)
		x, err2 := hex.DecodeString(vector.XPubHex)
		kem, err3 := hex.DecodeString(vector.KEMPubHex)
		if err := errors.Join(err1, err2, err3); err != nil {
			t.Fatal(err)
		}
		hash := KeysHash(PublicKeys{Sig: sig, X: x, KEM: kem})
		if hash != vector.KeysHash || deviceid.KeyFingerprint(hash) != vector.Fingerprint {
			t.Errorf("KeysHash = %s (%s), want %s (%s)", hash, deviceid.KeyFingerprint(hash), vector.KeysHash, vector.Fingerprint)
		}
		checked++
	}
	if checked < 2 {
		t.Fatalf("only %d vectors with keys", checked)
	}
}
