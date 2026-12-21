package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// MCP SQL runs under its own PostgreSQL login roles, never as the app's
// superuser: a superuser session can read files (pg_read_file), run programs
// (COPY … TO PROGRAM), leave a READ ONLY transaction (COMMIT; …) or switch
// back to itself (set_config('role', …)), so no keyword filter can contain
// it. Each MCP statement opens a short connection as
//
//   - rxmcp_r_<db>: SELECT on the app tables, minus the secret tables and
//     columns (password and key hashes, sync tokens, remembered sessions);
//   - rxmcp_w_<db>: the same reads plus INSERT / UPDATE / DELETE, minus the
//     tables an MCP key must never write (users, sessions, MCP keys and
//     journal, schema version, user admin journal).
//
// Neither role is a superuser nor a member of any role, so set_config('role')
// cannot escape. The statement goes through the extended protocol (one Parse:
// PostgreSQL refuses several commands), in a transaction with a 30 s timeout.
// The roles' passwords are random per process and never stored.

// Tables no MCP SQL role may read.
// The relay outbox and close staging hold whole synchronised rows (user
// orders included), so they are hidden too.
var mcpSecretTables = []string{"mcp_keys", "remembered_sessions", "login_throttle", "relay_outbox", "relay_close_staging"}

// Columns no MCP SQL role may read (table -> columns).
var mcpSecretColumns = map[string][]string{
	"users": {"password_hash"},
	"sites": {"sync_token"},
}

// Tables the write role may read but never write: accounts, application
// settings (MCP server switch, HTTPS, sync and security settings), journals,
// schema, and the sync bookkeeping (an outbox row would be sent to the
// other sites as an order).
var mcpReadOnlyTables = []string{"users", "app_settings", "mcp_audit", "paie_schema", "user_admin_audit", "change_log", "sync_conflicts",
	"relay_cursor", "relay_installation_codes", "relay_user_directory", "paie_sage_defaults"}

type mcpSQLAccess struct {
	mu          sync.Mutex
	ready       bool
	lastRegrant time.Time
	readPW      string
	writePW     string
	readRole    string
	write       string
	config      *pgx.ConnConfig
}

func mcpRoleNames(database string) (read, write string) {
	sum := sha256.Sum256([]byte(database))
	suffix := hex.EncodeToString(sum[:6])
	return "rxmcp_r_" + suffix, "rxmcp_w_" + suffix
}

func randomRolePassword() (string, error) {
	var raw [24]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

// ensureMCPSQLRoles creates (once per Store) the two roles and refreshes
// their grants and passwords. force redoes it (tables recreated by a restore).
func (store *Store) ensureMCPSQLRoles(ctx context.Context, force bool) (*mcpSQLAccess, error) {
	access := &store.mcpSQL
	access.mu.Lock()
	defer access.mu.Unlock()
	if access.ready && (!force || time.Since(access.lastRegrant) < time.Minute) {
		// A regrant (tables recreated by a restore) runs at most once a
		// minute: a key probing a hidden table must not rewrite grants per call.
		return access, nil
	}
	// Passwords are made once per Store: a regrant keeps them, so a
	// connection opening meanwhile is not refused.
	readPW, writePW := access.readPW, access.writePW
	if !access.ready {
		var err error
		if readPW, err = randomRolePassword(); err != nil {
			return nil, err
		}
		if writePW, err = randomRolePassword(); err != nil {
			return nil, err
		}
	}
	err := store.withPgx(ctx, func(conn *pgx.Conn) error {
		access.config = conn.Config().Copy()
		database := access.config.Database
		if database == "" {
			if err := conn.QueryRow(ctx, `SELECT current_database()`, pgx.QueryExecModeSimpleProtocol).Scan(&database); err != nil {
				return err
			}
		}
		read, write := mcpRoleNames(database)
		access.readRole, access.write = read, write
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		exec := func(statement string) error {
			if _, err := tx.Exec(ctx, statement, pgx.QueryExecModeSimpleProtocol); err != nil {
				return fmt.Errorf("rôles SQL MCP: %w", err)
			}
			return nil
		}
		for role, password := range map[string]string{read: readPW, write: writePW} {
			ident := pgx.Identifier{role}.Sanitize()
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)`, pgx.QueryExecModeSimpleProtocol, role).Scan(&exists); err != nil {
				return err
			}
			// The password is a random URL-safe string: no quote can appear in it.
			options := " LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS CONNECTION LIMIT 4 PASSWORD '" + password + "'"
			if exists {
				if err := exec("ALTER ROLE " + ident + " WITH" + options); err != nil {
					return err
				}
			} else if err := exec("CREATE ROLE " + ident + " WITH" + options); err != nil {
				return err
			}
			if err := exec("ALTER ROLE " + ident + " SET statement_timeout = '30s'"); err != nil {
				return err
			}
			if err := exec("REVOKE ALL ON ALL TABLES IN SCHEMA public FROM " + ident); err != nil {
				return err
			}
			if err := exec("GRANT USAGE ON SCHEMA public TO " + ident); err != nil {
				return err
			}
			privileges := "SELECT"
			if role == write {
				privileges = "SELECT, INSERT, UPDATE, DELETE"
				if err := exec("GRANT USAGE, SELECT, UPDATE ON ALL SEQUENCES IN SCHEMA public TO " + ident); err != nil {
					return err
				}
			}
			if err := exec("GRANT " + privileges + " ON ALL TABLES IN SCHEMA public TO " + ident); err != nil {
				return err
			}
			present := func(table string) (bool, error) {
				var found bool
				err := tx.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, pgx.QueryExecModeSimpleProtocol, "public."+table).Scan(&found)
				return found, err
			}
			for _, table := range mcpSecretTables {
				if ok, err := present(table); err != nil {
					return err
				} else if ok {
					if err := exec("REVOKE ALL ON " + pgx.Identifier{table}.Sanitize() + " FROM " + ident); err != nil {
						return err
					}
				}
			}
			if role == write {
				for _, table := range mcpReadOnlyTables {
					if ok, err := present(table); err != nil {
						return err
					} else if ok {
						if err := exec("REVOKE INSERT, UPDATE, DELETE ON " + pgx.Identifier{table}.Sanitize() + " FROM " + ident); err != nil {
							return err
						}
					}
				}
			}
			for table, hidden := range mcpSecretColumns {
				if ok, err := present(table); err != nil || !ok {
					if err != nil {
						return err
					}
					continue
				}
				rows, err := tx.Query(ctx, `SELECT column_name FROM information_schema.columns
					WHERE table_schema = 'public' AND table_name = $1 ORDER BY ordinal_position`, pgx.QueryExecModeSimpleProtocol, table)
				if err != nil {
					return err
				}
				visible := []string{}
				for rows.Next() {
					var column string
					if err := rows.Scan(&column); err != nil {
						rows.Close()
						return err
					}
					secret := false
					for _, h := range hidden {
						secret = secret || h == column
					}
					if !secret {
						visible = append(visible, pgx.Identifier{column}.Sanitize())
					}
				}
				rows.Close()
				if err := rows.Err(); err != nil {
					return err
				}
				quoted := pgx.Identifier{table}.Sanitize()
				if err := exec("REVOKE SELECT ON " + quoted + " FROM " + ident); err != nil {
					return err
				}
				if len(visible) > 0 {
					if err := exec("GRANT SELECT (" + strings.Join(visible, ", ") + ") ON " + quoted + " TO " + ident); err != nil {
						return err
					}
				}
			}
		}
		return tx.Commit(ctx)
	})
	if err != nil {
		return nil, err
	}
	access.readPW, access.writePW, access.ready = readPW, writePW, true
	if force {
		access.lastRegrant = time.Now()
	}
	return access, nil
}

// connect opens a short connection as the read or write role.
func (access *mcpSQLAccess) connect(ctx context.Context, write bool) (*pgx.Conn, error) {
	access.mu.Lock()
	config := access.config.Copy()
	config.User, config.Password = access.readRole, access.readPW
	if write {
		config.User, config.Password = access.write, access.writePW
	}
	access.mu.Unlock()
	// Extended protocol: one statement per Parse, arguments bound by the server.
	config.DefaultQueryExecMode = pgx.QueryExecModeExec
	config.StatementCacheCapacity = 0
	config.DescriptionCacheCapacity = 0
	if config.RuntimeParams == nil {
		config.RuntimeParams = map[string]string{}
	}
	config.RuntimeParams["application_name"] = "RadexPaieRH-MCP"
	return pgx.ConnectConfig(ctx, config)
}

// mcpPrivilegeError: the table was created after the grants (restore).
func mcpPrivilegeError(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "42501"
}
