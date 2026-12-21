package main

import (
	"encoding/base64"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// An export with employees missing data (no RIB, no CNSS, one that cannot be
// calculated) and a company without a RIB still produces the file, with the
// warnings naming each employee and what was done. Bank transfers still need
// the company RIB: that one stays a clear error.
func TestExportWithMissingDataProducesFileAndWarnings(t *testing.T) {
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{
		Username: "admin.paie", DisplayName: "Admin Paie", Password: "phrase secrète robuste",
	}); err != nil {
		t.Fatal(err)
	}
	complete := payroll.Employee{ID: "E1", FirstName: "Amine", LastName: "Alaoui", CIN: "AB123456", CNSS: "168764720",
		RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 500_000}
	incomplete := payroll.Employee{ID: "E2", FirstName: "Sara", LastName: "Bennani", DaysWorked: 26, GrossCentimes: 450_000}
	broken := payroll.Employee{ID: "E3", LastName: "Fassi", DaysWorked: 26} // no first name, brut à zéro
	input := ExportInput{
		Company:       exporter.Company{Name: "Atlas Conseil"},
		Employees:     []payroll.Employee{complete, incomplete, broken},
		Period:        "2026-10",
		ExecutionDate: "2026-10-28",
		BatchNumber:   1,
	}
	for _, format := range []exporter.Format{exporter.FormatSage100, exporter.FormatCSV, exporter.FormatCNSSControl, exporter.FormatLivrePaie} {
		input.Format = format
		preview, err := app.PreviewExport(input)
		if err != nil {
			t.Fatalf("%s: export refused: %v", format, err)
		}
		content, _ := base64.StdEncoding.DecodeString(preview.ContentBase64)
		if len(content) == 0 || preview.RecordCount == 0 {
			t.Fatalf("%s: empty file", format)
		}
		excluded := false
		for _, warning := range preview.Warnings {
			excluded = excluded || (warning.EmployeeID == "E3" && warning.Action == exporter.ActionExcluded)
		}
		if !excluded {
			t.Fatalf("%s: warnings do not report E3: %+v", format, preview.Warnings)
		}
	}

	input.Format = exporter.FormatSIMT500
	if _, err := app.PreviewExport(input); err == nil || !strings.Contains(err.Error(), "RIB de l'entreprise") {
		t.Fatalf("SIMT without company RIB: error = %v", err)
	}
	input.Company.RIB = "011780000000000000000150"
	preview, err := app.PreviewExport(input)
	if err != nil {
		t.Fatalf("SIMT with one missing RIB refused: %v", err)
	}
	if preview.RecordCount != 1 {
		t.Fatalf("SIMT records = %d, want 1 (E2 has no RIB, E3 cannot be calculated)", preview.RecordCount)
	}
}

// A disk write error is a real failure and must say so.
func TestWriteExportFileReportsWriteErrors(t *testing.T) {
	err := writeExportFile(filepath.Join(t.TempDir(), "absent", "PAIE.txt"), []byte("x"))
	if err == nil || !strings.Contains(err.Error(), "écriture") {
		t.Fatalf("error = %v", err)
	}
}
