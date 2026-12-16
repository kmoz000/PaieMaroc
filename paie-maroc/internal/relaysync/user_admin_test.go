package relaysync

import (
	"context"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// The main instance's administrator creates an account on a site that is
// offline: the signed command waits in the chain, the site applies it when it
// syncs again, publishes its directory with the acknowledgement, and the main
// instance's audit line turns to « applied ». A site admin's command to the
// main instance is refused there.
func TestUserCommandsTravelThroughTheChain(t *testing.T) {
	ctx := context.Background()
	relay := newFakeRelay(t)
	mainDB, siteDB := openStore(t), openStore(t)
	for _, db := range []*store.Store{mainDB, siteDB} {
		if _, err := db.CreateInitialAdmin(ctx, auth.CreateInput{Username: "admin", DisplayName: "Admin", Password: "correct horse battery"}); err != nil {
			t.Fatal(err)
		}
	}
	engines := map[*store.Store]*Engine{}
	applied := map[*store.Store]int{}
	options := func(db *store.Store) Options {
		return Options{Protocol: 1, ConfigPath: ConfigPath(t.TempDir()), State: StoreState{db}, Applier: StoreApplier{
			Target:             db,
			Self:               func() string { return engines[db].Status(ctx).Kid },
			UserCommandApplied: func() { applied[db]++ },
		}}
	}
	main, err := CreateGroup(ctx, options(mainDB), relay.server.URL, "Société", "Siège")
	if err != nil {
		t.Fatal(err)
	}
	engines[mainDB] = main
	token, _, err := main.IssueToken(ctx, "", RoleAdmin, []string{"SITE-02"}, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	site, err := JoinGroup(ctx, options(siteDB), token, "Agence Casa")
	if err != nil {
		t.Fatal(err)
	}
	engines[siteDB] = site
	if err := main.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if err := site.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	siteKid, mainKid := site.Status(ctx).Kid, main.Status(ctx).Kid

	// The site is offline: the main admin issues the command anyway.
	password, _ := auth.GenerateTemporaryPassword()
	hash, _ := auth.HashPassword(password)
	cmd := store.UserCommand{CommandID: "c-1", TargetKid: siteKid, Op: store.UserOpUpsert, Username: "paie.casa",
		DisplayName: "Paie Casa", Role: auth.RoleManager, Enabled: true, SiteIDs: []string{"SITE-02"}, PasswordHash: hash}
	change, err := NewChange(KindUserCommand, "SITE-02", cmd)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(change.Data), password) {
		t.Fatal("plaintext password in the change")
	}
	if err := main.Enqueue(ctx, change); err != nil {
		t.Fatal(err)
	}
	if err := mainDB.RecordUserCommandIssued(ctx, cmd, "Agence Casa", mainKid, "Admin"); err != nil {
		t.Fatal(err)
	}
	if err := main.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	// The main instance ignores a command addressed to another instance.
	if applied[mainDB] != 0 {
		t.Fatal("main instance applied the site's command")
	}

	// Back online: the site applies it.
	if err := site.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if applied[siteDB] != 1 {
		t.Fatalf("site applied %d commands", applied[siteDB])
	}
	user, err := siteDB.Authenticate(ctx, "paie.casa", password)
	if err != nil || !user.MustChangePassword || !user.ManagedByMain {
		t.Fatalf("site account = %+v, %v", user, err)
	}

	// The site publishes its directory and the ack; the main instance settles its audit.
	users, _ := siteDB.LocalUserDirectory(ctx)
	acks, _ := siteDB.RecentUserCommandAcks(ctx, 20)
	publish, _ := NewChange(KindUserDirectory, "SITE-02", UserDirectory{PublishedAt: "2026-12-14T10:00:00Z", Users: users, Acks: acks})
	if err := site.Enqueue(ctx, publish); err != nil {
		t.Fatal(err)
	}
	if err := site.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if err := main.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	dirs, err := mainDB.ListRemoteUserDirectories(ctx)
	if err != nil || len(dirs) != 1 || dirs[0].MemberKid != siteKid || len(dirs[0].Users) != 2 {
		t.Fatalf("directories = %+v, %v", dirs, err)
	}
	audit, _ := mainDB.ListUserAdminAudit(ctx, 5)
	if len(audit) != 1 || audit[0].Status != store.UserCmdApplied {
		t.Fatalf("main audit = %+v", audit)
	}

	// A site admin (relay role admin) cannot administer the main instance's accounts.
	forged := store.UserCommand{CommandID: "c-2", TargetKid: mainKid, Op: store.UserOpUpsert, Username: "admin",
		DisplayName: "Admin", Role: auth.RoleManager, Enabled: true}
	attack, _ := NewChange(KindUserCommand, "SITE-02", forged)
	if err := site.Enqueue(ctx, attack); err != nil {
		t.Fatal(err)
	}
	if err := site.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if err := main.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if mainUser, err := mainDB.Authenticate(ctx, "admin", "correct horse battery"); err != nil || mainUser.Role != auth.RoleAdmin || mainUser.ManagedByMain {
		t.Fatalf("main admin changed by a site: %+v, %v", mainUser, err)
	}
	audit, _ = mainDB.ListUserAdminAudit(ctx, 5)
	if audit[0].CommandID != "c-2" || audit[0].Status != store.UserCmdRefused || !strings.Contains(audit[0].Detail, "propriétaire") {
		t.Fatalf("refusal not audited: %+v", audit[0])
	}
}
