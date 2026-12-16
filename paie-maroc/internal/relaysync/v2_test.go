package relaysync

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// Protocol v2 (PROTOCOL.md "Protocol v2"): installation kinds, per-site
// keys, regrant, limits and the owner key backup, through the fake relay.

func newOwnerV2(t *testing.T, relay *fakeRelay) *node {
	options, state, rec, dir := nodeOptions(t)
	engine, err := CreateGroup(context.Background(), options, relay.server.URL, "Société", "Siège")
	if err != nil {
		t.Fatal(err)
	}
	return &node{engine, state, rec, dir}
}

func (n *node) inviteKind(t *testing.T, kind, role string, sites ...string) string {
	t.Helper()
	token, _, err := n.engine.IssueToken(context.Background(), kind, role, sites, 0, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func admittedKind(t *testing.T, owner *node, kind, role string, sites ...string) *node {
	t.Helper()
	member := joinNode(t, owner.inviteKind(t, kind, role, sites...))
	if err := member.engine.SyncOnce(context.Background()); !errors.Is(err, errPending) {
		t.Fatalf("expected pending, got %v", err)
	}
	owner.sync(t) // admits
	member.sync(t)
	return member
}

func (n *node) config(t *testing.T) *Config {
	t.Helper()
	cfg, err := LoadConfig(ConfigPath(n.dir))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func (n *node) value(key string) string {
	_, values := n.rec.snapshot()
	return values[key]
}

// A branch site receives the common data and its own site only, including
// the history written before it joined, and holds no key of another site.
func TestV2BranchReadsOnlyItsSites(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwnerV2(t, relay)
	owner.enqueue(t, change(t, KindSettingsSave, "*", "company", "Valori SARL"),
		change(t, KindEmployeeSave, "SITE-01", "E1", "Amina"), change(t, KindEmployeeSave, "SITE-02", "E2", "Badr"))
	owner.sync(t)
	if relay.head.Seq != 3 || relay.events[1].Domain != "SITE-01" || relay.events[2].Domain != "SITE-02" || relay.events[0].Domain != "*" {
		t.Fatalf("events not split by domain: %+v", relay.events)
	}
	if !strings.HasPrefix(owner.inviteKind(t, InstallBranch, RoleAdmin, "SITE-02"), "paie2.") {
		t.Fatal("v2 token prefix")
	}
	branch := admittedKind(t, owner, InstallBranch, RoleAdmin, "SITE-02")
	if branch.value(KindSettingsSave+"/company") != "Valori SARL" || branch.value(KindEmployeeSave+"/E2") != "Badr" {
		t.Fatalf("branch missed its data: %v", branch.rec.values)
	}
	if count, _ := branch.rec.snapshot(); count != 2 || branch.value(KindEmployeeSave+"/E1") != "" {
		t.Fatalf("branch received another site's data (%d changes)", count)
	}
	status := branch.engine.Status(context.Background())
	if status.Skipped != 0 || status.LastError != "" || status.LastSeq != 3 || status.Kind != InstallBranch || status.Protocol != ProtocolV2 {
		t.Fatalf("branch status %+v", status)
	}
	cfg := branch.config(t)
	for name := range cfg.Keys {
		if strings.HasSuffix(name, "/SITE-01") {
			t.Fatalf("branch holds a SITE-01 key (%s)", name)
		}
	}
	for name := range cfg.Keys {
		raw, _ := UnB64(cfg.Keys[name])
		if _, err := OpenEventV2(cfg.Room, relay.events[1], raw); err == nil {
			t.Fatalf("branch key %s opens the SITE-01 event", name)
		}
	}
	// The branch cannot write outside its claim, nor invite a branch.
	if err := branch.engine.Enqueue(context.Background(), change(t, KindEmployeeSave, "SITE-01", "E1", "x")); err == nil {
		t.Fatal("branch queued a SITE-01 change")
	}
	if _, _, err := branch.engine.IssueToken(context.Background(), InstallBranch, RolePaie, []string{"SITE-02"}, 0, time.Hour); err == nil {
		t.Fatal("branch invited a branch")
	}
	if _, _, err := owner.engine.IssueToken(context.Background(), InstallBranch, RoleAdmin, []string{"SITE-01"}, 0, time.Hour); err == nil {
		t.Fatal("branch token for SITE-01")
	}

	// Main receives the branch's changes live.
	branch.enqueue(t, change(t, KindEmployeeSave, "SITE-02", "E3", "Chama"))
	branch.sync(t)
	owner.sync(t)
	if owner.value(KindEmployeeSave+"/E3") != "Chama" {
		t.Fatalf("main did not receive the branch's change: %v", owner.rec.values)
	}

	// Revoking a member rotates every domain; the branch keeps reading its
	// site across epochs and still never gets SITE-01.
	clone := admittedKind(t, owner, InstallClone, RoleAdmin)
	if err := owner.engine.Revoke(context.Background(), clone.engine.Status(context.Background()).Kid); err != nil {
		t.Fatal(err)
	}
	if relay.epoch != 2 {
		t.Fatalf("epoch %d after revoke", relay.epoch)
	}
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-02", "E4", "Driss"), change(t, KindEmployeeSave, "SITE-01", "E5", "Fatima"))
	owner.sync(t)
	branch.sync(t)
	if branch.value(KindEmployeeSave+"/E4") != "Driss" || branch.value(KindEmployeeSave+"/E5") != "" {
		t.Fatalf("branch after rekey: %v", branch.rec.values)
	}
	branch.enqueue(t, change(t, KindEmployeeSave, "SITE-02", "E6", "Ghita"))
	branch.sync(t)
	owner.sync(t)
	if owner.value(KindEmployeeSave+"/E6") != "Ghita" {
		t.Fatal("main did not receive the branch's epoch-2 change")
	}
	for name := range branch.config(t).Keys {
		if strings.HasSuffix(name, "/SITE-01") {
			t.Fatalf("branch holds a SITE-01 key after rekey (%s)", name)
		}
	}
}

// A clone of the main site gets everything, including sites whose key was
// created after it joined (by the owner or by itself), and a branch admitted
// later reads a site key created by the clone.
func TestV2CloneGetsAllData(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwnerV2(t, relay)
	owner.enqueue(t, change(t, KindSettingsSave, "*", "company", "Valori"), change(t, KindEmployeeSave, "SITE-01", "E1", "Amina"),
		change(t, KindEmployeeSave, "SITE-02", "E2", "Badr"))
	owner.sync(t)
	if err := owner.engine.Enqueue(context.Background(), change(t, KindEmployeeSave, "*", "E0", "x")); err == nil {
		t.Fatal("site data without a site queued (it would use the common key)")
	}
	clone := admittedKind(t, owner, InstallClone, RoleAdmin)
	if clone.value(KindEmployeeSave+"/E1") != "Amina" || clone.value(KindEmployeeSave+"/E2") != "Badr" || clone.value(KindSettingsSave+"/company") != "Valori" {
		t.Fatalf("clone missed data: %v", clone.rec.values)
	}
	if status := clone.engine.Status(context.Background()); status.Kind != InstallClone || status.Sites != "*" {
		t.Fatalf("clone status %+v", status)
	}
	// A site created after the clone joined: the owner wraps the new key to it.
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-03", "E7", "Hiba"))
	owner.sync(t)
	clone.sync(t)
	if clone.value(KindEmployeeSave+"/E7") != "Hiba" {
		t.Fatalf("clone missed a new site: %v (%s)", clone.rec.values, clone.engine.Status(context.Background()).LastError)
	}
	// The clone (all-sites admin) creates a site key itself.
	clone.enqueue(t, change(t, KindEmployeeSave, "SITE-04", "E8", "Imane"))
	clone.sync(t)
	owner.sync(t)
	if owner.value(KindEmployeeSave+"/E8") != "Imane" {
		t.Fatalf("owner missed the clone's new site: %v", owner.rec.values)
	}
	branch := admittedKind(t, owner, InstallBranch, RolePaie, "SITE-04")
	if branch.value(KindEmployeeSave+"/E8") != "Imane" || branch.value(KindEmployeeSave+"/E7") != "" {
		t.Fatalf("branch of SITE-04: %v", branch.rec.values)
	}
}

// Regrant: the owner gives a branch one more site; the branch then reads
// that site's history. Only additions, never SITE-01.
func TestV2RegrantAddsSiteHistory(t *testing.T) {
	ctx := context.Background()
	relay := newFakeRelay(t)
	owner := newOwnerV2(t, relay)
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-03", "E5", "Hamza"), change(t, KindEmployeeSave, "SITE-02", "E2", "Badr"))
	owner.sync(t)
	branch := admittedKind(t, owner, InstallBranch, RoleAdmin, "SITE-02")
	if branch.value(KindEmployeeSave+"/E5") != "" {
		t.Fatal("branch read SITE-03 before the regrant")
	}
	kid := branch.engine.Status(ctx).Kid
	if _, err := owner.engine.Regrant(ctx, kid, []string{"SITE-02", "SITE-01"}); err == nil {
		t.Fatal("branch granted SITE-01")
	}
	if _, err := owner.engine.Regrant(ctx, kid, []string{"SITE-03"}); err == nil {
		t.Fatal("regrant removed a site")
	}
	if err := branch.engine.Enqueue(ctx, change(t, KindEmployeeSave, "SITE-03", "E9", "x")); err == nil {
		t.Fatal("branch wrote SITE-03 before the regrant")
	}
	member, err := owner.engine.Regrant(ctx, kid, []string{"SITE-02", "SITE-03"})
	if err != nil || member.Sites != "SITE-02,SITE-03" || member.Kind != InstallBranch {
		t.Fatalf("regrant = %+v, %v", member, err)
	}
	branch.sync(t)
	if branch.value(KindEmployeeSave+"/E5") != "Hamza" || branch.value(KindEmployeeSave+"/E2") != "Badr" {
		t.Fatalf("branch did not backfill SITE-03: %v (%s)", branch.rec.values, branch.engine.Status(ctx).LastError)
	}
	status := branch.engine.Status(ctx)
	if status.Sites != "SITE-02,SITE-03" || status.Backfilling || status.LastSeq != relay.head.Seq {
		t.Fatalf("branch status after regrant %+v", status)
	}
	branch.enqueue(t, change(t, KindEmployeeSave, "SITE-03", "E9", "Jalal"))
	branch.sync(t)
	owner.sync(t)
	if owner.value(KindEmployeeSave+"/E9") != "Jalal" {
		t.Fatal("main did not receive the branch's new site")
	}
	// Retrying the same regrant only re-sends the keys.
	if _, err := owner.engine.Regrant(ctx, kid, []string{"SITE-02", "SITE-03"}); err != nil {
		t.Fatal(err)
	}
}

// Limits and usage from /state are surfaced; a branch beyond the limit stays pending.
func TestV2LimitsSurfaced(t *testing.T) {
	ctx := context.Background()
	relay := newFakeRelay(t)
	relay.limits = RoomLimits{MaxClonesPerSite: 5, MaxBranchSites: 1, MaxUsersPerInstallation: 7}
	owner := newOwnerV2(t, relay)
	admittedKind(t, owner, InstallBranch, RoleAdmin, "SITE-02")
	owner.sync(t)
	status := owner.engine.Status(ctx)
	if status.Limits != relay.limits || status.Usage.BranchSites != 1 || status.Usage.Clones["*"] != 1 || status.Usage.Clones["SITE-02"] != 1 {
		t.Fatalf("limits %+v usage %+v", status.Limits, status.Usage)
	}
	second := joinNode(t, owner.inviteKind(t, InstallBranch, RoleAdmin, "SITE-03"))
	if err := second.engine.SyncOnce(ctx); !errors.Is(err, errPending) {
		t.Fatal(err)
	}
	owner.sync(t) // admission refused by the relay (limit_branches), recorded
	if err := second.engine.SyncOnce(ctx); !errors.Is(err, errPending) {
		t.Fatalf("branch beyond the limit admitted: %v", err)
	}
	if last := owner.engine.Status(ctx).LastError; !strings.Contains(last, "limit_branches") {
		t.Fatalf("limit not reported: %q", last)
	}
	// The limit is kept in the identity file (offline start).
	again, err := NewEngine(Options{ConfigPath: ConfigPath(owner.dir), State: owner.state, Applier: owner.rec})
	if err != nil || again.Status(ctx).Limits.MaxUsersPerInstallation != 7 {
		t.Fatalf("persisted limits: %v", err)
	}
}

// Key creation is never done on an error path: a failed read or write of
// wraps creates nothing, and a lost answer does not lead to a second key.
func TestV2DomainKeyCreationIsSafeOnErrors(t *testing.T) {
	ctx := context.Background()
	relay := newFakeRelay(t)
	owner := newOwnerV2(t, relay)
	clone := admittedKind(t, owner, InstallClone, RoleAdmin)

	relay.failKeys = 1 // GET /keys fails: no key is created
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-05", "E1", "Amina"))
	if err := owner.engine.SyncOnce(ctx); err == nil {
		t.Fatal("sync succeeded without reading the keys")
	}
	if relay.wrapPosts != 0 || owner.config(t).domainKey(1, "SITE-05") != nil {
		t.Fatal("key created after a failed read")
	}
	relay.failWraps = 1 // POST /wraps fails: the key is not kept
	if err := owner.engine.SyncOnce(ctx); err == nil {
		t.Fatal("sync succeeded without storing the wraps")
	}
	if owner.config(t).domainKey(1, "SITE-05") != nil {
		t.Fatal("key kept although the relay refused it")
	}
	relay.loseWraps = 1 // stored by the relay, answer lost: the retry adopts that key
	if err := owner.engine.SyncOnce(ctx); err == nil {
		t.Fatal("lost answer not reported")
	}
	owner.sync(t)
	if relay.wrapPosts != 1 {
		t.Fatalf("a second key was created (%d wrap posts)", relay.wrapPosts)
	}
	clone.sync(t)
	if clone.value(KindEmployeeSave+"/E1") != "Amina" {
		t.Fatalf("clone cannot read the site: %s", clone.engine.Status(ctx).LastError)
	}
	if string(clone.config(t).domainKey(1, "SITE-05")) != string(owner.config(t).domainKey(1, "SITE-05")) {
		t.Fatal("owner and clone hold different SITE-05 keys")
	}
}

// Owner key backup: upload, wrong passphrase refused, restore on a fresh
// installation resumes the group as its owner.
func TestV2OwnerKeyBackupRoundTrip(t *testing.T) {
	ctx := context.Background()
	relay := newFakeRelay(t)
	owner := newOwnerV2(t, relay)
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-02", "E1", "Amina"))
	owner.sync(t)
	if err := owner.engine.UploadKeyBackup(ctx, "trop court"); err == nil {
		t.Fatal("short passphrase accepted")
	}
	const passphrase = "cheval agrafe batterie correcte"
	if err := owner.engine.UploadKeyBackup(ctx, passphrase); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(relay.keyBackup), "seeds") || owner.engine.Status(ctx).LastKeyBackupAt == "" {
		t.Fatal("key backup not sealed or not recorded")
	}
	room := owner.engine.Status(ctx).Room
	options, _, rec, dir := nodeOptions(t)
	if _, err := RestoreKeyBackup(ctx, options, relay.server.URL, room, "phrase de passe erronée"); !errors.Is(err, ErrKeyBackupPassphrase) {
		t.Fatalf("wrong passphrase: %v", err)
	}
	if _, err := os.Stat(ConfigPath(dir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("identity written after a wrong passphrase")
	}
	if _, err := RestoreKeyBackup(ctx, options, relay.server.URL, strings.Repeat("0", 32), passphrase); !errors.Is(err, ErrNoKeyBackup) {
		t.Fatalf("unknown room: %v", err)
	}
	restored, err := RestoreKeyBackup(ctx, options, relay.server.URL, room, passphrase)
	if err != nil {
		t.Fatal(err)
	}
	if err := restored.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	status := restored.Status(ctx)
	if !status.IsOwner || status.Kid != owner.engine.Status(ctx).Kid || rec.values[KindEmployeeSave+"/E1"] != "Amina" {
		t.Fatalf("restored %+v %v", status, rec.values)
	}
	if _, err := RestoreKeyBackup(ctx, options, relay.server.URL, room, passphrase); err == nil {
		t.Fatal("restore over an existing identity")
	}
	if err := owner.engine.DeleteKeyBackup(ctx); err != nil || relay.keyBackup != nil {
		t.Fatalf("delete: %v", err)
	}
}

// A v1 room keeps the v1 formats: paie1 tokens, epoch keys without domain,
// events without domain.
func TestV1RoomUnaffected(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwner(t, relay)
	if token := owner.invite(t, RolePaie, "SITE-02"); !strings.HasPrefix(token, "paie1.") {
		t.Fatalf("v1 token %q", token[:6])
	}
	twin := admitted(t, owner, RolePaie, "SITE-02")
	owner.enqueue(t, change(t, KindEmployeeSave, "SITE-02", "E1", "Amina"))
	owner.sync(t)
	twin.sync(t)
	if twin.value(KindEmployeeSave+"/E1") != "Amina" {
		t.Fatal("v1 twin missed the change")
	}
	cfg := owner.config(t)
	if cfg.Protocol != 0 || cfg.Kind != "" || cfg.key(1) == nil || cfg.Keys["1"] == "" || relay.protocol != 1 {
		t.Fatalf("v1 config %+v", cfg)
	}
	for _, event := range relay.events {
		if event.Domain != "" {
			t.Fatal("v1 event with a domain")
		}
	}
	if owner.engine.Status(context.Background()).Limits.MaxUsersPerInstallation != DefaultMaxUsersPerInstallation {
		t.Fatal("default users limit")
	}
}

// Claim and token rules of V2.1.
func TestV2GrantRules(t *testing.T) {
	cases := []struct {
		issuerRole, issuerSites string
		owner                   bool
		role, sites, kind       string
		want                    bool
	}{
		{RoleOwner, "*", true, RoleAdmin, "SITE-02", InstallBranch, true},
		{RoleOwner, "*", true, RoleAdmin, "*", InstallBranch, false},
		{RoleOwner, "*", true, RoleAdmin, "SITE-01,SITE-02", InstallBranch, false},
		{RoleAdmin, "*", false, RolePaie, "SITE-02", InstallBranch, false},
		{RoleAdmin, "*", false, RolePaie, "*", InstallClone, true},
		{RoleAdmin, "SITE-02", false, RolePaie, "SITE-02", InstallClone, true},
		{RoleAdmin, "SITE-02", false, RolePaie, "SITE-03", InstallClone, false},
		{RoleOwner, "*", true, RoleAdmin, "*", InstallMain, false},
	}
	for _, c := range cases {
		if got := CanGrantKind(c.issuerRole, c.issuerSites, c.owner, c.role, c.sites, c.kind); got != c.want {
			t.Errorf("%+v: got %v", c, got)
		}
	}
	if _, err := ParseJoinToken("paie2." + B64([]byte(`{"u":"https://x","r":"0123456789abcdef0123456789abcdef"}`))); err == nil {
		t.Fatal("v2 token without kind")
	}
}

// The v2 canonical forms match the relay's (relay/test/v2.test.ts).
func TestV2CanonicalFormsMatchRelay(t *testing.T) {
	if got := CanonicalClaimV2("R", "K", "paie", "A,B", "H", "I", 7, "clone"); got != "PAIE-CLAIM-v2\nR\nK\npaie\nA,B\nH\nI\n7\nclone" {
		t.Fatalf("claim2 %q", got)
	}
	ct := []byte("C")
	if got := CanonicalEventV2("R", 3, "P", "K", 9, 2, "payroll", "SITE-02", ct); got != "PAIE-EVENT-v2\nR\n3\nP\nK\n9\n2\npayroll\nSITE-02\n"+HexSHA256(ct) {
		t.Fatalf("event2 %q", got)
	}
	if got := CanonicalWrapSigV2("R", 2, "*", "K", ct); got != "PAIE-WRAPSIG-v2\nR\n2\n*\nK\n"+HexSHA256(ct) {
		t.Fatalf("wrapsig2 %q", got)
	}
	if string(eventAADV2("R", 3, "K", 2, "payroll", "SITE-02")) != "PAIE-EVENT-AAD-v2\nR\n3\nK\n2\npayroll\nSITE-02" ||
		wrapContextV2("R", 2, "SITE-02", "K") != "PAIE-WRAP-v2\nR\n2\nSITE-02\nK" {
		t.Fatal("aad2 / ctx2")
	}
	// A site kind without a precise site has no domain: never the common key.
	if DomainOf(Change{Kind: KindEmployeeSave, Site: "*"}) != "" || DomainOf(Change{Kind: KindUserDirectory, Site: "SITE-02"}) != DomainCommon ||
		DomainOf(Change{Kind: KindPeriodSnapshots, Site: "site-03"}) != "SITE-03" {
		t.Fatal("DomainOf")
	}
}

// V2.10: the full-backup key (@all) reaches main-site installations only.
func TestV2BackupKeyIsMainSiteOnly(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwnerV2(t, relay)
	owner.sync(t)
	owner.engine.mu.Lock()
	_, err := owner.engine.ensureDomainKey(context.Background(), DomainAll)
	owner.engine.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	clone := admittedKind(t, owner, InstallClone, RoleAdmin, "*")
	branch := admittedKind(t, owner, InstallBranch, RoleAdmin, "SITE-02")
	hasAll := func(n *node) bool {
		for name := range n.config(t).Keys {
			if strings.HasSuffix(name, "/"+DomainAll) {
				return true
			}
		}
		return false
	}
	if !hasAll(owner) || !hasAll(clone) {
		t.Fatal("main-site installations miss the backup key")
	}
	if hasAll(branch) {
		t.Fatal("a branch site holds the backup key")
	}
	if !ClaimCoversDomain("*", DomainAll) || ClaimCoversDomain("SITE-02", DomainAll) {
		t.Fatal("@all coverage")
	}
	branch.engine.statusMu.Lock()
	branch.engine.status.BackupReady = true
	branch.engine.statusMu.Unlock()
	if _, _, _, err := branch.engine.backupContext(false); err == nil {
		t.Fatal("a branch site may open full backups")
	}
}
