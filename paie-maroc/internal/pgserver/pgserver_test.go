package pgserver_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Main(m)) }

func TestDatabaseIsUsable(t *testing.T) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var version string
	if err := conn.QueryRow(ctx, "SHOW server_version").Scan(&version); err != nil || !strings.HasPrefix(version, "17.") {
		t.Fatalf("server_version = %q, %v", version, err)
	}
	var listen string
	if err := conn.QueryRow(ctx, "SHOW listen_addresses").Scan(&listen); err != nil || listen != "localhost" {
		t.Fatalf("listen_addresses = %q, %v (must stay on localhost)", listen, err)
	}
}

func TestEnsureReusesRunningClusterAndCredentials(t *testing.T) {
	bin := os.Getenv("PAIEMAROC_PG_BIN")
	if bin == "" {
		t.Skip("PAIEMAROC_PG_BIN non défini")
	}
	ctx := context.Background()
	root := t.TempDir()
	cfg := pgserver.Config{Root: root, BinDir: bin, Port: 54391, Mode: pgserver.ModeProcess}
	first, err := pgserver.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Stop(context.Background()) })
	second, err := pgserver.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if first.DSN("x") != second.DSN("x") || second.Supervisor != "déjà démarré" {
		t.Fatalf("second Ensure did not reuse the cluster: %q", second.Supervisor)
	}
	info, err := os.Stat(filepath.Join(root, "pg-credentials.json"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("credentials mode = %v, want 0600", info.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(root, ".pwfile")); !os.IsNotExist(err) {
		t.Fatal("initdb password file left on disk")
	}
	conn, err := pgx.Connect(ctx, second.DSN(pgserver.Database))
	if err != nil {
		t.Fatalf("payroll database missing: %v", err)
	}
	conn.Close(ctx)
}

func TestArchiveName(t *testing.T) {
	for _, tc := range []struct{ goos, goarch, want string }{
		{"windows", "amd64", "postgres-windows-x86_64.txz"},
		{"darwin", "arm64", "postgres-darwin.txz"},
		{"darwin", "amd64", "postgres-darwin.txz"},
		{"linux", "amd64", "postgres-linux-x86_64.txz"},
	} {
		if got := pgserver.ArchiveName(tc.goos, tc.goarch); got != tc.want {
			t.Errorf("ArchiveName(%s,%s) = %s", tc.goos, tc.goarch, got)
		}
	}
}
