//go:build !windows

package pgserver_test

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver"
)

func killPostmaster(t *testing.T, data string) int {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(data, "postmaster.pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(strings.SplitN(string(raw), "\n", 2)[0]))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	return pid
}

func waitHealth(t *testing.T, w *pgserver.Watchdog, what string, ok func(pgserver.Health) bool) pgserver.Health {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if h := w.Health(); ok(h) {
			return h
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s: last health %+v", what, w.Health())
	return pgserver.Health{}
}

// kill -9 of the postmaster while the app runs: the process-mode watchdog
// starts the cluster again with back-off, and reports each step in French.
func TestWatchdogRestartsAKilledClusterWithBackoff(t *testing.T) {
	bin := os.Getenv("PAIEMAROC_PG_BIN")
	if bin == "" {
		t.Skip("PAIEMAROC_PG_BIN non défini")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	ctx := context.Background()
	root := t.TempDir()
	server, err := pgserver.Ensure(ctx, pgserver.Config{Root: root, BinDir: bin, Port: port, Mode: pgserver.ModeProcess})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Stop(context.Background()) })
	var states []string
	w := server.Watch(ctx, pgserver.WatchConfig{
		Interval: 100 * time.Millisecond, MinBackoff: 300 * time.Millisecond, MaxBackoff: time.Second,
		OnChange: func(h pgserver.Health) { states = append(states, h.State) },
	})
	t.Cleanup(w.Stop)

	// 1. Killed: restarted by itself.
	killPostmaster(t, server.DataDir())
	h := waitHealth(t, w, "redémarrage après kill -9", func(h pgserver.Health) bool { return h.Restarts == 1 && h.State == pgserver.HealthOK })
	if err := server.Ping(ctx); err != nil || h.LastRestart == "" {
		t.Fatalf("cluster not back: %v %+v", err, h)
	}

	// 2. Killed while it cannot start (data dir moved away): reported down in
	// French with a next attempt, then recovered once the data is back.
	// Move the data first (the running postmaster does not mind), then kill:
	// every restart attempt fails until the data is back.
	moved := server.DataDir() + ".away"
	if err := os.Rename(server.DataDir(), moved); err != nil {
		t.Fatal(err)
	}
	killPostmaster(t, moved)
	h = waitHealth(t, w, "état arrêté", func(h pgserver.Health) bool { return h.State == pgserver.HealthDown })
	if !strings.Contains(h.Message, "nouvel essai") || h.NextAttempt == "" || !strings.Contains(h.LastError, "redémarrage de PostgreSQL impossible") {
		t.Fatalf("down health = %+v", h)
	}
	if err := os.Rename(moved, server.DataDir()); err != nil {
		t.Fatal(err)
	}
	h = waitHealth(t, w, "reprise", func(h pgserver.Health) bool { return h.Restarts == 2 && h.State == pgserver.HealthOK })
	if h.LastError != "" {
		t.Fatalf("recovered health keeps an error: %+v", h)
	}
	if err := server.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	w.Stop()
	joined := strings.Join(states, ",")
	if !strings.Contains(joined, "restarting") || !strings.Contains(joined, "down") {
		t.Fatalf("states seen: %s", joined)
	}
}
