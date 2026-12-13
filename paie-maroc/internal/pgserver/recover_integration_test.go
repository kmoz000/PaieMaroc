package pgserver_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver"
)

// Lost, corrupted or wrong credentials never cost the data: the password is
// reset (single-user mode, server stopped) and the rows are still there.
func TestCredentialRecoveryKeepsData(t *testing.T) {
	bin := os.Getenv("PAIEMAROC_PG_BIN")
	if bin == "" {
		t.Skip("PAIEMAROC_PG_BIN non défini")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	root := t.TempDir()
	var journal []string
	cfg := pgserver.Config{Root: root, BinDir: bin, Port: 54393, Mode: pgserver.ModeProcess,
		Journal: func(line string) { journal = append(journal, line) }}
	server, err := pgserver.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Stop(context.Background()) })
	exec := func(server *pgserver.Server, sql string) {
		t.Helper()
		conn, err := pgx.Connect(ctx, server.DSN(pgserver.Database))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close(ctx)
		if _, err := conn.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(server, "CREATE TABLE marker (v text); INSERT INTO marker VALUES ('kept')")
	credentials := filepath.Join(root, "pg-credentials.json")
	steps := []struct {
		name  string
		fault func()
	}{
		{"supprimés, serveur arrêté", func() { _ = server.Stop(ctx); _ = os.Remove(credentials) }},
		{"corrompus, serveur arrêté", func() { _ = server.Stop(ctx); _ = os.WriteFile(credentials, []byte(`{"pass`), 0o600) }},
		{"mauvais mot de passe, serveur en marche", func() {
			raw, _ := os.ReadFile(credentials)
			var creds pgserver.Credentials
			_ = json.Unmarshal(raw, &creds)
			creds.Password = "deadbeef"
			raw, _ = json.Marshal(creds)
			_ = os.WriteFile(credentials, raw, 0o600)
		}},
	}
	for _, step := range steps {
		step.fault()
		again, err := pgserver.Ensure(ctx, cfg)
		if err != nil {
			t.Fatalf("%s: %v (journal %v)", step.name, err, journal)
		}
		server = again
		conn, err := pgx.Connect(ctx, server.DSN(pgserver.Database))
		if err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		var value string
		err = conn.QueryRow(ctx, "SELECT v FROM marker").Scan(&value)
		conn.Close(ctx)
		if err != nil || value != "kept" {
			t.Fatalf("%s: données perdues: %q %v", step.name, value, err)
		}
	}
	if len(journal) < 3 {
		t.Fatalf("réparations non journalisées: %v", journal)
	}
}
