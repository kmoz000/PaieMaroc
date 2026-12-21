package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Every employee of the period cannot be declared (préétabli employee absent
// from the payroll, entrant with an Arabic-only name): no file is written, the
// reason and the préétabli employee (to give a situation) are returned, and
// the BDS already saved at the chosen path is left untouched (it was
// truncated then deleted), with no temporary file left behind. Once a
// situation is chosen for that employee, the BDS is written with its B02
// line (0 jour, 0 salaire, SO) and no Damancom warning.
func TestGenerateCNSSBDSFailureKeepsExistingFile(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{
		Username: "admin", DisplayName: "Admin Paie", Password: "phrase secrète robuste",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreatePeriod(store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SavePeriodEmployee("2026-10", payroll.Employee{ID: "EMP-0009", FirstName: "أمين", LastName: "العلوي",
		CIN: "AB123456", RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	preEstablishedPath := filepath.Join(dir, "DS_PREETABLI.txt")
	outputPath := filepath.Join(dir, "DS_CNSS_2026-10.txt")
	if err := os.WriteFile(preEstablishedPath, []byte(appTestPreEstablished()), 0o600); err != nil {
		t.Fatal(err)
	}
	const previous = "BDS déjà déposé\n"
	if err := os.WriteFile(outputPath, []byte(previous), 0o600); err != nil {
		t.Fatal(err)
	}
	// No file, but the préétabli employee is offered a situation (no error:
	// the screen shows why and the choice).
	result, err := app.generateCNSSBDS("2026-10", preEstablishedPath, outputPath)
	if err != nil || result.Path != "" || len(result.PreEstablished) != 1 || result.PreEstablished[0].CNSS != "168764720" ||
		len(result.Warnings) < 2 || !strings.Contains(result.Warnings[0].Message, "aucun salarié déclarable") ||
		!strings.Contains(result.Warnings[1].Message, "fichier probablement refusé par Damancom : 1 salarié(s)") {
		t.Fatalf("generateCNSSBDS() = %+v, %v", result, err)
	}
	content, err := os.ReadFile(outputPath)
	if err != nil || string(content) != previous {
		t.Fatalf("existing BDS lost: %q, %v", content, err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		names := []string{}
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Fatalf("files left: %v", names)
	}

	if err := app.SaveCNSSSituation("2026-10", "168764720", "SO"); err != nil {
		t.Fatal(err)
	}
	result, err = app.generateCNSSBDS("2026-10", preEstablishedPath, outputPath)
	if err != nil || result.Path != outputPath || result.ExistingCount != 1 || len(result.PreEstablished) != 1 || result.PreEstablished[0].Situation != "SO" {
		t.Fatalf("with a situation: %+v, %v", result, err)
	}
	for _, warning := range result.Warnings {
		if strings.Contains(warning.Message, "Damancom") {
			t.Fatalf("Damancom warning with every préétabli line written: %+v", warning)
		}
	}
	content, err = os.ReadFile(outputPath)
	if err != nil || !strings.Contains(string(content), "B02") || !strings.Contains(string(content), "SO") {
		t.Fatalf("BDS with the situation: %q, %v", content, err)
	}
}

// The streamed « toute la paie » export of a month with nothing to write
// fails without touching the file already at the chosen path.
func TestSaveAllEmployeesExportFailureKeepsExistingFile(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	admin, err := app.CreateInitialAdmin(auth.CreateInput{
		Username: "admin", DisplayName: "Admin Paie", Password: "phrase secrète robuste",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreatePeriod(store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "PAIE.zip")
	const previous = "virements déjà envoyés"
	if err := os.WriteFile(path, []byte(previous), 0o600); err != nil {
		t.Fatal(err)
	}
	caller := &App{appCore: app.appCore, principal: admin.User, files: &mcpFilePlan{save: []string{path}}}
	if _, err := caller.SaveAllEmployeesExport(LargeExportInput{Format: exporter.FormatSIMT500, Period: "2026-10",
		ExecutionDate: "2026-10-31", Company: exporter.Company{Name: "ATLAS", RIB: "011780000012345678901296"}}); err == nil {
		t.Fatal("empty month exported")
	}
	content, err := os.ReadFile(path)
	entries, _ := os.ReadDir(dir)
	if err != nil || string(content) != previous || len(entries) != 1 {
		t.Fatalf("existing file lost or temp left: %q, %v, %d entries", content, err, len(entries))
	}
}
