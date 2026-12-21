package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
)

// The MCP SQL tools run as restricted roles: no escape from READ ONLY, no
// superuser functions, no secret tables or columns, no writes to users.
func TestMCPSQLSandbox(t *testing.T) {
	ctx := context.Background()
	db, err := Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.db.ExecContext(ctx, `INSERT INTO sites (id, name) VALUES ('SITE-09', 'Tiznit') ON CONFLICT (id) DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	marker := filepath.Join(dir, "lu.txt")
	if err := os.WriteFile(marker, []byte("secret-fichier"), 0o600); err != nil {
		t.Fatal(err)
	}
	ran := filepath.Join(dir, "programme")

	got, err := db.MCPQuery(ctx, `SELECT name FROM sites WHERE id = $1`, []any{"SITE-09"}, 0)
	if err != nil || len(got.Rows) != 1 || got.Rows[0][0] != "Tiznit" {
		t.Fatalf("lecture simple: %+v %v", got, err)
	}
	for _, bad := range []string{
		"ROLLBACK; UPDATE sites SET name = 'x'",
		"SELECT 1; UPDATE sites SET name = 'x'",
		"SET TRANSACTION READ WRITE",
		"COMMIT",
		"COPY (SELECT 1) TO PROGRAM 'touch " + ran + "'",
		"SELECT pg_read_file('" + marker + "')",
		"SELECT password_hash FROM users",
		"SELECT * FROM users",
		"SELECT sync_token FROM sites",
		"SELECT key_hash FROM mcp_keys",
		"SELECT * FROM remembered_sessions",
		"SELECT set_config('role', current_user, true), pg_read_file('" + marker + "')",
		"WITH x AS (UPDATE sites SET name = 'x' RETURNING id) SELECT * FROM x",
		"SELECT lo_import('" + marker + "')",
	} {
		if res, err := db.MCPQuery(ctx, bad, nil, 0); err == nil {
			t.Errorf("sql_query accepté: %q -> %+v", bad, res)
		}
	}
	// Visible user columns stay readable.
	if _, err := db.MCPQuery(ctx, `SELECT id, username FROM users`, nil, 0); err != nil {
		t.Errorf("colonnes non secrètes de users: %v", err)
	}

	for _, bad := range []string{
		"UPDATE app_settings SET value_json = '{}' WHERE key = 'mcp_server'",
		"UPDATE users SET role = 'admin'",
		`UPDATE "users" SET role = 'admin'`,
		`UPDATE U&"mcp\005Fkeys" SET revoked_at = ''`,
		"DELETE FROM remembered_sessions",
		"UPDATE sites SET name = 'x'; DELETE FROM sites",
		"SELECT lo_import('" + marker + "')",
		"INSERT INTO sites (id, name) VALUES ('SITE-10', 'x') RETURNING sync_token",
	} {
		if res, err := db.MCPExecute(ctx, bad, nil); err == nil {
			t.Errorf("sql_execute accepté: %q -> %+v", bad, res)
		}
	}
	// The role itself refuses what the word list would miss.
	for _, bad := range []string{`UPDATE "users" SET role = 'admin'`, `DELETE FROM "mcp_audit"`, `INSERT INTO "paie_schema" VALUES (99)`} {
		if _, err := db.runMCPSQL(ctx, false, bad, nil, 0); err == nil {
			t.Errorf("rôle d'écriture: %q accepté", bad)
		}
	}
	// Role-enforced (not the word filter): insufficient_privilege.
	for _, c := range []struct {
		write bool
		sql   string
	}{
		{false, "SELECT password_hash FROM users"}, {false, "SELECT sync_token FROM sites"}, {false, "SELECT key_hash FROM mcp_keys"},
		{false, "SELECT * FROM remembered_sessions"}, {false, "SELECT * FROM relay_outbox"},
		{false, "SELECT pg_read_file('" + marker + "')"},
		{false, "SELECT set_config('role', '" + db.mcpSQL.config.User + "', true)"},
		{true, `UPDATE users SET role = 'admin'`}, {true, `DELETE FROM mcp_audit`}, {true, `DELETE FROM change_log`},
		{true, `UPDATE app_settings SET value_json = '{}'`}, {true, `DELETE FROM app_settings`},
		{true, `INSERT INTO app_settings (key, value_json) VALUES ('mcp_server', '{}')`},
		{true, `INSERT INTO relay_installation_codes (member_kid, code) VALUES ('k', 'c')`},
		{true, "COPY (SELECT 1) TO PROGRAM 'touch " + ran + "'"},
	} {
		_, err := db.runMCPSQL(ctx, !c.write, c.sql, nil, 0)
		if !mcpPrivilegeError(err) {
			t.Errorf("%q: attendu 42501, obtenu %v", c.sql, err)
		}
	}
	// One statement per call, enforced by the server (extended protocol).
	if _, err := db.runMCPSQL(ctx, false, "UPDATE sites SET name = name WHERE false; UPDATE sites SET name = name WHERE false", nil, 0); err == nil ||
		!strings.Contains(err.Error(), "42601") {
		t.Errorf("plusieurs instructions: %v", err)
	}
	res, err := db.MCPExecute(ctx, `UPDATE sites SET name = $1 WHERE id = $2`, []any{"Tiznit Centre", "SITE-09"})
	if err != nil || res.RowsAffected != 1 {
		t.Fatalf("écriture permise: %+v %v", res, err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("COPY TO PROGRAM a été exécuté")
	}
	var name string
	if err := db.db.QueryRowContext(ctx, `SELECT name FROM sites WHERE id = 'SITE-09'`).Scan(&name); err != nil || name != "Tiznit Centre" {
		t.Fatalf("site: %q %v", name, err)
	}
	var superuser bool
	read, _ := mcpRoleNames(db.mcpSQL.config.Database)
	if err := db.db.QueryRowContext(ctx, `SELECT rolsuper FROM pg_roles WHERE rolname = $1`, read).Scan(&superuser); err != nil || superuser {
		t.Fatalf("rôle de lecture superutilisateur: %v %v", superuser, err)
	}
	if strings.Contains(db.mcpSQL.readPW, "'") {
		t.Fatal("mot de passe de rôle avec apostrophe")
	}
}
