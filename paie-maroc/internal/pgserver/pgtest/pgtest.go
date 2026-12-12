// Package pgtest gives each test its own PostgreSQL database on a throwaway
// cluster started from the bundled binaries.
//
// Binaries come from $PAIEMAROC_PG_BIN or $RADEXPAIERH_PG_BIN (an extracted bin dir) or
// $PAIEMAROC_PG_ARCHIVE (the zonky .txz, extracted once into the user cache).
// $PAIEMAROC_TEST_PG_DSN points tests at an existing server instead.
package pgtest

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/brand"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver"
)

var (
	server  *pgserver.Server
	baseDSN string
	root    string
	counter atomic.Int64
	mu      sync.Mutex
)

// Main starts the cluster, runs the package tests and stops it.
func Main(m *testing.M) int {
	if err := start(); err != nil {
		fmt.Fprintln(os.Stderr, "pgtest:", err)
		return 1
	}
	code := m.Run()
	if server != nil {
		_ = server.Stop(context.Background())
	}
	if root != "" {
		_ = os.RemoveAll(root)
	}
	return code
}

func start() error {
	if dsn := brand.Env("TEST_PG_DSN"); dsn != "" {
		baseDSN = dsn
		return nil
	}
	bin := brand.Env("PG_BIN")
	if bin == "" {
		archive := pgserver.FindArchive()
		if archive == "" {
			return fmt.Errorf("définir PAIEMAROC_PG_BIN, PAIEMAROC_PG_ARCHIVE ou PAIEMAROC_TEST_PG_DSN")
		}
		cache, err := os.UserCacheDir()
		if err != nil {
			cache = os.TempDir()
		}
		if bin, err = pgserver.InstallBinaries(archive, filepath.Join(cache, "radexpaierh-pgtest")); err != nil {
			return err
		}
	}
	var err error
	if root, err = os.MkdirTemp("", "radexpaierh-pgtest-"); err != nil {
		return err
	}
	port, err := freePort()
	if err != nil {
		return err
	}
	server, err = pgserver.Ensure(context.Background(), pgserver.Config{Root: root, BinDir: bin, Port: port, Mode: pgserver.ModeProcess})
	if err != nil {
		return err
	}
	baseDSN = server.DSN("postgres")
	return nil
}

func freePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port, nil
}

// DSN creates an empty database for t and drops it when t ends.
func DSN(t testing.TB) string {
	t.Helper()
	if baseDSN == "" {
		t.Fatal("pgtest: appeler pgtest.Main depuis TestMain")
	}
	name := fmt.Sprintf("t%d_%d", os.Getpid(), counter.Add(1))
	ctx := context.Background()
	if err := exec(ctx, "CREATE DATABASE "+name+" TEMPLATE template0 ENCODING 'UTF8'"); err != nil {
		t.Fatalf("pgtest: CREATE DATABASE: %v", err)
	}
	t.Cleanup(func() { _ = exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
	parsed, err := url.Parse(baseDSN)
	if err != nil {
		t.Fatal(err)
	}
	parsed.Path = "/" + name
	return parsed.String()
}

func exec(ctx context.Context, statement string) error {
	mu.Lock()
	defer mu.Unlock()
	conn, err := pgx.Connect(ctx, baseDSN)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, statement)
	return err
}
