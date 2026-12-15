package main

import (
	"errors"
	"io"
	"net"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/usererr"
)

// switchProxy forwards TCP to target; Down() refuses new connections and cuts
// the open ones (PostgreSQL gone), Up() serves again on the same port.
type switchProxy struct {
	target string
	addr   string
	mu     sync.Mutex
	up     bool
	conns  []net.Conn
}

func newSwitchProxy(t *testing.T, target string) *switchProxy {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	proxy := &switchProxy{target: target, addr: listener.Addr().String(), up: true}
	t.Cleanup(func() { _ = listener.Close(); proxy.Down() })
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			proxy.mu.Lock()
			up := proxy.up
			proxy.mu.Unlock()
			if !up {
				_ = client.Close()
				continue
			}
			server, err := net.Dial("tcp", target)
			if err != nil {
				_ = client.Close()
				continue
			}
			proxy.mu.Lock()
			proxy.conns = append(proxy.conns, client, server)
			proxy.mu.Unlock()
			go func() { _, _ = io.Copy(server, client); _ = server.Close() }()
			go func() { _, _ = io.Copy(client, server); _ = client.Close() }()
		}
	}()
	return proxy
}

func (proxy *switchProxy) Down() {
	proxy.mu.Lock()
	defer proxy.mu.Unlock()
	proxy.up = false
	for _, conn := range proxy.conns {
		_ = conn.Close()
	}
	proxy.conns = nil
}

func (proxy *switchProxy) Up() {
	proxy.mu.Lock()
	proxy.up = true
	proxy.mu.Unlock()
}

// PostgreSQL going away must not log the user out nor show pgx's English text;
// only a missing account ends the session.
func TestSessionSurvivesDatabaseOutageWithFrenchError(t *testing.T) {
	t.Parallel()
	dsn, err := url.Parse(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	proxy := newSwitchProxy(t, dsn.Host)
	dsn.Host = proxy.addr
	database, err := store.Open(dsn.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	app := &App{appCore: &appCore{ctx: t.Context(), store: database}}
	state, err := app.CreateInitialAdmin(auth.CreateInput{
		Username: "admin.paie", DisplayName: "Admin Paie", Password: "phrase secrète robuste",
	})
	if err != nil || !state.Authenticated {
		t.Fatalf("CreateInitialAdmin() = %+v, %v", state, err)
	}
	id := state.User.ID

	proxy.Down()
	_, err = app.currentUser()
	if err == nil || !usererr.IsDatabaseUnavailable(err) || err.Error() != usererr.Unavailable {
		t.Fatalf("currentUser() during outage = %v", err)
	}
	if !app.sessionStillOpen() {
		t.Fatal("session cleared by a database outage")
	}
	for name, call := range map[string]func() error{
		"GetAuthState":  func() error { _, err := app.GetAuthState(); return err },
		"ListPeriods":   func() error { _, err := app.ListPeriods(); return err },
		"ListEmployees": func() error { _, err := app.ListEmployees("", "", 10); return err },
	} {
		err := call()
		if err == nil {
			t.Fatalf("%s succeeded while PostgreSQL is down", name)
		}
		// What the UI receives (ErrorFormatter at the binding boundary).
		shown := usererr.Message(err)
		if shown != usererr.Unavailable || strings.Contains(shown, "connexion requise") {
			t.Fatalf("%s shows %q (raw: %v)", name, shown, err)
		}
	}

	proxy.Up()
	state, err = app.GetAuthState()
	if err != nil || !state.Authenticated || state.User.ID != id {
		t.Fatalf("after recovery GetAuthState() = %+v, %v (session must still be open)", state, err)
	}

	// A deleted account (not found) still logs out.
	app.setSession(id + 1000)
	if _, err := app.currentUser(); err == nil || err.Error() != "connexion requise" {
		t.Fatalf("missing user: %v", err)
	}
	if app.sessionStillOpen() {
		t.Fatal("session kept for a missing account")
	}
	if !errors.Is(storeUserNotFound(app, id+1000), store.ErrUserNotFound) {
		t.Fatal("GetUser must report ErrUserNotFound")
	}
}

func storeUserNotFound(app *App, id int64) error {
	_, err := app.store.GetUser(app.ctx, id)
	return err
}
