package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// IntegrityCheck is the cheap start-up check: every application table is
// present and readable (one row each, no full scan), and the default site
// exists. It returns the problems in French; nil means healthy. It never
// writes or repairs anything.
func (store *Store) IntegrityCheck(ctx context.Context) []string {
	var problems []string
	err := store.withPgx(ctx, func(conn *pgx.Conn) error {
		for _, table := range appTables {
			var exists bool
			if err := conn.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				problems = append(problems, fmt.Sprintf("table %s absente", table))
				continue
			}
			rows, err := conn.Query(ctx, `SELECT * FROM `+pgx.Identifier{table}.Sanitize()+` LIMIT 1`)
			if err == nil {
				for rows.Next() {
				}
				rows.Close()
				err = rows.Err()
			}
			if err != nil {
				problems = append(problems, fmt.Sprintf("table %s illisible : %v", table, err))
			}
		}
		var site bool
		if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sites WHERE id = 'SITE-01')`).Scan(&site); err == nil && !site {
			problems = append(problems, "site principal SITE-01 absent")
		}
		return nil
	})
	if err != nil {
		problems = append(problems, "contrôle d'intégrité impossible : "+err.Error())
	}
	return problems
}
