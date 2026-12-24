package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// openPostgres returns a database/sql handle on PostgreSQL whose connections
// accept the SQLite-style placeholders used throughout the store (`?` and
// `?NNN`) and bind Go booleans as 0/1, matching the INTEGER flag columns.
//
// Queries run with the simple protocol: arguments are sent as literals, so
// untyped placeholders (`? IS NULL`, `SELECT ?`) resolve the way SQLite's
// dynamic typing did. Explicitly prepared statements still use the extended
// protocol with server-inferred types.
func openPostgres(dsn string) (*sql.DB, error) {
	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("configuration PostgreSQL: %w", err)
	}
	config.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	if config.RuntimeParams == nil {
		config.RuntimeParams = map[string]string{}
	}
	config.RuntimeParams["timezone"] = "UTC"
	if _, ok := config.RuntimeParams["application_name"]; !ok {
		config.RuntimeParams["application_name"] = "RadexPaieRH"
	}
	return sql.OpenDB(rebindConnector{inner: stdlib.GetConnector(*config)}), nil
}

type rebindConnector struct{ inner driver.Connector }

func (c rebindConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.inner.Connect(ctx)
	if err != nil {
		return nil, err
	}
	inner, ok := conn.(*stdlib.Conn)
	if !ok {
		_ = conn.Close()
		return nil, errors.New("pilote PostgreSQL inattendu")
	}
	return &pgConn{inner: inner}, nil
}

func (c rebindConnector) Driver() driver.Driver { return c.inner.Driver() }

// pgConn forwards to the pgx connection after rewriting placeholders.
type pgConn struct{ inner *stdlib.Conn }

var (
	_ driver.ConnPrepareContext = (*pgConn)(nil)
	_ driver.ExecerContext      = (*pgConn)(nil)
	_ driver.QueryerContext     = (*pgConn)(nil)
	_ driver.ConnBeginTx        = (*pgConn)(nil)
	_ driver.Pinger             = (*pgConn)(nil)
	_ driver.NamedValueChecker  = (*pgConn)(nil)
	_ driver.SessionResetter    = (*pgConn)(nil)
)

func (c *pgConn) Prepare(query string) (driver.Stmt, error) {
	return c.inner.Prepare(rebind(query))
}

func (c *pgConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	return c.inner.PrepareContext(ctx, rebind(query))
}

func (c *pgConn) Close() error { return c.inner.Close() }

func (c *pgConn) Begin() (driver.Tx, error) {
	return c.inner.BeginTx(context.Background(), driver.TxOptions{})
}

func (c *pgConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	return c.inner.BeginTx(ctx, opts)
}

func (c *pgConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	return c.inner.ExecContext(ctx, rebind(query), args)
}

func (c *pgConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	return c.inner.QueryContext(ctx, rebind(query), args)
}

func (c *pgConn) Ping(ctx context.Context) error { return c.inner.Ping(ctx) }

func (c *pgConn) ResetSession(ctx context.Context) error { return c.inner.ResetSession(ctx) }

// CheckNamedValue stores booleans as 0/1: every flag column is an INTEGER
// constrained to (0, 1), as it was in SQLite.
func (c *pgConn) CheckNamedValue(value *driver.NamedValue) error {
	if flag, ok := value.Value.(bool); ok {
		if flag {
			value.Value = int64(1)
		} else {
			value.Value = int64(0)
		}
		return nil
	}
	return c.inner.CheckNamedValue(value)
}

// pgx exposes the underlying pgx connection (COPY, raw transactions).
func (c *pgConn) pgx() *pgx.Conn { return c.inner.Conn() }

// rebind turns SQLite placeholders into PostgreSQL ones: `?NNN` becomes `$NNN`
// and each bare `?` takes the next position. Quoted strings, quoted
// identifiers, comments and dollar-quoted bodies are left untouched.
func rebind(query string) string {
	if !strings.Contains(query, "?") {
		return query
	}
	var out strings.Builder
	out.Grow(len(query) + 16)
	next := 0
	for i := 0; i < len(query); {
		ch := query[i]
		switch {
		case ch == '\'' || ch == '"':
			end := i + 1
			for end < len(query) {
				if query[end] == ch {
					if end+1 < len(query) && query[end+1] == ch {
						end += 2
						continue
					}
					break
				}
				end++
			}
			if end < len(query) {
				end++
			}
			out.WriteString(query[i:end])
			i = end
		case ch == '-' && i+1 < len(query) && query[i+1] == '-':
			end := strings.IndexByte(query[i:], '\n')
			if end < 0 {
				end = len(query) - i
			}
			out.WriteString(query[i : i+end])
			i += end
		case ch == '/' && i+1 < len(query) && query[i+1] == '*':
			end := strings.Index(query[i+2:], "*/")
			if end < 0 {
				end = len(query) - i - 2
			} else {
				end += 2
			}
			out.WriteString(query[i : i+2+end])
			i += 2 + end
		case ch == '$':
			tag := dollarTag(query[i:])
			if tag == "" {
				out.WriteByte(ch)
				i++
				continue
			}
			end := strings.Index(query[i+len(tag):], tag)
			if end < 0 {
				end = len(query) - i - len(tag)
			} else {
				end += len(tag)
			}
			out.WriteString(query[i : i+len(tag)+end])
			i += len(tag) + end
		case ch == '?':
			j := i + 1
			for j < len(query) && query[j] >= '0' && query[j] <= '9' {
				j++
			}
			out.WriteByte('$')
			if j > i+1 {
				out.WriteString(query[i+1 : j])
			} else {
				next++
				fmt.Fprint(&out, next)
			}
			i = j
		default:
			out.WriteByte(ch)
			i++
		}
	}
	return out.String()
}

// dollarTag returns the opening `$tag$` of a dollar-quoted string, or "".
func dollarTag(s string) string {
	for j := 1; j < len(s); j++ {
		c := s[j]
		if c == '$' {
			return s[:j+1]
		}
		if !(c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || j > 1 && c >= '0' && c <= '9') {
			return ""
		}
	}
	return ""
}

// withPgx runs fn on a dedicated pgx connection from the pool.
func (store *Store) withPgx(ctx context.Context, fn func(*pgx.Conn) error) error {
	if txFrom(ctx) != nil {
		// The store has one connection, held by the transaction: waiting for
		// another would never end.
		return errors.New("opération impossible dans une transaction de synchronisation")
	}
	conn, err := store.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Raw(func(raw any) error {
		wrapped, ok := raw.(*pgConn)
		if !ok {
			return errors.New("connexion PostgreSQL inattendue")
		}
		return fn(wrapped.pgx())
	})
}
