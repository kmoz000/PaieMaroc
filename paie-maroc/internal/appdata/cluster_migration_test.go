//go:build !windows

package appdata

import (
	"context"
	"errors"
	"net"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/brand"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver"
)

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

// A real PostgreSQL cluster, still running in <config>/PaieMaroc, is stopped,
// moved with its folder and reopened from <config>/RadexPaieRH with its data.
func TestRunningLegacyClusterIsStoppedMovedAndReopened(t *testing.T) {
	bin := brand.Env("PG_BIN")
	if bin == "" {
		t.Skip("PAIEMAROC_PG_BIN non défini")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	config := t.TempDir()
	port := freePort(t)
	open := func(root string) *pgserver.Server {
		t.Helper()
		server, err := pgserver.Ensure(ctx, pgserver.Config{Root: root, BinDir: bin, Mode: pgserver.ModeProcess, Port: port})
		if err != nil {
			t.Fatal(err)
		}
		return server
	}
	legacyServer := open(filepath.Join(config, "PaieMaroc", "postgres"))
	conn, err := pgx.Connect(ctx, legacyServer.DSN(pgserver.Database))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "CREATE TABLE paie (id int PRIMARY KEY, nom text); INSERT INTO paie VALUES (1, 'bulletin octobre')"); err != nil {
		t.Fatal(err)
	}
	conn.Close(ctx) // the server keeps running, as after the old app quit

	result, err := Resolve(Options{ConfigDir: config, Version: "0.5.0", Migrate: true,
		StopCluster: func(root string) error {
			return pgserver.StopCluster(ctx, root, pgserver.StopOptions{
				Run: func(ctx context.Context, name string, args ...string) (string, error) {
					out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
					return string(out), err
				},
				Alive: func(pid int) bool {
					err := syscall.Kill(pid, 0)
					return err == nil || errors.Is(err, syscall.EPERM)
				},
				Interrupt: func(pid int) error { return syscall.Kill(pid, syscall.SIGINT) },
			})
		}})
	if err != nil || !result.Migrated || result.Legacy {
		t.Fatalf("result = %+v, %v", result, err)
	}
	server := open(filepath.Join(result.Dir, "postgres"))
	defer server.Stop(context.Background())
	conn, err = pgx.Connect(ctx, server.DSN(pgserver.Database))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var nom string
	if err := conn.QueryRow(ctx, "SELECT nom FROM paie WHERE id = 1").Scan(&nom); err != nil || nom != "bulletin octobre" {
		t.Fatalf("row after migration = %q, %v", nom, err)
	}
}
