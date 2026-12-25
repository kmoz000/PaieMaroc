// Command seeder is a test-only helper of the e2e performance, resilience and
// screenshots specs (paie-maroc/e2e). It talks to the PostgreSQL cluster of one e2e
// instance directly, with the credentials the app stored in
// <data>/postgres/pg-credentials.json, to do what the bindings cannot do
// quickly or at all:
//
//	seeder -data <dir> punches -n 100000 -month 2026-10   bulk punches (deterministic, one INSERT … generate_series)
//	seeder -data <dir> one-site -site SIEGE               moves every employee to one site (navette grid volume)
//	seeder -data <dir> hold-lock -seconds 20              holds a writer transaction (schema-lock scenario)
//	seeder -data <dir> inspect                            prints consistency facts as JSON
//	seeder -data <dir> demo -employees 40 -months a,b,…   demo company over the given months (screenshots)
//	seeder -dsn <url> year -year 2026                     one-year simulation, every month closed (store.LoadYearSimulation)
//	seeder -dsn <url> sage-kit -period 2026-12 -out <dir> Sage 100 i7 import kit of a closed month, checked by internal/sagecheck
//
// -dsn replaces -data for a PostgreSQL database reached directly (an empty test
// database: never the application's own data).
//
// It never runs against anything but the cluster of the given data dir.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/sagekit"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

type credentials struct {
	User     string `json:"user"`
	Password string `json:"password"`
	Port     int    `json:"port"`
}

func main() {
	dataDir := flag.String("data", "", "data dir of the e2e instance (holds postgres/pg-credentials.json)")
	dsnFlag := flag.String("dsn", "", "PostgreSQL URL of an empty test database (year, sage-kit)")
	flag.Parse()
	ctx := context.Background()
	args := flag.Args()
	if flag.NArg() > 0 && (args[0] == "year" || args[0] == "sage-kit") {
		address := *dsnFlag
		if address == "" && *dataDir != "" {
			// An e2e instance: its own cluster (pg-credentials.json).
			derived, err := dsn(*dataDir)
			if err != nil {
				fail(err.Error())
			}
			address = derived
		}
		if err := yearCommands(ctx, address, args); err != nil {
			fail(err.Error())
		}
		return
	}
	if *dataDir == "" || flag.NArg() == 0 {
		fail("usage: seeder -data <dir> punches|one-site|hold-lock|inspect|demo [options] | seeder -dsn <url> year|sage-kit [options]")
	}
	if args[0] == "demo" {
		// Demo data over explicit months (the LoadDemoData binding always
		// seeds 2026-08..2026-10): used by the screenshots spec.
		fs := flag.NewFlagSet("demo", flag.ExitOnError)
		employees := fs.Int("employees", 40, "number of demo employees")
		months := fs.String("months", "2026-08,2026-09,2026-10", "comma-separated months (AAAA-MM); the last one stays a draft")
		_ = fs.Parse(args[1:])
		if err := demo(ctx, *dataDir, *employees, strings.Split(*months, ",")); err != nil {
			fail(err.Error())
		}
		return
	}
	conn, err := connect(ctx, *dataDir)
	if err != nil {
		fail(err.Error())
	}
	defer conn.Close(ctx)
	switch args[0] {
	case "punches":
		fs := flag.NewFlagSet("punches", flag.ExitOnError)
		n := fs.Int("n", 100000, "number of punches")
		month := fs.String("month", "2026-10", "month (AAAA-MM) of the punches")
		_ = fs.Parse(args[1:])
		err = punches(ctx, conn, *n, *month)
	case "one-site":
		fs := flag.NewFlagSet("one-site", flag.ExitOnError)
		site := fs.String("site", "SIEGE", "site id")
		_ = fs.Parse(args[1:])
		err = oneSite(ctx, conn, *site)
	case "hold-lock":
		fs := flag.NewFlagSet("hold-lock", flag.ExitOnError)
		seconds := fs.Int("seconds", 20, "how long the writer transaction stays open")
		_ = fs.Parse(args[1:])
		err = holdLock(ctx, conn, time.Duration(*seconds)*time.Second)
	case "inspect":
		err = inspect(ctx, conn)
	default:
		fail("commande inconnue: " + args[0])
	}
	if err != nil {
		fail(err.Error())
	}
}

func fail(message string) {
	fmt.Fprintln(os.Stderr, "seeder:", message)
	os.Exit(1)
}

func dsn(dataDir string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(dataDir, "postgres", "pg-credentials.json"))
	if err != nil {
		return "", err
	}
	var creds credentials
	if err := json.Unmarshal(raw, &creds); err != nil {
		return "", err
	}
	u := url.URL{Scheme: "postgres", User: url.UserPassword(creds.User, creds.Password),
		Host: "127.0.0.1:" + strconv.Itoa(creds.Port), Path: "/paiemaroc", RawQuery: "sslmode=disable&application_name=e2e-seeder"}
	return u.String(), nil
}

func connect(ctx context.Context, dataDir string) (*pgx.Conn, error) {
	address, err := dsn(dataDir)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return pgx.Connect(ctx, address)
}

// demo seeds the demo company through the application's own store code.
func demo(ctx context.Context, dataDir string, employees int, months []string) error {
	address, err := dsn(dataDir)
	if err != nil {
		return err
	}
	db, err := store.Open(address)
	if err != nil {
		return err
	}
	defer db.Close()
	result, err := db.LoadDemoData(ctx, employees, months)
	if err != nil {
		return err
	}
	return printJSON(result)
}

// yearCommands runs the one-year simulation (year) or builds the Sage kit of a
// closed month (sage-kit) through the application's store code.
func yearCommands(ctx context.Context, address string, args []string) error {
	var db *store.Store
	reopen := func() (err error) {
		if address == "" {
			return fmt.Errorf("%s: -dsn requis", args[0])
		}
		db, err = store.Open(address)
		return err
	}
	defer func() {
		if db != nil {
			_ = db.Close()
		}
	}()
	switch args[0] {
	case "year":
		fs := flag.NewFlagSet("year", flag.ExitOnError)
		year := fs.Int("year", 2026, "simulated year")
		fs.StringVar(&address, "dsn", address, "PostgreSQL URL (also accepted after the subcommand)")
		_ = fs.Parse(args[1:])
		if err := reopen(); err != nil {
			return err
		}
		result, err := db.LoadYearSimulation(ctx, *year)
		if err != nil {
			return err
		}
		return printJSON(result)
	default:
		fs := flag.NewFlagSet("sage-kit", flag.ExitOnError)
		period := fs.String("period", "2026-12", "closed month (AAAA-MM)")
		out := fs.String("out", "", "output directory")
		fs.StringVar(&address, "dsn", address, "PostgreSQL URL (also accepted after the subcommand)")
		_ = fs.Parse(args[1:])
		if err := reopen(); err != nil {
			return err
		}
		if *out == "" {
			return fmt.Errorf("sage-kit: -out requis")
		}
		kit, err := sagekit.Build(ctx, db, *period, *out)
		if err != nil {
			return err
		}
		if _, err := sagekit.YearTotals(ctx, db, (*period)[:4], *out); err != nil {
			return err
		}
		if err := printJSON(map[string]any{"files": kit.Files, "lines": kit.Report.LineCount,
			"debit": kit.Report.Total.Debit, "credit": kit.Report.Total.Credit, "errors": kit.Report.Errors}); err != nil {
			return err
		}
		if !kit.Report.OK() {
			return fmt.Errorf("le fichier Sage ne passe pas le contrôle (%d erreurs)", len(kit.Report.Errors))
		}
		return nil
	}
}

// punches inserts n manual punches spread over the employees and the working
// days of month (entry 08:00+jitter / exit 17:00+jitter), fully deterministic.
func punches(ctx context.Context, conn *pgx.Conn, n int, month string) error {
	started := time.Now()
	tag, err := conn.Exec(ctx, `
		WITH emp AS (SELECT id, row_number() OVER (ORDER BY id) - 1 AS k, count(*) OVER () AS total FROM employees),
		g AS (SELECT s FROM generate_series(0, $1::int - 1) AS s)
		INSERT INTO attendance_punches (employee_id, occurred_at, direction, verification, source, note)
		SELECT emp.id,
			to_char(($2 || '-01')::date + ((g.s / 2 / emp.total) % 26)::int
				+ make_interval(hours => CASE WHEN g.s % 2 = 0 THEN 8 ELSE 17 END, mins => (g.s * 7) % 30),
				'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
			CASE WHEN g.s % 2 = 0 THEN 'entry' ELSE 'exit' END, 'manual', 'manual', 'e2e-perf'
		FROM g JOIN emp ON emp.k = (g.s / 2) % emp.total`, n, month)
	if err != nil {
		return err
	}
	return printJSON(map[string]any{"inserted": tag.RowsAffected(), "ms": time.Since(started).Milliseconds()})
}

func oneSite(ctx context.Context, conn *pgx.Conn, site string) error {
	tag, err := conn.Exec(ctx, `UPDATE employees SET site_id = $1 WHERE site_id <> $1`, site)
	if err != nil {
		return err
	}
	return printJSON(map[string]any{"moved": tag.RowsAffected()})
}

// holdLock opens a transaction that writes to employees and payroll_entries
// (row locks + ROW EXCLUSIVE), prints {"locked":true}, sleeps, then rolls back.
func holdLock(ctx context.Context, conn *pgx.Conn, d time.Duration) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE employees SET job_title = job_title WHERE id = (SELECT min(id) FROM employees)`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE payroll_entries SET updated_at = updated_at WHERE employee_id = (SELECT min(id) FROM employees)`); err != nil {
		return err
	}
	if err := printJSON(map[string]any{"locked": true}); err != nil {
		return err
	}
	time.Sleep(d)
	return nil
}

type periodFacts struct {
	Period    string `json:"period"`
	Status    string `json:"status"`
	Entries   int64  `json:"entries"`
	Snapshots int64  `json:"snapshots"`
}

func inspect(ctx context.Context, conn *pgx.Conn) error {
	facts := map[string]any{}
	count := func(name, query string) error {
		var n int64
		if err := conn.QueryRow(ctx, query).Scan(&n); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		facts[name] = n
		return nil
	}
	for name, query := range map[string]string{
		"employees":        `SELECT count(*) FROM employees`,
		"punches":          `SELECT count(*) FROM attendance_punches`,
		"navette":          `SELECT count(*) FROM navette_entries`,
		"outbox":           `SELECT count(*) FROM relay_outbox`,
		"relayCursorSeq":   `SELECT coalesce(max(seq), 0) FROM relay_cursor`,
		"orphanEntries":    `SELECT count(*) FROM payroll_entries pe LEFT JOIN employees e ON e.id = pe.employee_id WHERE e.id IS NULL`,
		"incompleteEmploy": `SELECT count(*) FROM employees WHERE first_name = '' OR last_name = '' OR gross_centimes < 0`,
		"backends":         `SELECT count(*) FROM pg_stat_activity WHERE datname = 'paiemaroc'`,
	} {
		if err := count(name, query); err != nil {
			return err
		}
	}
	rows, err := conn.Query(ctx, `SELECT p.period, p.status, count(pe.employee_id),
		count(pe.employee_id) FILTER (WHERE pe.snapshot_json <> '')
		FROM payroll_periods p LEFT JOIN payroll_entries pe ON pe.period = p.period
		GROUP BY p.period, p.status ORDER BY p.period`)
	if err != nil {
		return err
	}
	periods := []periodFacts{}
	for rows.Next() {
		var p periodFacts
		if err := rows.Scan(&p.Period, &p.Status, &p.Entries, &p.Snapshots); err != nil {
			return err
		}
		periods = append(periods, p)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	facts["periods"] = periods
	return printJSON(facts)
}

func printJSON(value any) error {
	return json.NewEncoder(os.Stdout).Encode(value)
}
