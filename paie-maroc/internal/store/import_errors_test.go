package store_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding/charmap"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

const importHeader = "matricule;prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad"

func employeeCount(t *testing.T, database *store.Store) int {
	t.Helper()
	page, err := database.List(context.Background(), "", "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	return len(page.Items)
}

func notEnglish(t *testing.T, text string) {
	t.Helper()
	for _, english := range []string{"EOF", "parse error", "bare \"", "wrong number of fields", "extraneous", "invalid byte sequence"} {
		if strings.Contains(text, english) {
			t.Fatalf("message %q leaks %q", text, english)
		}
	}
}

// File-level refusals of the employee import: a clear French error and
// nothing written (the register keeps its previous rows).
func TestEmployeeCSVImportRefusesUnusableFilesAndWritesNothing(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	if err := database.Upsert(ctx, validEmployee("EMP-001", "168764720")); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, body, want string
	}{
		{"empty file", "", "fichier CSV vide"},
		{"only a BOM", "\uFEFF", "fichier CSV vide"},
		{"missing columns", "matricule;prenom;nom\nEMP-9;A;B\n", "colonnes obligatoires absentes: cin, cnss, rib"},
		{"one missing column", strings.Replace(importHeader, ";rib", "", 1) + "\n", "colonne obligatoire absente: rib (séparateur détecté : point-virgule)"},
		{"binary file renamed .csv", "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR", "colonnes obligatoires absentes"},
		{"broken quote in header", "\"matricule;prenom\n", "en-tête CSV illisible"},
	}
	for _, tc := range cases {
		for name, run := range map[string]func() (store.ImportStats, error){
			"register": func() (store.ImportStats, error) { return database.ImportCSV(ctx, strings.NewReader(tc.body)) },
			"period": func() (store.ImportStats, error) {
				return database.ImportCSVForPeriod(ctx, "2026-10", strings.NewReader(tc.body))
			},
		} {
			_, err := run()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%s / %s: err = %v, want %q", tc.name, name, err, tc.want)
			}
			notEnglish(t, err.Error())
		}
	}
	if got := employeeCount(t, database); got != 1 {
		t.Fatalf("employees after refused imports = %d, want 1", got)
	}
}

// Row-level problems: every bad row is reported with its file line (never
// silently dropped) and the good rows are imported.
func TestEmployeeCSVImportReportsBadRowsWithTheirLine(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	body := strings.Join([]string{
		importHeader,
		"EMP-001;Amine;Alaoui;AB123456;168764720;011780000012345678901296;26;2;8000",
		"EMP-002;Sara;Bennani;BAD;765432103;022780000098765432109876;vingt;0;9000",
		`EMP-003;Sa"ra;Bennani;BK123456;765432103;022780000098765432109876;26;0;9000`,
		"EMP-004;Nadia;Tazi;BK654321;765432103;022780000098765432109876;26;0", // salary missing
	}, "\r\n")
	stats, err := database.ImportCSV(context.Background(), strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if stats.Imported != 1 || stats.Rejected != 3 || len(stats.Errors) != 3 {
		t.Fatalf("stats = %+v", stats)
	}
	for i, want := range []string{"ligne 3: jours invalides", "ligne 4 : guillemet", "ligne 5: salaire brut"} {
		if !strings.HasPrefix(stats.Errors[i], want) {
			t.Fatalf("error %d = %q, want prefix %q", i, stats.Errors[i], want)
		}
		notEnglish(t, stats.Errors[i])
	}
}

// Excel FR « CSV (point-virgule) » is Windows-1252: accented headers and
// names are read correctly instead of being refused or stored garbled.
func TestEmployeeCSVImportReadsWindows1252AndBOMFiles(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	utf8Body := "Matricule;Prénom;Nom;CIN;CNSS;RIB;Jours;Personnes à charge;Salaire brut MAD\n" +
		"EMP-001;Hélène;Bérrada;AB123456;168764720;011780000012345678901296;26;0;8000\n"
	latin, err := charmap.Windows1252.NewEncoder().String(utf8Body)
	if err != nil {
		t.Fatal(err)
	}
	// A file on disk, as the dialog gives it (seekable: checked in full).
	path := filepath.Join(t.TempDir(), "salaries.csv")
	if err := os.WriteFile(path, []byte(latin), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if stats, err := database.ImportCSV(ctx, file); err != nil || stats.Imported != 1 {
		t.Fatalf("Windows-1252 import = %+v, %v", stats, err)
	}
	employee, err := database.GetEmployee(ctx, "EMP-001")
	if err != nil || employee.FirstName != "Hélène" || employee.LastName != "Bérrada" {
		t.Fatalf("employee = %q %q / %v", employee.FirstName, employee.LastName, err)
	}
	// UTF-8 with BOM and a comma delimiter.
	bom := "\uFEFF" + strings.ReplaceAll(strings.Replace(utf8Body, "EMP-001", "EMP-002", 1), ";", ",")
	bom = strings.Replace(bom, "168764720", "765432103", 1)
	if stats, err := database.ImportCSV(ctx, strings.NewReader(bom)); err != nil || stats.Imported != 1 {
		t.Fatalf("UTF-8 BOM import = %+v, %v", stats, err)
	}
}

// A matricule twice in one file: the last row wins as before, but the
// import says so with both lines (warn, never block).
func TestEmployeeCSVImportWarnsAboutDuplicateMatricules(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	body := strings.Join([]string{
		importHeader,
		"EMP-001;Amine;Alaoui;AB123456;168764720;011780000012345678901296;26;2;8000",
		"emp-001;Amine;Alaoui;AB123456;168764720;011780000012345678901296;26;2;8500",
	}, "\n")
	stats, err := database.ImportCSV(context.Background(), strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, warning := range stats.Warnings {
		if strings.Contains(warning, "ligne 3: matricule emp-001 déjà présent ligne 2") {
			found = true
		}
	}
	if !found {
		t.Fatalf("warnings = %q", stats.Warnings)
	}
}

// Navette file problems: French errors with the file line, and the month
// keeps its previous codes (nothing written).
func TestNavetteCSVImportRefusesBadFilesAndKeepsTheMonth(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	seedNavetteEmployee(t, database, "EMP-001", "168764720", "DIM")
	if _, err := database.SaveNavetteBulk(ctx, "", "2026-02", []store.NavetteEntry{{EmployeeID: "EMP-001", Day: 2, Code: "P"}}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, body, want string
	}{
		{"empty file", "", "fichier CSV vide"},
		{"only a BOM and blank lines", "\uFEFF\r\n\r\n", "fichier CSV vide"},
		{"no header", "ALAOUI AMINE;P;P\n", "en-tête « NOM & PRENOM » introuvable"},
		{"unknown code with its file line", "TITRE\n\nNOM & PRENOM;1;2\nALAOUI AMINE;P;ZZZ\n", "ligne 4 (ALAOUI AMINE), jour 2: code inconnu"},
		{"same employee twice", "NOM & PRENOM;1;2\nALAOUI AMINE;ABS;ABS\nalaoui amine;P;P\n", "ligne 3 (alaoui amine) : salarié EMP-001 déjà présent ligne 2"},
		{"too large", "NOM & PRENOM;1\n" + strings.Repeat("X", store.MaxNavetteCSVBytes), "trop volumineux"},
	}
	for _, tc := range cases {
		_, err := database.ImportNavetteCSV(ctx, "SITE-01", "2026-02", tc.body)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
		notEnglish(t, err.Error())
	}
	rows, err := database.ListNavette(ctx, "SITE-01", "2026-02")
	if err != nil || len(rows) != 1 || rows[0].Days[2] != "P" || rows[0].Days[1] != "" {
		t.Fatalf("month after refused imports = %+v / %v", rows, err)
	}
}

// A navette saved by Excel FR in Windows-1252 still matches accented names.
func TestNavetteCSVImportReadsWindows1252Names(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	employee := validEmployee("EMP-001", "168764720")
	employee.FirstName, employee.LastName = "Hélène", "Bérrada"
	if err := database.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	latin, err := charmap.Windows1252.NewEncoder().String("NOM & PRÉNOM;1;2\nBérrada Hélène;P;ABS\n")
	if err != nil {
		t.Fatal(err)
	}
	result, err := database.ImportNavetteCSV(ctx, "SITE-01", "2026-02", latin)
	if err != nil || result.Rows != 1 || len(result.Unmatched) != 0 {
		t.Fatalf("result = %+v / %v", result, err)
	}
}
