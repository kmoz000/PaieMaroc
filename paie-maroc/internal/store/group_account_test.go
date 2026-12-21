package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Group accounts: created by the owner's user.command, published in the
// directory, released back to local; every read finishes on the store's
// single connection (a nested query used to hang LocalUserDirectory).
func TestGroupAccountsAreCreatedPublishedAndReleased(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	local := siteAdmin(t, database)
	_, hash := tempHash(t)
	create := store.UserCommand{CommandID: "cmd-g1", TargetKid: "site-kid", Op: store.UserOpUpsert, Username: "Kim.Paie",
		DisplayName: "Kim", Role: auth.RoleAdmin, Enabled: true, PasswordHash: hash}
	if result, err := database.ApplyUserCommand(ctx, create, mainKid, "Siège"); err != nil || result.Status != store.UserCmdApplied {
		t.Fatalf("create = %+v, %v", result, err)
	}
	account := store.GroupAccountKey(mainKid, "kim.paie")
	users, err := database.LocalUserDirectory(ctx)
	if err != nil {
		t.Fatalf("directory: %v (a nested query on the single connection hangs here)", err)
	}
	published := map[string]string{}
	for _, user := range users {
		published[user.Username] = user.GroupAccount
	}
	if published["kim.paie"] != account || published["admin.site"] != "" {
		t.Fatalf("published group accounts %v", published)
	}
	var kim auth.User
	all, err := database.ListUsers(ctx, local.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range all {
		if user.Username == "kim.paie" {
			kim = user
		}
	}
	if kim.ID == 0 {
		t.Fatal("kim missing")
	}
	if got, err := database.GroupAccountOfUser(ctx, kim.ID, "site-kid"); err != nil || got != account {
		t.Fatalf("group account of kim %q %v", got, err)
	}
	if got, err := database.GroupAccountOfUser(ctx, local.ID, "site-kid"); err != nil || got != "" {
		t.Fatalf("local admin is a group account: %q %v", got, err)
	}
	if ids, err := database.UsersOfGroupAccount(ctx, account, "site-kid"); err != nil || len(ids) != 1 || ids[0] != kim.ID {
		t.Fatalf("users of %s: %v %v", account, ids, err)
	}
	// An update of an existing local account does not make it a group account.
	update := store.UserCommand{CommandID: "cmd-g2", TargetKid: "site-kid", Op: store.UserOpUpsert, Username: "admin.site",
		DisplayName: "Admin du site", Role: auth.RoleAdmin, Enabled: true}
	if result, err := database.ApplyUserCommand(ctx, update, mainKid, "Siège"); err != nil || result.Status != store.UserCmdApplied {
		t.Fatalf("update = %+v, %v", result, err)
	}
	if got, _ := database.GroupAccountOfUser(ctx, local.ID, "site-kid"); got != "" {
		t.Fatalf("updated local account became %q", got)
	}
	// Released: local again.
	release := store.UserCommand{CommandID: "cmd-g3", TargetKid: "site-kid", Op: store.UserOpRelease, Username: "kim.paie"}
	if result, err := database.ApplyUserCommand(ctx, release, mainKid, "Siège"); err != nil || result.Status != store.UserCmdApplied {
		t.Fatalf("release = %+v, %v", result, err)
	}
	if got, _ := database.GroupAccountOfUser(ctx, kim.ID, "site-kid"); got != "" {
		t.Fatalf("released account still %q", got)
	}
}

// On the owner, its own account of a username is the group account once a
// poste's directory lists it; tokens are revoked only for that account and
// only up to the claim's time.
func TestOwnerGroupAccountFromDirectoryAndTokenRevocation(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	admin := siteAdmin(t, database)
	if err := database.SaveRemoteUserDirectory(ctx, "branch-kid", "Agence", "SITE-02", time.Now().UTC().Format(time.RFC3339Nano),
		[]store.DirectoryUser{{Username: "admin.site", GroupAccount: store.GroupAccountKey(mainKid, "admin.site")}}, nil); err != nil {
		t.Fatal(err)
	}
	account := store.GroupAccountKey(mainKid, "admin.site")
	if got, err := database.GroupAccountOfUser(ctx, admin.ID, mainKid); err != nil || got != account {
		t.Fatalf("owner's account %q %v", got, err)
	}
	if got, _ := database.GroupAccountOfUser(ctx, admin.ID, "another-kid"); got != "" {
		t.Fatalf("another poste's own admin became %q", got)
	}
	now := time.Now()
	if _, err := database.CreateRememberedSession(ctx, admin.ID, "dev", "Poste", now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	ids, err := database.UsersOfGroupAccount(ctx, account, mainKid)
	if err != nil || len(ids) != 1 {
		t.Fatalf("users %v %v", ids, err)
	}
	if n, err := database.RevokeRememberedSessionsOfUsersBefore(ctx, ids, now.Add(-time.Hour)); err != nil || n != 0 {
		t.Fatalf("older claim revoked %d (%v)", n, err)
	}
	if n, err := database.RevokeRememberedSessionsOfUsersBefore(ctx, ids, now); err != nil || n != 1 {
		t.Fatalf("newer claim revoked %d (%v)", n, err)
	}
}

// A token created in the same second as a claim, but after it, survives;
// one created before it, in that second, is revoked.
func TestRevokeComparesToTheMillisecond(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	admin := siteAdmin(t, database)
	second := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	if _, err := database.CreateRememberedSession(ctx, admin.ID, "dev", "Poste", second.Add(500*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if n, err := database.RevokeRememberedSessionsOfUsersBefore(ctx, []int64{admin.ID}, second.Add(300*time.Millisecond)); err != nil || n != 0 {
		t.Fatalf("claim 200 ms before the sign-in revoked %d (%v)", n, err)
	}
	if n, err := database.RevokeRememberedSessionsOfUsersBefore(ctx, []int64{admin.ID}, second.Add(600*time.Millisecond)); err != nil || n != 1 {
		t.Fatalf("claim after the sign-in revoked %d (%v)", n, err)
	}
}
