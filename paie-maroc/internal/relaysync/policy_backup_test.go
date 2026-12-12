package relaysync

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

// "Seul le propriétaire peut admettre": an admin leaves the joiner pending
// (and does not revoke it), the owner admits it, and the statement is
// verified against the owner key and kept even if the relay later hides it.
func TestOwnerOnlyAdmissionPolicy(t *testing.T) {
	ctx := context.Background()
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	admin := admitted(t, owner, RoleAdmin)
	if err := admin.engine.SetOwnerOnlyAdmit(ctx, true); err == nil {
		t.Fatal("an admin changed the owner policy")
	}
	if err := owner.engine.SetOwnerOnlyAdmit(ctx, true); err != nil {
		t.Fatal(err)
	}
	admin.sync(t)
	if !admin.engine.Status(ctx).OwnerOnlyAdmit {
		t.Fatal("admin did not see the policy")
	}
	joiner := joinNode(t, admin.invite(t, RolePaie))
	admin.sync(t) // must not admit nor reject
	relay.mu.Lock()
	status := relay.members[joiner.engine.identity.Kid()].Status
	relay.mu.Unlock()
	if status != StatusPending {
		t.Fatalf("joiner %s while the owner alone admits", status)
	}
	// A relay forging or rolling back the statement is detected, and the
	// known statement stays enforced.
	tampered := map[string]func([]PolicyStatement) []PolicyStatement{
		"forged": func(chain []PolicyStatement) []PolicyStatement {
			forged := chain[len(chain)-1]
			forged.Value, forged.Admitted = "0", []string{}
			return append(chain[:len(chain)-1], forged)
		},
		"forged next": func(chain []PolicyStatement) []PolicyStatement {
			last := chain[len(chain)-1]
			return append(chain, PolicyStatement{V: 2, Seq: last.Seq + 1, Prev: last.Hash(relay.room), Name: PolicyOwnerOnlyAdmit,
				Value: "0", TS: last.TS + 5, Admitted: []string{}, Sig: last.Sig})
		},
		"hidden": func([]PolicyStatement) []PolicyStatement { return nil },
	}
	for name, view := range tampered {
		relay.mu.Lock()
		relay.chainView = view
		relay.mu.Unlock()
		if err := admin.engine.SyncOnce(ctx); !errors.Is(err, errPolicyRollback) && !errors.Is(err, errPolicyChain) {
			t.Fatalf("%s policy: %v", name, err)
		}
		if !admin.engine.Status(ctx).OwnerOnlyAdmit {
			t.Fatalf("%s policy accepted", name)
		}
	}
	relay.mu.Lock()
	relay.chainView = nil
	relay.mu.Unlock()
	owner.sync(t) // the owner admits
	if err := joiner.engine.SyncOnce(ctx); err != nil {
		t.Fatalf("joiner not admitted by the owner: %v", err)
	}
	if err := owner.engine.SetOwnerOnlyAdmit(ctx, false); err != nil {
		t.Fatal(err)
	}
	admin.sync(t)
	if admin.engine.Status(ctx).OwnerOnlyAdmit {
		t.Fatal("policy not turned off")
	}
}

func TestEncryptedBackupsRoundTrip(t *testing.T) {
	ctx := context.Background()
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	paie := admitted(t, owner, RolePaie, "SITE-01")
	data := bytes.Repeat([]byte("paiebak "), 4096)
	if err := owner.engine.UploadBackup(ctx, "b1", data); !errors.Is(err, ErrBackupDisabled) {
		t.Fatalf("upload while disabled: %v", err)
	}
	relay.mu.Lock()
	relay.backupEnabled = true
	relay.mu.Unlock()
	owner.sync(t)
	paie.sync(t)
	if owner.engine.DailyBackupDue() {
		t.Fatal("daily backup due while the setting is off")
	}
	if err := owner.engine.UploadBackup(ctx, "b1", data); err != nil {
		t.Fatal(err)
	}
	relay.mu.Lock()
	stored := append([]byte(nil), relay.backups["b1"]...)
	relay.mu.Unlock()
	if bytes.Contains(stored, []byte("paiebak")) {
		t.Fatal("the relay stores the backup in clear")
	}
	if err := paie.engine.UploadBackup(ctx, "b2", data); err == nil {
		t.Fatal("a site-limited paie instance uploaded a backup")
	}
	list, err := paie.engine.ListBackups(ctx)
	if err != nil || len(list.Backups) != 1 || list.Backups[0].Name != "b1" {
		t.Fatalf("list %+v %v", list, err)
	}
	got, err := paie.engine.DownloadBackup(ctx, "b1")
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("download: %v", err)
	}
	// A blob renamed by the relay does not open (name bound in the AAD).
	relay.mu.Lock()
	relay.backups["b3"] = stored
	relay.mu.Unlock()
	if _, err := paie.engine.DownloadBackup(ctx, "b3"); err == nil {
		t.Fatal("renamed backup accepted")
	}
	// After a key rotation, older backups still open.
	if err := owner.engine.Revoke(ctx, paie.engine.identity.Kid()); err != nil {
		t.Fatal(err)
	}
	if got, err := owner.engine.DownloadBackup(ctx, "b1"); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("download after rekey: %v", err)
	}
	if err := owner.engine.SetDailyBackup(true); err != nil || !owner.engine.Status(ctx).DailyBackup {
		t.Fatal(err)
	}
	if owner.engine.DailyBackupDue() {
		t.Fatal("daily backup due right after an upload")
	}
	if err := owner.engine.DeleteBackup(ctx, "b1"); err != nil {
		t.Fatal(err)
	}
	if list, _ := owner.engine.ListBackups(ctx); len(list.Backups) != 0 {
		t.Fatalf("after delete %+v", list)
	}
}

// A compromised relay hides the owner-only policy from an admin and accepts
// its admission anyway: every client that knows the policy refuses the new
// member's claim (and stops on its events), while members admitted by the
// admin before the policy stay valid, and admissions after it is turned off
// are valid again.
func TestAdminClaimIssuedUnderOwnerOnlyPolicyIsRejected(t *testing.T) {
	PolicyClockMargin = 0
	t.Cleanup(func() { PolicyClockMargin = 5 * 60 * 1000 })
	ctx := context.Background()
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	admin := admitted(t, owner, RoleAdmin)
	before := joinNode(t, admin.invite(t, RolePaie))
	admin.sync(t) // admitted by the admin before the policy
	before.sync(t)

	if err := owner.engine.SetOwnerOnlyAdmit(ctx, true); err != nil {
		t.Fatal(err)
	}
	relay.mu.Lock()
	relay.hidePolicies, relay.ignoreOwnerOnly = true, true
	relay.mu.Unlock()
	intruder := joinNode(t, admin.invite(t, RolePaie))
	admin.sync(t) // never saw the policy: admits, and the relay accepts
	relay.mu.Lock()
	status := relay.members[intruder.engine.identity.Kid()].Status
	relay.mu.Unlock()
	if status != StatusActive {
		t.Fatalf("malicious relay did not accept the admission: %s", status)
	}
	// The intruder (also kept unaware) publishes a change.
	intruder.sync(t)
	intruder.enqueue(t, change(t, KindEmployeeSave, "SITE-01", "E9", "intrus"))
	intruder.sync(t)
	relay.mu.Lock()
	relay.hidePolicies = false
	relay.mu.Unlock()

	members, err := owner.engine.Members(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, member := range members {
		switch member.Kid {
		case intruder.engine.identity.Kid():
			if member.Status != "unverified" {
				t.Fatalf("intruder claim accepted: %s", member.Status)
			}
		case before.engine.identity.Kid():
			if member.Status != StatusActive {
				t.Fatalf("member admitted before the policy lost its claim: %s", member.Status)
			}
		}
	}
	// Its events stop the sync of clients knowing the policy (not applied).
	if err := owner.engine.SyncOnce(ctx); !errors.Is(err, errUnverifiable) {
		t.Fatalf("intruder event: %v", err)
	}
	if _, values := owner.rec.snapshot(); values[KindEmployeeSave+"/E9"] != "" {
		t.Fatal("intruder change applied")
	}
	// The admin, once it sees the policy, refuses the claim too.
	if err := admin.engine.SyncOnce(ctx); !errors.Is(err, errUnverifiable) {
		t.Fatalf("admin accepted the intruder: %v", err)
	}
}

func TestAdmitWindowsFollowPolicyStatements(t *testing.T) {
	windows := []AdmitWindow{{From: 100, To: 200}, {From: 300}}
	admin := func(iat int64) Member { return Member{Issuer: "admin", IAT: iat} }
	margin := PolicyClockMargin
	PolicyClockMargin = 0
	defer func() { PolicyClockMargin = margin }()
	for iat, want := range map[int64]bool{50: false, 150: true, 250: false, 400: true} {
		if got := admittedDuringOwnerOnly(admin(iat), "owner", windows); got != want {
			t.Errorf("iat %d: %v", iat, got)
		}
	}
	if admittedDuringOwnerOnly(Member{Issuer: "owner", IAT: 150}, "owner", windows) {
		t.Error("owner-issued claim refused")
	}
	engine := &Engine{cfg: &Config{}}
	for _, statement := range []Policy{{Name: PolicyOwnerOnlyAdmit, Value: "1", TS: 10}, {Name: PolicyOwnerOnlyAdmit, Value: "1", TS: 12},
		{Name: PolicyOwnerOnlyAdmit, Value: "0", TS: 20}, {Name: PolicyOwnerOnlyAdmit, Value: "1", TS: 30}} {
		engine.recordPolicy(statement)
	}
	if got := engine.cfg.OwnerOnlyWindows; len(got) != 2 || got[0] != (AdmitWindow{10, 20}) || got[1] != (AdmitWindow{From: 30}) {
		t.Fatalf("windows %+v", got)
	}
}
