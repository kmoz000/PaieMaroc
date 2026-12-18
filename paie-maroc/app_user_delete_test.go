package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// A non-administrator cannot remove an account, even through the binding.
func TestDeleteUserBindingRequiresAdmin(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.site", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	manager, err := app.CreateUser(auth.CreateInput{Username: "paie.one", DisplayName: "Paie", Password: "phrase secrète robuste", Role: auth.RoleManager})
	if err != nil {
		t.Fatal(err)
	}
	other, err := app.CreateUser(auth.CreateInput{Username: "paie.two", DisplayName: "Paie 2", Password: "phrase secrète robuste", Role: auth.RoleManager})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.Login("paie.one", "phrase secrète robuste"); err != nil {
		t.Fatal(err)
	}
	if err := app.DeleteUser(other.ID); !errors.Is(err, store.ErrAdminRequired) {
		t.Fatalf("manager delete = %v", err)
	}
	if err := app.DeleteUser(manager.ID); err == nil {
		t.Fatal("manager removed themselves")
	}
	users, _ := app.store.LocalUserDirectory(context.Background())
	if len(users) != 3 {
		t.Fatalf("users = %d", len(users))
	}
}

// The removal reaches the group like an enable/disable: the republished
// account directory no longer lists the account.
func TestDeleteUserIsPublishedToTheGroup(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.site", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	room := "0123456789abcdef0123456789abcdef"
	cfg := &relaysync.Config{
		Version: 1, RelayURL: "http://127.0.0.1:9", Room: room, Seeds: relaysync.NewIdentity().Seeds(),
		Enabled: true, Status: relaysync.StatusActive, Role: relaysync.RoleAdmin, Sites: "SITE-02",
	}
	if err := relaysync.SaveConfig(relaysync.ConfigPath(dir), cfg); err != nil {
		t.Fatal(err)
	}
	app.relay = &relayRuntime{dataDir: dir, ctx: context.Background()}
	engine, err := relaysync.NewEngine(app.relayOptions())
	if err != nil {
		t.Fatal(err)
	}
	app.relay.engine = engine
	manager, err := app.CreateUser(auth.CreateInput{Username: "paie.rachid", DisplayName: "Rachid", Password: "phrase secrète robuste", Role: auth.RoleManager})
	if err != nil {
		t.Fatal(err)
	}
	app.relayPublishUserDirectory()
	if !lastDirectoryHas(t, app, room, "paie.rachid") {
		t.Fatal("account missing from the first publication")
	}
	if err := app.DeleteUser(manager.ID); err != nil {
		t.Fatal(err)
	}
	app.relayPublishUserDirectory() // production publishes in a goroutine
	if lastDirectoryHas(t, app, room, "paie.rachid") {
		t.Fatal("removed account still published")
	}
}

func lastDirectoryHas(t *testing.T, app *App, room, username string) bool {
	t.Helper()
	items, err := app.store.RelayOutbox(context.Background(), room, 500)
	if err != nil {
		t.Fatal(err)
	}
	var last *relaysync.UserDirectory
	for _, item := range items {
		var change relaysync.Change
		if err := json.Unmarshal(item.Change, &change); err != nil || change.Kind != relaysync.KindUserDirectory {
			continue
		}
		var data relaysync.UserDirectory
		if err := json.Unmarshal(change.Data, &data); err != nil {
			t.Fatal(err)
		}
		last = &data
	}
	if last == nil {
		t.Fatal("no directory published")
	}
	for _, user := range last.Users {
		if user.Username == username {
			return true
		}
	}
	return false
}

// « Comptes des autres sites » lists other sites only: never this
// installation's clones nor members covering the same sites.
func TestSameSiteSet(t *testing.T) {
	t.Parallel()
	cases := []struct {
		sites, own string
		want       bool
	}{
		{"*", "*", true},
		{"", "*", true},
		{"site-03, SITE-02", "SITE-02,SITE-03", true},
		{"SITE-02", "*", false}, // a branch, or a clone of a branch
	}
	for _, c := range cases {
		if got := sameSiteSet(c.sites, c.own); got != c.want {
			t.Errorf("sameSiteSet(%q, %q) = %v", c.sites, c.own, got)
		}
	}
}
