package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

const mainKid = "0123456789abcdef0123456789abcdef"

func siteAdmin(t *testing.T, database *store.Store) auth.User {
	t.Helper()
	admin, err := database.CreateInitialAdmin(context.Background(), auth.CreateInput{
		Username: "admin.site", DisplayName: "Admin du site", Password: "correct horse battery",
	})
	if err != nil {
		t.Fatal(err)
	}
	return admin
}

func tempHash(t *testing.T) (string, string) {
	t.Helper()
	password, err := auth.GenerateTemporaryPassword()
	if err != nil {
		t.Fatal(err)
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	return password, hash
}

func userNamed(t *testing.T, database *store.Store, username string) (store.DirectoryUser, bool) {
	t.Helper()
	users, err := database.LocalUserDirectory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range users {
		if user.Username == username {
			return user, true
		}
	}
	return store.DirectoryUser{}, false
}

// The main administrator creates an account on a site with a temporary
// credential (hash only); the account must change it, the site's own admin
// cannot override it, and a replayed command is not applied twice.
func TestApplyUserCommandCreatesManagedAccount(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	local := siteAdmin(t, database)
	password, hash := tempHash(t)
	create := store.UserCommand{
		CommandID: "cmd-1", TargetKid: "site-kid", Op: store.UserOpUpsert, Username: "Paie.Casa",
		DisplayName: "Paie Casablanca", Role: auth.RoleManager, Enabled: true,
		AllowedModules: []string{"payroll"}, SiteIDs: []string{"SITE-02"}, PasswordHash: hash,
	}
	result, err := database.ApplyUserCommand(ctx, create, mainKid, "Siège")
	if err != nil || result.Status != store.UserCmdApplied {
		t.Fatalf("create = %+v, %v", result, err)
	}
	user, ok := userNamed(t, database, "paie.casa")
	if !ok || !user.ManagedByMain || !user.MustChangePassword || user.SiteIDs[0] != "SITE-02" || user.AllowedModules[0] != "payroll" {
		t.Fatalf("created = %+v (%v)", user, ok)
	}
	// The temporary password works once, and must be changed.
	logged, err := database.Authenticate(ctx, "paie.casa", password)
	if err != nil || !logged.MustChangePassword {
		t.Fatalf("login = %+v, %v", logged, err)
	}
	if err := database.ChangeOwnPassword(ctx, logged.ID, password, password); err == nil {
		t.Fatal("the temporary password was kept")
	}
	if err := database.ChangeOwnPassword(ctx, logged.ID, "wrong password!!", "nouveau mot de passe sûr"); err == nil {
		t.Fatal("password changed without the current one")
	}
	if err := database.ChangeOwnPassword(ctx, logged.ID, password, "nouveau mot de passe sûr"); err != nil {
		t.Fatal(err)
	}
	if again, err := database.Authenticate(ctx, "paie.casa", "nouveau mot de passe sûr"); err != nil || again.MustChangePassword {
		t.Fatalf("after change = %+v, %v", again, err)
	}

	// The site's local admin cannot change a managed account.
	for name, change := range map[string]func() error{
		"disable":  func() error { return database.SetUserEnabled(ctx, local.ID, logged.ID, false) },
		"pause":    func() error { return database.SetUserPaused(ctx, local.ID, logged.ID, true) },
		"password": func() error { return database.ResetUserPassword(ctx, local.ID, logged.ID, "mot de passe local!!") },
		"permissions": func() error {
			return database.SetUserPermissions(ctx, local.ID, logged.ID, []string{"*"}, []string{"*"})
		},
	} {
		if err := change(); !errors.Is(err, store.ErrManagedByMain) {
			t.Fatalf("local %s = %v, want ErrManagedByMain", name, err)
		}
	}

	// Replay: same command id, no second application.
	if result, err := database.ApplyUserCommand(ctx, create, mainKid, "Siège"); err != nil || !result.Duplicate {
		t.Fatalf("replay = %+v, %v", result, err)
	}

	// Update by the main admin, then release to the local admins.
	update := create
	update.CommandID, update.PasswordHash, update.Role, update.SiteIDs = "cmd-2", "", auth.RoleAdmin, nil
	if result, err := database.ApplyUserCommand(ctx, update, mainKid, "Siège"); err != nil || result.Status != store.UserCmdApplied {
		t.Fatalf("update = %+v, %v", result, err)
	}
	if user, _ := userNamed(t, database, "paie.casa"); user.Role != auth.RoleAdmin || user.SiteIDs[0] != "*" || user.MustChangePassword {
		t.Fatalf("updated = %+v", user)
	}
	release := store.UserCommand{CommandID: "cmd-3", TargetKid: "site-kid", Op: store.UserOpRelease, Username: "paie.casa"}
	if result, err := database.ApplyUserCommand(ctx, release, mainKid, "Siège"); err != nil || result.Status != store.UserCmdApplied {
		t.Fatalf("release = %+v, %v", result, err)
	}
	if err := database.SetUserPaused(ctx, local.ID, logged.ID, true); err != nil {
		t.Fatalf("released account still locked: %v", err)
	}

	audit, err := database.ListUserAdminAudit(ctx, 10)
	if err != nil || len(audit) != 3 {
		t.Fatalf("audit = %+v, %v", audit, err)
	}
	acks, err := database.RecentUserCommandAcks(ctx, 10)
	if err != nil || len(acks) != 3 || acks[0].CommandID != "cmd-3" {
		t.Fatalf("acks = %+v, %v", acks, err)
	}
}

// Refusals change nothing and are audited: last admin, unknown account,
// malformed hash, account with signed punch corrections.
func TestApplyUserCommandRefusals(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	local := siteAdmin(t, database)
	refused := func(cmd store.UserCommand) string {
		t.Helper()
		result, err := database.ApplyUserCommand(ctx, cmd, mainKid, "Siège")
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != store.UserCmdRefused {
			t.Fatalf("%s %s = %+v, want refused", cmd.Op, cmd.Username, result)
		}
		return result.Detail
	}
	// The only admin can be neither demoted, disabled nor deleted.
	refused(store.UserCommand{CommandID: "a", TargetKid: "k", Op: store.UserOpUpsert, Username: local.Username,
		DisplayName: "Admin", Role: auth.RoleManager, Enabled: true})
	refused(store.UserCommand{CommandID: "b", TargetKid: "k", Op: store.UserOpUpsert, Username: local.Username,
		DisplayName: "Admin", Role: auth.RoleAdmin, Enabled: false})
	refused(store.UserCommand{CommandID: "c", TargetKid: "k", Op: store.UserOpDelete, Username: local.Username})
	if user, _ := userNamed(t, database, local.Username); user.Role != auth.RoleAdmin || !user.Enabled || user.ManagedByMain {
		t.Fatalf("refused command changed the admin: %+v", user)
	}
	// Plaintext or foreign hash formats are never stored.
	refused(store.UserCommand{CommandID: "d", TargetKid: "k", Op: store.UserOpReset, Username: local.Username, PasswordHash: "secret-en-clair"})
	refused(store.UserCommand{CommandID: "e", TargetKid: "k", Op: store.UserOpReset, Username: "inconnu"})
	refused(store.UserCommand{CommandID: "f", TargetKid: "k", Op: store.UserOpUpsert, Username: "nouveau",
		DisplayName: "Nouveau", Role: auth.RoleManager, Enabled: true}) // no temporary password
	if _, ok := userNamed(t, database, "nouveau"); ok {
		t.Fatal("account created without a credential")
	}
	// The local admin still logs in with the old password.
	if _, err := database.Authenticate(ctx, local.Username, "correct horse battery"); err != nil {
		t.Fatalf("login after refusals: %v", err)
	}
	audit, err := database.ListUserAdminAudit(ctx, 20)
	if err != nil || len(audit) != 6 {
		t.Fatalf("audit = %d, %v", len(audit), err)
	}
	for _, entry := range audit {
		if entry.Status != store.UserCmdRefused || entry.Detail == "" {
			t.Fatalf("audit entry = %+v", entry)
		}
	}
}

// Two deliveries of the same command at once (two sync loops after a
// reconnect): exactly one applies it.
func TestApplyUserCommandIsSingleFlight(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	siteAdmin(t, database)
	_, hash := tempHash(t)
	cmd := store.UserCommand{CommandID: "same", TargetKid: "k", Op: store.UserOpUpsert, Username: "pointage",
		DisplayName: "Pointage", Role: auth.RoleManager, Enabled: true, PasswordHash: hash}
	var wg sync.WaitGroup
	results := make([]store.UserCommandResult, 6)
	errs := make([]error, 6)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = database.ApplyUserCommand(ctx, cmd, mainKid, "Siège")
		}(i)
	}
	wg.Wait()
	applied := 0
	for i := range results {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if results[i].Status == store.UserCmdApplied {
			applied++
		} else if !results[i].Duplicate {
			t.Fatalf("result = %+v", results[i])
		}
	}
	if applied != 1 {
		t.Fatalf("applied %d times", applied)
	}
}

// A database failure (cancelled context here) records nothing and changes
// nothing: the command can be delivered again.
func TestApplyUserCommandTransientErrorChangesNothing(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	siteAdmin(t, database)
	_, hash := tempHash(t)
	cmd := store.UserCommand{CommandID: "retry", TargetKid: "k", Op: store.UserOpUpsert, Username: "retry.user",
		DisplayName: "Retry", Role: auth.RoleManager, Enabled: true, PasswordHash: hash}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := database.ApplyUserCommand(cancelled, cmd, mainKid, "Siège"); err == nil {
		t.Fatal("no error on a cancelled context")
	}
	if _, ok := userNamed(t, database, "retry.user"); ok {
		t.Fatal("partial application")
	}
	if result, err := database.ApplyUserCommand(context.Background(), cmd, mainKid, "Siège"); err != nil || result.Status != store.UserCmdApplied {
		t.Fatalf("retry = %+v, %v", result, err)
	}
}

// The main instance keeps each site's directory (newest publication wins)
// and settles its issued commands from the acknowledgements.
func TestRemoteUserDirectoryAndAcks(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	cmd := store.UserCommand{CommandID: "c1", TargetKid: "site-b", Op: store.UserOpReset, Username: "x"}
	if err := database.RecordUserCommandIssued(ctx, cmd, "Site B", mainKid, "Admin principal"); err != nil {
		t.Fatal(err)
	}
	users := []store.DirectoryUser{{Username: "x", DisplayName: "X", Role: auth.RoleManager, Enabled: true}}
	if err := database.SaveRemoteUserDirectory(ctx, "site-b", "Site B", "SITE-02", "2026-12-14T10:00:00Z", users,
		[]store.UserCommandAck{{CommandID: "c1", Status: store.UserCmdApplied}}); err != nil {
		t.Fatal(err)
	}
	// Another instance cannot settle site B's command.
	if err := database.SaveRemoteUserDirectory(ctx, "site-c", "Site C", "SITE-03", "2026-12-14T10:00:00Z", nil,
		[]store.UserCommandAck{{CommandID: "c1", Status: store.UserCmdRefused}}); err != nil {
		t.Fatal(err)
	}
	// A late, older publication does not replace the newer one.
	if err := database.SaveRemoteUserDirectory(ctx, "site-b", "Site B", "SITE-02", "2026-12-14T09:00:00Z", nil, nil); err != nil {
		t.Fatal(err)
	}
	dirs, err := database.ListRemoteUserDirectories(ctx)
	if err != nil || len(dirs) != 2 || len(dirs[0].Users) != 1 {
		t.Fatalf("directories = %+v, %v", dirs, err)
	}
	audit, err := database.ListUserAdminAudit(ctx, 5)
	if err != nil || len(audit) != 1 || audit[0].Status != store.UserCmdApplied {
		t.Fatalf("audit = %+v, %v", audit, err)
	}
}
