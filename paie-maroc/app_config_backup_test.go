package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/demo"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pointerservice"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// configApp is an App on its own database and data folder (file config paths).
func configApp(t *testing.T) (*App, string) {
	t.Helper()
	dsn := pgtest.DSN(t)
	database, err := store.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	dir := t.TempDir()
	app := &App{appCore: &appCore{ctx: context.Background(), store: database, dbAppDir: dir,
		printingConfigPath:     filepath.Join(dir, configPrinting),
		signatureTemplatesPath: filepath.Join(dir, configSignatureTemplates),
		pointerConfigPath:      filepath.Join(dir, configPointer)}}
	app.attachConfigFiles(database)
	return app, dsn
}

// rows returns every row of a query as JSON text (one string per row).
func rows(t *testing.T, dsn, query string) []string {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	result, err := conn.Query(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(result, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func writeJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// A full configuration (company + Sage, designed header/footer with images,
// document templates, sites and their colours, users and their rights, the
// setup checklist, attendance policy, signature templates, printer and the
// time-clock network) survives backup → fresh database → restore.
func TestBackupRestoresTheWholeConfiguration(t *testing.T) {
	source, sourceDSN := configApp(t)
	if _, err := source.CreateInitialAdmin(auth.CreateInput{Username: "admin.source", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	company := demo.YearCompany()
	settings, err := source.store.GetCompanySettings(source.ctx)
	if err != nil {
		t.Fatal(err)
	}
	settings.Name, settings.Address, settings.City, settings.ICE, settings.IF, settings.RC = company.Name, company.Address, company.City, company.ICE, company.IF, company.RC
	settings.AffiliateCNSS, settings.RIB, settings.BankName, settings.Participant = company.AffiliateCNSS, company.RIB, company.BankName, company.Participant
	settings.Sage.JournalCode, settings.Sage.AccountLength, settings.Sage.NetPerEmployee = "PAI", 8, true
	if _, err := source.SaveCompanySettings(settings); err != nil {
		t.Fatal(err)
	}
	logo := testFramePNG(t)
	letterhead := hrdocs.Letterhead{LogoPNG: logo, Tagline: "Conseil RH", LegalForm: "SARL", Capital: "100000", Phone: "0522000000", Email: "rh@atlas.ma", OnPayslips: true,
		StampPNG: logo, Signatories: []hrdocs.Signatory{{ID: "drh", Name: "Karim Alaoui", Title: "Le Directeur des RH", ImagePNG: logo}}}
	layout := hrdocs.DefaultFrames(letterhead)
	layout.FirstPageDifferent = true
	layout.Footer.Items = append(layout.Footer.Items, hrdocs.FrameItem{ID: "sceau", Kind: "image", X: 170, Y: 1, W: 18, H: 9, Image: logo, KeepRatio: true, CropLeft: 5})
	letterhead.Layout = &layout
	if _, err := source.SaveLetterhead(letterhead); err != nil {
		t.Fatal(err)
	}
	if _, err := source.SaveDocumentTemplate(hrdocs.Template{ID: "attestation_stage", Title: "Attestation de stage", Format: hrdocs.FormatHTML,
		Body: `<p>Nous attestons que <span data-placeholder="salarie.nom">x</span> a effectué un stage.</p>`}); err != nil {
		t.Fatal(err)
	}
	if _, err := source.SaveSite(store.Site{ID: "AGADIR", Name: "Agadir", Address: "Talborjt", Enabled: true, Color: "#B54708"}); err != nil {
		t.Fatal(err)
	}
	if _, err := source.CreateUser(auth.CreateInput{Username: "rh.agadir", DisplayName: "RH Agadir", Password: "autre phrase robuste",
		Role: "manager", AllowedModules: []string{"employees", "payroll"}, SiteIDs: []string{"AGADIR"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := source.SaveSetupChecklist(store.SetupChecklist{Confirmed: []string{"company", "letterhead"}}); err != nil {
		t.Fatal(err)
	}
	// Employee history: a saved employee journals its creation and a change;
	// a produced document is logged.
	employee := payroll.Employee{ID: "E9001", FirstName: "Sara", LastName: "Bennani", CIN: "BE123456", RIB: "022780000098765432109887", DaysWorked: 26, GrossCentimes: 500_000}
	if _, err := source.SaveEmployee(employee); err != nil {
		t.Fatal(err)
	}
	employee.GrossCentimes = 550_000
	if _, err := source.SaveEmployee(employee); err != nil {
		t.Fatal(err)
	}
	if err := source.store.RecordHRDocument(source.ctx, store.HRDocumentRecord{EmployeeID: "E9001", Kind: "attestation_travail", Title: "Attestation de travail", InputJSON: `{"issueDate":"2026-12-14"}`, Action: "save"}); err != nil {
		t.Fatal(err)
	}
	writeJSON(t, source.signatureTemplatesPath, []map[string]any{{"id": "dg", "name": "Signature DG", "pngBase64": logo, "x": 120, "y": 240, "width": 50}})
	writeJSON(t, source.printingConfigPath, map[string]string{"defaultPrinter": "HP_LaserJet_RH"})
	pointer := pointerservice.DefaultConfig()
	pointer.WireGuard.PrivateKey, pointer.WireGuard.PresharedKey = "SOURCE-PRIVATE-KEY", "SOURCE-PSK"
	pointer.Hook.Port = 8089
	writeJSON(t, source.pointerConfigPath, pointer)

	backup := filepath.Join(t.TempDir(), "config"+store.BackupExtension)
	if err := source.store.Backup(source.ctx, backup); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(backup)
	files, err := store.BackupConfigFiles(backup)
	if err != nil || len(files) != 3 {
		t.Fatalf("config files in backup = %d, %v", len(files), err)
	}
	if strings.Contains(string(files[configPointer]), "SOURCE-PRIVATE-KEY") || strings.Contains(string(raw), "SOURCE-PSK") {
		t.Fatal("the WireGuard keys must not leave the machine")
	}

	target, targetDSN := configApp(t)
	if _, err := target.CreateInitialAdmin(auth.CreateInput{Username: "admin.cible", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	targetPointer := pointerservice.DefaultConfig()
	targetPointer.WireGuard.PrivateKey = "TARGET-PRIVATE-KEY"
	writeJSON(t, target.pointerConfigPath, targetPointer)
	if _, err := target.RestoreDatabase(backup); err != nil {
		t.Fatalf("RestoreDatabase: %v", err)
	}

	for _, query := range []string{
		`SELECT key || '=' || value_json FROM app_settings ORDER BY key`,
		`SELECT row_to_json(s)::text FROM sites s ORDER BY id`,
		`SELECT row_to_json(u)::text FROM users u ORDER BY id`,
		`SELECT row_to_json(p)::text FROM attendance_work_policy p`,
		`SELECT row_to_json(h)::text FROM attendance_holidays h ORDER BY 1`,
		`SELECT row_to_json(c)::text FROM employee_changes c ORDER BY id`,
		`SELECT row_to_json(d)::text FROM hr_document_log d ORDER BY id`,
	} {
		want, got := rows(t, sourceDSN, query), rows(t, targetDSN, query)
		if strings.Contains(query, "employee_changes") && len(want) < 2 || strings.Contains(query, "hr_document_log") && len(want) != 1 {
			t.Errorf("%s: source history not written (%d rows)", query, len(want))
		}
		if !reflect.DeepEqual(want, got) {
			t.Errorf("%s differs after restore:\n source %v\n target %v", query, want, got)
		}
	}
	restored, err := target.store.GetLetterhead(target.ctx)
	if err != nil || !restored.Layout.Active() || len(restored.Layout.Footer.Items) != len(layout.Footer.Items) || restored.Layout.Footer.Items[3].Image != logo {
		t.Fatalf("designed header/footer not restored: %v", err)
	}
	if restored.StampPNG != logo || !reflect.DeepEqual(restored.Signatories, letterhead.Signatories) {
		t.Fatalf("stamp / signatures not restored: %+v", restored.Signatories)
	}
	for _, name := range []string{configSignatureTemplates, configPrinting} {
		want, _ := os.ReadFile(filepath.Join(source.dbAppDir, name))
		got, _ := os.ReadFile(filepath.Join(target.dbAppDir, name))
		if string(want) != string(got) {
			t.Errorf("%s not restored: %q", name, got)
		}
	}
	gotPointer, err := pointerservice.LoadConfig(target.pointerConfigPath)
	if err != nil || gotPointer.Hook.Port != 8089 || gotPointer.WireGuard.PrivateKey != "TARGET-PRIVATE-KEY" {
		t.Fatalf("pointer config = %+v, %v (restored settings, this machine's key)", gotPointer.Hook, err)
	}
}

func testFramePNG(t *testing.T) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	for x := 0; x < 40; x++ {
		img.Set(x, x/2, color.NRGBA{R: 2, G: 82, B: 42, A: 255})
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

// A restore never rewrites a time-clock configuration it cannot read (it may
// hold this machine's WireGuard keys), and the pre-update backup carries the
// configuration files too.
func TestConfigFilesSafetyAndPreUpdateBackup(t *testing.T) {
	source, sourceDSN := configApp(t)
	pointer := pointerservice.DefaultConfig()
	pointer.Hook.Port = 8090
	writeJSON(t, source.pointerConfigPath, pointer)
	writeJSON(t, source.printingConfigPath, map[string]string{"defaultPrinter": "RH"})
	if _, err := source.CreateInitialAdmin(auth.CreateInput{Username: "admin.source", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	preUpdate := filepath.Join(t.TempDir(), "avant-maj"+store.BackupExtension)
	if _, err := store.BackupBeforeUpgradeWithConfig(source.ctx, sourceDSN, preUpdate, source.collectConfigFiles); err != nil {
		t.Fatal(err)
	}
	if files, err := store.BackupConfigFiles(preUpdate); err != nil || len(files) != 2 {
		t.Fatalf("pre-update backup config files = %d, %v", len(files), err)
	}

	target, _ := configApp(t)
	if _, err := target.CreateInitialAdmin(auth.CreateInput{Username: "admin.cible", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	corrupt := []byte(`{"wireGuard": {"privateKey": "KEEP-ME"`)
	if err := os.WriteFile(target.pointerConfigPath, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := target.RestoreDatabase(preUpdate)
	if err == nil || !strings.Contains(err.Error(), "base restaurée") {
		t.Fatalf("RestoreDatabase() error = %v, want a partial-restore notice", err)
	}
	if got, _ := os.ReadFile(target.pointerConfigPath); string(got) != string(corrupt) {
		t.Fatalf("unreadable pointer config was rewritten: %q", got)
	}
	if got, _ := os.ReadFile(target.printingConfigPath); !strings.Contains(string(got), `"RH"`) {
		t.Fatalf("printing.json not restored: %q", got)
	}
}
