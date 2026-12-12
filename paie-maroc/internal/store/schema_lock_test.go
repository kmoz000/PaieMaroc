package store

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
)

func TestAddedColumnParsesMigrations(t *testing.T) {
	table, column, ok := addedColumn("ALTER TABLE employees ADD COLUMN IF NOT EXISTS hire_date TEXT NOT NULL DEFAULT ''")
	if !ok || table != "employees" || column != "hire_date" {
		t.Fatalf("got %q %q %v", table, column, ok)
	}
	if _, _, ok := addedColumn("CREATE INDEX IF NOT EXISTS x ON y (z)"); ok {
		t.Fatal("non-ALTER statement parsed as a column migration")
	}
}

func TestRetryableLockError(t *testing.T) {
	if !retryableLockError(fmt.Errorf("initialisation base: %w", &pgconn.PgError{Code: "40P01"})) {
		t.Fatal("deadlock not retried")
	}
	if retryableLockError(errors.New("other")) || retryableLockError(&pgconn.PgError{Code: "23505"}) {
		t.Fatal("non-lock error retried")
	}
}

// A second start must not wait on tables another session is writing to.
func TestReopenDoesNotLockBusyTables(t *testing.T) {
	dsn := pgtest.DSN(t)
	first, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	ctx := context.Background()
	tx, err := first.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `LOCK TABLE employees IN ROW EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		second, err := Open(dsn + "&options=-c%20lock_timeout%3D2000")
		if err == nil {
			second.Close()
		}
		done <- err
	}()
	if err := <-done; err != nil {
		t.Fatalf("second Open blocked by a busy table: %v", err)
	}
}
