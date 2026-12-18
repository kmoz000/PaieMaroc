package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func localUser(t *testing.T, database *store.Store, actor auth.User, username, role string) auth.User {
	t.Helper()
	user, err := database.CreateUser(context.Background(), actor.ID, auth.CreateInput{
		Username: username, DisplayName: "Compte " + username, Password: "correct horse battery", Role: role,
	})
	if err != nil {
		t.Fatal(err)
	}
	return user
}

// An administrator removes a manager: the row is gone, the audit keeps who,
// whom and when.
func TestDeleteUserRemovesAndAudits(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	admin := siteAdmin(t, database)
	manager := localUser(t, database, admin, "paie.rachid", auth.RoleManager)
	if _, err := database.DeleteUser(ctx, admin.ID, manager.ID, admin.DisplayName); err != nil {
		t.Fatal(err)
	}
	if _, ok := userNamed(t, database, "paie.rachid"); ok {
		t.Fatal("account still present")
	}
	audit, err := database.ListUserAdminAudit(ctx, 5)
	if err != nil || len(audit) != 1 {
		t.Fatalf("audit = %+v, %v", audit, err)
	}
	if e := audit[0]; e.Op != store.UserOpDelete || e.Username != "paie.rachid" || e.AuthorLabel != admin.DisplayName ||
		e.Status != store.UserCmdApplied || e.CreatedAt == "" {
		t.Fatalf("audit row = %+v", e)
	}
	// A local removal is never published as an acknowledgement.
	if acks, _ := database.RecentUserCommandAcks(ctx, 10); len(acks) != 0 {
		t.Fatalf("acks = %+v", acks)
	}
	if _, err := database.DeleteUser(ctx, admin.ID, manager.ID, admin.DisplayName); !errors.Is(err, store.ErrUserAlreadyGone) {
		t.Fatalf("second delete = %v", err)
	}
}

// Refusals: oneself, a non-administrator, an account of the main instance;
// the sole administrator stays.
func TestDeleteUserRefusals(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	admin := siteAdmin(t, database)
	manager := localUser(t, database, admin, "paie.salma", auth.RoleManager)
	other := localUser(t, database, admin, "paie.badr", auth.RoleManager)
	if _, err := database.DeleteUser(ctx, admin.ID, admin.ID, "Admin"); !errors.Is(err, store.ErrSelfDelete) {
		t.Fatalf("self = %v", err)
	}
	if _, ok := userNamed(t, database, "admin.site"); !ok {
		t.Fatal("last administrator removed")
	}
	if _, err := database.DeleteUser(ctx, manager.ID, other.ID, "Salma"); !errors.Is(err, store.ErrAdminRequired) {
		t.Fatalf("non-admin = %v", err)
	}
	_, hash := tempHash(t)
	if _, err := database.ApplyUserCommand(ctx, store.UserCommand{CommandID: "m1", TargetKid: "k", Op: store.UserOpUpsert,
		Username: "gere.main", DisplayName: "Géré", Role: auth.RoleManager, Enabled: true, PasswordHash: hash}, mainKid, "Siège"); err != nil {
		t.Fatal(err)
	}
	users, _ := database.ListUsers(ctx, admin.ID)
	for _, user := range users {
		if user.Username == "gere.main" {
			if _, err := database.DeleteUser(ctx, admin.ID, user.ID, "Admin"); !errors.Is(err, store.ErrManagedByMain) {
				t.Fatalf("managed = %v", err)
			}
		}
	}
	for _, name := range []string{"paie.salma", "paie.badr", "gere.main"} {
		if _, ok := userNamed(t, database, name); !ok {
			t.Fatalf("%s removed by a refused call", name)
		}
	}
}

// Two administrators removing each other at once: the locks serialise them,
// one wins and the other is refused (it is no longer an administrator), so
// an enabled administrator always remains.
func TestDeleteUserAdminsRemovingEachOther(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	first := siteAdmin(t, database)
	second := localUser(t, database, first, "admin.deux", auth.RoleAdmin)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i, pair := range [][2]auth.User{{first, second}, {second, first}} {
		wg.Add(1)
		go func(i int, actor, target auth.User) {
			defer wg.Done()
			_, errs[i] = database.DeleteUser(ctx, actor.ID, target.ID, actor.DisplayName)
		}(i, pair[0], pair[1])
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("errors = %v", errs)
	}
	users, _ := database.LocalUserDirectory(ctx)
	if len(users) != 1 || users[0].Role != auth.RoleAdmin || !users[0].Enabled {
		t.Fatalf("remaining = %+v", users)
	}
}

// The same removal fired several times at once: exactly one succeeds, the
// others get a clear error.
func TestDeleteUserIsSingleFlight(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	admin := siteAdmin(t, database)
	manager := localUser(t, database, admin, "paie.double", auth.RoleManager)
	errs := make([]error, 6)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = database.DeleteUser(ctx, admin.ID, manager.ID, admin.DisplayName)
		}(i)
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, store.ErrUserDeleteBusy), errors.Is(err, store.ErrUserAlreadyGone):
		default:
			t.Fatalf("unexpected error %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("%d removals succeeded", ok)
	}
	if audit, _ := database.ListUserAdminAudit(ctx, 10); len(audit) != 1 {
		t.Fatalf("audit rows = %d", len(audit))
	}
}

// A database failure removes nothing and records nothing; a retry works.
func TestDeleteUserTransientErrorChangesNothing(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	admin := siteAdmin(t, database)
	manager := localUser(t, database, admin, "paie.retry", auth.RoleManager)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := database.DeleteUser(cancelled, admin.ID, manager.ID, "Admin"); err == nil {
		t.Fatal("no error on a cancelled context")
	}
	if _, ok := userNamed(t, database, "paie.retry"); !ok {
		t.Fatal("removed despite the error")
	}
	if audit, _ := database.ListUserAdminAudit(context.Background(), 5); len(audit) != 0 {
		t.Fatalf("audit written: %+v", audit)
	}
	if _, err := database.DeleteUser(context.Background(), admin.ID, manager.ID, "Admin"); err != nil {
		t.Fatalf("retry = %v", err)
	}
}
