package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
)

// A failure after the import's commit (prime d'ancienneté alignment) is a
// warning: the rows are saved, so reporting an error would make the user
// import again and duplicate the fiches. Not parallel: swaps a package hook.
func TestImportNeverFailsAfterCommit(t *testing.T) {
	ctx := context.Background()
	db, err := Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	saved := seniorityAfterImport
	seniorityAfterImport = func(*Store, context.Context) error { return errors.New("connexion perdue") }
	t.Cleanup(func() { seniorityAfterImport = saved })
	csv := "prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad\nLina;Benjelloun;AB123456;;;26;0;5000\n"
	stats, err := db.ImportCSV(ctx, strings.NewReader(csv))
	if err != nil || stats.Imported != 1 || !strings.Contains(strings.Join(stats.Warnings, " "), "connexion perdue") {
		t.Fatalf("import = %+v, %v; want imported with a warning", stats, err)
	}
	if _, err := db.CreatePeriod(ctx, CreatePeriodInput{Period: "2026-09"}); err != nil {
		t.Fatal(err)
	}
	csv = "prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad\nOmar;Haddad;BK654321;;;26;0;5000\n"
	stats, err = db.ImportCSVForPeriod(ctx, "2026-09", strings.NewReader(csv))
	if err != nil || stats.Imported != 1 || len(stats.Warnings) == 0 {
		t.Fatalf("period import = %+v, %v; want imported with a warning", stats, err)
	}
}
