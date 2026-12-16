package store_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// The installation refuses one more active account than the group allows
// (max_users_per_installation, PROTOCOL.md V2.2): creation, enabling and a
// user.command upsert (audited refusal). Existing accounts stay as they are.
func TestUserLimitRefusesAccountsBeyondTheLimit(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	if database.MaxUsers() != store.DefaultMaxUsers {
		t.Fatalf("default limit %d", database.MaxUsers())
	}
	admin := siteAdmin(t, database)
	database.SetUserLimit(func() int { return 3 })
	var created []auth.User
	for i := 1; i <= 2; i++ {
		user, err := database.CreateUser(ctx, admin.ID, auth.CreateInput{
			Username: fmt.Sprintf("paie.%d", i), DisplayName: "Paie", Password: "phrase secrète robuste", Role: auth.RoleManager,
		})
		if err != nil {
			t.Fatal(err)
		}
		created = append(created, user)
	}
	_, err := database.CreateUser(ctx, admin.ID, auth.CreateInput{Username: "paie.3", DisplayName: "Paie", Password: "phrase secrète robuste", Role: auth.RoleManager})
	var limit store.UserLimitError
	if !errors.As(err, &limit) || limit.Max != 3 {
		t.Fatalf("4th active account: %v", err)
	}
	// A disabled account frees a place; enabling it again beyond the limit is refused.
	if err := database.SetUserEnabled(ctx, admin.ID, created[0].ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreateUser(ctx, admin.ID, auth.CreateInput{Username: "paie.3", DisplayName: "Paie", Password: "phrase secrète robuste", Role: auth.RoleManager}); err != nil {
		t.Fatal(err)
	}
	if err := database.SetUserEnabled(ctx, admin.ID, created[0].ID, true); !errors.As(err, &limit) {
		t.Fatalf("enabling beyond the limit: %v", err)
	}
	// A command from the main site creating an enabled account is refused and audited.
	_, hash := tempHash(t)
	result, err := database.ApplyUserCommand(ctx, store.UserCommand{
		CommandID: "cmd-limit", TargetKid: "site-kid", Op: store.UserOpUpsert, Username: "paie.main",
		DisplayName: "Paie", Role: auth.RoleManager, Enabled: true, PasswordHash: hash,
	}, mainKid, "Siège")
	if err != nil || result.Status != store.UserCmdRefused {
		t.Fatalf("command beyond the limit = %+v, %v", result, err)
	}
	if _, ok := userNamed(t, database, "paie.main"); ok {
		t.Fatal("refused command created the account")
	}
	// A disabled account may still be created by the main site.
	result, err = database.ApplyUserCommand(ctx, store.UserCommand{
		CommandID: "cmd-disabled", TargetKid: "site-kid", Op: store.UserOpUpsert, Username: "paie.off",
		DisplayName: "Paie", Role: auth.RoleManager, Enabled: false, PasswordHash: hash,
	}, mainKid, "Siège")
	if err != nil || result.Status != store.UserCmdApplied {
		t.Fatalf("disabled account = %+v, %v", result, err)
	}
}
