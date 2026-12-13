package main

// --selfcheck: a hidden, headless start used by the Windows test matrix and
// CI. It runs exactly the application's database start (place, extraction,
// repairs, initdb, PostgreSQL, store and migrations), writes then reads a
// marker row, and prints one JSON line (also to --selfcheck-out=<file>: a
// -H windowsgui executable has no console). No window, no update applied, no
// update health recorded.
//
//	RadexPaieRH.exe --selfcheck [--selfcheck-out=C:\…\r.json] [--selfcheck-marker=label] [--selfcheck-expect=label] [--selfcheck-timeout=300]

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/telemetry"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/usererr"
)

// selfcheckMode disables update health bookkeeping (a test start must never
// confirm or count against an update).
var selfcheckMode bool

// SelfcheckResult is the JSON line printed by --selfcheck.
type SelfcheckResult struct {
	OK          bool     `json:"ok"`
	Version     string   `json:"version"`
	Seconds     float64  `json:"seconds"`
	Phase       string   `json:"phase"`
	Error       string   `json:"error,omitempty"`
	Code        string   `json:"code,omitempty"`
	Port        int      `json:"port,omitempty"`
	DataDir     string   `json:"dataDir,omitempty"`
	Supervisor  string   `json:"supervisor,omitempty"`
	Markers     int64    `json:"markers"`
	ExpectFound *bool    `json:"expectFound,omitempty"`
	Recoveries  []string `json:"recoveries,omitempty"`
}

type selfcheckArgs struct {
	out, marker, expect string
	timeout             time.Duration
}

// parseSelfcheck reports whether args ask for a self-check.
func parseSelfcheck(args []string) (selfcheckArgs, bool) {
	parsed := selfcheckArgs{timeout: 6 * time.Minute, marker: "selfcheck"}
	found := false
	for _, arg := range args {
		name, value, _ := strings.Cut(arg, "=")
		switch name {
		case "--selfcheck":
			found = true
		case "--selfcheck-out":
			parsed.out = value
		case "--selfcheck-marker":
			parsed.marker = value
		case "--selfcheck-expect":
			parsed.expect = value
		case "--selfcheck-timeout":
			if seconds, err := strconv.Atoi(value); err == nil && seconds > 0 {
				parsed.timeout = time.Duration(seconds) * time.Second
			}
		}
	}
	return parsed, found
}

// runSelfcheck returns the process exit code (0 = database ready and the
// expected marker, if any, found).
func runSelfcheck(args selfcheckArgs) int {
	selfcheckMode = true
	automaticAttempts = 1
	began := time.Now()
	result := SelfcheckResult{Version: version}
	ctx, cancel := context.WithTimeout(context.Background(), args.timeout)
	defer cancel()
	app := NewApp()
	app.ctx = ctx
	finish := func() int {
		result.Seconds = time.Since(began).Seconds()
		status := startup.get()
		result.Phase = status.Phase
		startup.mu.Lock()
		result.Recoveries = append([]string(nil), startup.journal...)
		startup.mu.Unlock()
		raw, _ := json.Marshal(result)
		fmt.Println(string(raw))
		if args.out != "" {
			_ = os.WriteFile(args.out, append(raw, '\n'), 0o600)
		}
		if app.pgWatchdog != nil {
			app.pgWatchdog.Stop()
		}
		if app.store != nil {
			_ = app.store.Close()
		}
		if result.OK {
			return 0
		}
		return 1
	}
	fail := func(err error) int {
		result.Error, result.Code = usererr.Message(err), telemetry.CodeOf(err)
		return finish()
	}
	resolved, override, err := resolveDataDir(false)
	if err != nil {
		return fail(err)
	}
	if err := os.MkdirAll(resolved.Dir, 0o700); err != nil {
		return fail(err)
	}
	app.dbAppDir, app.dbOverride = resolved.Dir, override
	startup.appDir = resolved.Dir
	app.runDatabaseStart()
	if err := app.ready(); err != nil {
		return fail(err)
	}
	server := app.pgServer
	result.Port, result.DataDir, result.Supervisor = server.Port(), server.DataDir(), server.Supervisor
	markers, found, err := selfcheckMarker(ctx, server.DSN(pgserver.Database), args.marker, args.expect)
	if err != nil {
		return fail(fmt.Errorf("écriture/lecture de contrôle: %w", err))
	}
	result.Markers = markers
	if args.expect != "" {
		result.ExpectFound = &found
	}
	result.OK = args.expect == "" || found
	return finish()
}

// selfcheckMarker appends label to a dedicated table and reports the row
// count and whether expect was written by an earlier run (data kept).
func selfcheckMarker(ctx context.Context, dsn, label, expect string) (int64, bool, error) {
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return 0, false, err
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS radexpaierh_selfcheck (
		id bigserial PRIMARY KEY, label text NOT NULL, at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return 0, false, err
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "INSERT INTO radexpaierh_selfcheck (label) VALUES ($1)", label); err != nil {
		return 0, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, false, err
	}
	var count int64
	var found bool
	err = conn.QueryRow(ctx, "SELECT count(*), coalesce(bool_or(label = $1), false) FROM radexpaierh_selfcheck", expect).Scan(&count, &found)
	return count, found, err
}
