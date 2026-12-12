package relaysync

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

// Owner-only admission policy v2 (PAIE-POLICY-v2 chain, PROTOCOL.md §4).

func memberStatus(t *testing.T, n *node, kid string) string {
	t.Helper()
	members, err := n.engine.Members(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, member := range members {
		if member.Kid == kid {
			return member.Status
		}
	}
	return ""
}

func setOwnerOnly(t *testing.T, owner *node, on bool) PolicyStatement {
	t.Helper()
	if err := owner.engine.SetOwnerOnlyAdmit(context.Background(), on); err != nil {
		t.Fatal(err)
	}
	chain := owner.engine.cfg.PolicyChain
	return chain[len(chain)-1]
}

// An admin with a stolen key (and a relay accepting its admission) backdates
// the claim before the "on" statement: v1 windows would have accepted it, the
// v2 snapshot does not, neither while on nor after the next "off".
func TestBackdatedAdminClaimRejectedByPolicySnapshot(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	admin := admitted(t, owner, RoleAdmin)
	before := joinNode(t, admin.invite(t, RolePaie))
	admin.sync(t)
	before.sync(t)

	on := setOwnerOnly(t, owner, true)
	beforeKid := before.engine.identity.Kid()
	if on.Seq != 1 || on.Prev != GenesisHash || !slices.Equal(on.Admitted, []string{beforeKid}) {
		t.Fatalf("on statement %+v", on)
	}
	relay.mu.Lock()
	relay.hidePolicies, relay.ignoreOwnerOnly = true, true
	relay.mu.Unlock()
	backdated := time.UnixMilli(on.TS - time.Hour.Milliseconds())
	admin.engine.now = func() time.Time { return backdated }
	intruder := joinNode(t, admin.invite(t, RolePaie))
	admin.sync(t)
	intruderKid := intruder.engine.identity.Kid()
	relay.mu.Lock()
	claim := *relay.members[intruderKid]
	relay.hidePolicies, relay.ignoreOwnerOnly = false, false
	relay.mu.Unlock()
	admin.engine.now = time.Now
	if claim.Status != StatusActive || claim.IAT >= on.TS {
		t.Fatalf("backdated admission not accepted by the relay: %+v", claim)
	}
	if got := memberStatus(t, owner, intruderKid); got != "unverified" {
		t.Fatalf("backdated claim while on: %s", got)
	}
	if got := memberStatus(t, owner, beforeKid); got != StatusActive {
		t.Fatalf("member in the snapshot: %s", got)
	}

	setOwnerOnly(t, owner, false)
	if got := memberStatus(t, owner, intruderKid); got != "unverified" {
		t.Fatalf("backdated claim after off: %s", got)
	}
	admin.sync(t)
	if got := memberStatus(t, admin, intruderKid); got != "unverified" {
		t.Fatalf("admin accepted the backdated claim: %s", got)
	}
	// Admissions after the "off" are valid again.
	late := joinNode(t, admin.invite(t, RolePaie))
	admin.sync(t)
	late.sync(t)
	if got := memberStatus(t, owner, late.engine.identity.Kid()); got != StatusActive {
		t.Fatalf("admission after off: %s", got)
	}
}

// A client offline across on→off→on learns every window from the chain (v1
// only published the latest statement) and refuses a claim admitted during
// the first period, while one admitted between the periods stays valid.
func TestOfflineClientCatchesUpAcrossPolicyChain(t *testing.T) {
	ctx := context.Background()
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	admin := admitted(t, owner, RoleAdmin)
	offline := admitted(t, owner, RoleLecteur)
	offline.sync(t)

	setOwnerOnly(t, owner, true)
	relay.mu.Lock()
	relay.hidePolicies, relay.ignoreOwnerOnly = true, true
	relay.mu.Unlock()
	intruder := joinNode(t, admin.invite(t, RolePaie))
	admin.sync(t) // admitted during the first owner-only period
	relay.mu.Lock()
	relay.hidePolicies, relay.ignoreOwnerOnly = false, false
	relay.mu.Unlock()

	off := setOwnerOnly(t, owner, false)
	if err := admin.engine.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	between := joinNode(t, admin.invite(t, RolePaie))
	admin.sync(t) // admitted while off: iat after the "off" statement
	relay.mu.Lock()
	betweenClaim := *relay.members[between.engine.identity.Kid()]
	relay.mu.Unlock()
	if betweenClaim.IAT <= off.TS {
		t.Fatalf("admin dated its claim %d at or before the off statement %d", betweenClaim.IAT, off.TS)
	}
	third := setOwnerOnly(t, owner, true)
	if !slices.Contains(third.Admitted, intruder.engine.identity.Kid()) || !slices.Contains(third.Admitted, between.engine.identity.Kid()) {
		t.Fatalf("snapshot %+v", third.Admitted)
	}

	offline.sync(t)
	chain := offline.engine.cfg.PolicyChain
	if len(chain) != 3 || chain[0].Value != "1" || chain[1].Value != "0" || chain[2].Value != "1" {
		t.Fatalf("offline chain %+v", chain)
	}
	if !offline.engine.Status(ctx).OwnerOnlyAdmit {
		t.Fatal("offline client missed the current policy")
	}
	// Listed in the third snapshot, but not in the first one while issued
	// during it: still refused.
	if got := memberStatus(t, offline, intruder.engine.identity.Kid()); got != "unverified" {
		t.Fatalf("claim from the first owner-only period: %s", got)
	}
	if got := memberStatus(t, offline, between.engine.identity.Kid()); got != StatusActive {
		t.Fatalf("claim issued between the periods: %s", got)
	}
}

// A relay hiding, rolling back, rewriting or dropping statements of the chain
// is detected, and the local chain stays enforced.
func TestPolicyChainRollbackAndGapsDetected(t *testing.T) {
	ctx := context.Background()
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	admin := admitted(t, owner, RoleAdmin)
	setOwnerOnly(t, owner, true)
	setOwnerOnly(t, owner, false)
	admin.sync(t)
	if len(admin.engine.cfg.PolicyChain) != 2 {
		t.Fatalf("admin chain %+v", admin.engine.cfg.PolicyChain)
	}
	views := map[string]func([]PolicyStatement) []PolicyStatement{
		"rolled back": func(c []PolicyStatement) []PolicyStatement { return c[:1] },
		"hidden":      func([]PolicyStatement) []PolicyStatement { return nil },
		"rewritten": func(c []PolicyStatement) []PolicyStatement {
			c[1].Value = "1"
			return c
		},
	}
	for name, view := range views {
		relay.mu.Lock()
		relay.chainView = view
		relay.mu.Unlock()
		if err := admin.engine.SyncOnce(ctx); !errors.Is(err, errPolicyRollback) {
			t.Fatalf("%s: %v", name, err)
		}
		if len(admin.engine.cfg.PolicyChain) != 2 || admin.engine.Status(ctx).OwnerOnlyAdmit {
			t.Fatalf("%s: local chain not kept", name)
		}
	}
	relay.mu.Lock()
	relay.chainView = nil
	relay.mu.Unlock()
	admin.sync(t)

	setOwnerOnly(t, owner, true)
	gaps := map[string]func([]PolicyStatement) []PolicyStatement{
		"middle dropped": func(c []PolicyStatement) []PolicyStatement { return []PolicyStatement{c[0], c[2]} },
		"latest only":    func(c []PolicyStatement) []PolicyStatement { return c[2:] },
		"forged": func(c []PolicyStatement) []PolicyStatement {
			c[2].Admitted = []string{"00000000000000000000000000000000"}
			return c
		},
	}
	for name, view := range gaps {
		relay.mu.Lock()
		relay.chainView = nil
		relay.mu.Unlock()
		token := owner.invite(t, RoleLecteur)
		relay.mu.Lock()
		relay.chainView = view
		relay.mu.Unlock()
		fresh := joinNode(t, token)
		if err := fresh.engine.SyncOnce(ctx); !errors.Is(err, errPolicyChain) {
			t.Fatalf("%s: %v", name, err)
		}
		// Against the admin's known prefix this is a gap or a rollback.
		if err := admin.engine.SyncOnce(ctx); !errors.Is(err, errPolicyChain) && !errors.Is(err, errPolicyRollback) {
			t.Fatalf("%s (known prefix): %v", name, err)
		}
	}
	relay.mu.Lock()
	relay.chainView = nil
	relay.mu.Unlock()
	admin.sync(t)
	if len(admin.engine.cfg.PolicyChain) != 3 || !admin.engine.Status(ctx).OwnerOnlyAdmit {
		t.Fatalf("admin chain %+v", admin.engine.cfg.PolicyChain)
	}
}

// A group with a v1 statement migrates on the next toggle: the first v2
// statement links to the last v1 one, the relay then refuses v1 statements,
// and the legacy window is closed by the chain.
func TestPolicyV1ToV2Migration(t *testing.T) {
	ctx := context.Background()
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	admin := admitted(t, owner, RoleAdmin)
	room := owner.engine.cfg.Room
	legacy := Policy{Name: PolicyOwnerOnlyAdmit, Value: "1", TS: time.Now().UnixMilli() - 1000}
	legacy.Sig = B64(owner.engine.identity.Sign(CanonicalPolicy(room, legacy.Name, legacy.Value, legacy.TS)))
	if err := owner.engine.client.SetPolicy(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	admin.sync(t)
	if windows := admin.engine.cfg.OwnerOnlyWindows; len(windows) != 1 || windows[0] != (AdmitWindow{From: legacy.TS}) ||
		!admin.engine.Status(ctx).OwnerOnlyAdmit {
		t.Fatalf("legacy window %+v", windows)
	}
	// Until the migration, a forged or hidden v1 statement is still ignored.
	relay.mu.Lock()
	forged := relay.policies[PolicyOwnerOnlyAdmit]
	forged.Value, forged.TS = "0", forged.TS+5
	relay.policies[PolicyOwnerOnlyAdmit] = forged
	relay.mu.Unlock()
	admin.sync(t)
	if !admin.engine.Status(ctx).OwnerOnlyAdmit {
		t.Fatal("forged v1 policy accepted")
	}
	relay.mu.Lock()
	delete(relay.policies, PolicyOwnerOnlyAdmit)
	relay.mu.Unlock()
	admin.sync(t)
	if !admin.engine.Status(ctx).OwnerOnlyAdmit {
		t.Fatal("hidden v1 policy rolled back")
	}
	relay.mu.Lock()
	relay.policies[PolicyOwnerOnlyAdmit] = legacy
	relay.mu.Unlock()

	first := setOwnerOnly(t, owner, false)
	if first.Seq != 1 || first.Prev != PolicyHash(CanonicalPolicy(room, legacy.Name, legacy.Value, legacy.TS)) {
		t.Fatalf("first v2 statement not linked to v1: %+v", first)
	}
	newer := Policy{Name: PolicyOwnerOnlyAdmit, Value: "1", TS: time.Now().UnixMilli() + 1000}
	newer.Sig = B64(owner.engine.identity.Sign(CanonicalPolicy(room, newer.Name, newer.Value, newer.TS)))
	if err := owner.engine.client.SetPolicy(ctx, newer); !IsAPIError(err, "policy_v2") {
		t.Fatalf("v1 statement after the chain started: %v", err)
	}
	admin.sync(t)
	if windows := admin.engine.cfg.OwnerOnlyWindows; len(windows) != 1 || windows[0].To != first.TS {
		t.Fatalf("legacy window not closed by the chain: %+v", windows)
	}
	if admin.engine.Status(ctx).OwnerOnlyAdmit {
		t.Fatal("policy still on after the v2 off")
	}
	late := joinNode(t, admin.invite(t, RolePaie))
	admin.sync(t)
	late.sync(t)
	if got := memberStatus(t, owner, late.engine.identity.Kid()); got != StatusActive {
		t.Fatalf("admission after the migration: %s", got)
	}
	// A fresh client verifies the link from the published v1 statement.
	fresh := admitted(t, owner, RoleLecteur)
	fresh.sync(t)
	if len(fresh.engine.cfg.PolicyChain) != 1 || fresh.engine.Status(ctx).OwnerOnlyAdmit {
		t.Fatalf("fresh client chain %+v", fresh.engine.cfg.PolicyChain)
	}
}
