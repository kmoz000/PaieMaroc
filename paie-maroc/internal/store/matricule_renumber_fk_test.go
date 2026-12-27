package store

import (
	"context"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
)

// The foreign keys to employees(id) have no ON UPDATE CASCADE: renaming a
// referenced employee in place fails, which is why a renumber copies the row
// to its new id, moves the children, then deletes the old row.
func TestRenumberForeignKeysForbidInPlaceRename(t *testing.T) {
	ctx := context.Background()
	db, err := Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.q().ExecContext(ctx, `INSERT INTO employees (id, first_name, last_name, search_last_name, cin, cnss, rib,
		days_worked, dependants, gross_centimes, exempt_centimes, advance_centimes) VALUES ('FK-1', 'A', 'B', 'B', '', '', '', 26, 0, 1, 0, 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.q().ExecContext(ctx, `INSERT INTO employee_leaves (employee_id, leave_type, start_date, end_date, days)
		VALUES ('FK-1', 'conge_paye', '2026-01-01', '2026-01-02', 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.q().ExecContext(ctx, `UPDATE employees SET id = 'FK-2' WHERE id = 'FK-1'`); err == nil {
		t.Fatal("in-place rename of a referenced employee succeeded: the copy-move apply is no longer needed")
	} else {
		t.Logf("in-place rename refused as expected: %v", err)
	}
}
