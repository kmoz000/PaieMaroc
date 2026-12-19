package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func importTestPNG(t *testing.T, side int) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	for i := range img.Pix {
		img.Pix[i] = uint8(i * 13)
	}
	img.Set(0, 0, color.NRGBA{10, 20, 30, 255})
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(out.Bytes())
}

// badPictureUploads are the uploads every picture endpoint must refuse.
func badPictureUploads(t *testing.T) map[string]string {
	valid := importTestPNG(t, 40)
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(valid, "data:image/png;base64,"))
	b64 := base64.StdEncoding.EncodeToString
	return map[string]string{
		"not base64":          "data:image/png;base64,@@@",
		"text renamed .png":   "data:image/png;base64," + b64([]byte("ceci est un texte")),
		"truncated PNG":       "data:image/png;base64," + b64(raw[:len(raw)/2]),
		"SVG with a script":   "data:image/svg+xml;base64," + b64([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>x()</script></svg>`)),
		"HEIC":                b64(append([]byte("\x00\x00\x00\x18ftypheic"), make([]byte, 16)...)),
		"over the size cap":   b64(make([]byte, 7<<20)),
		"empty data URL":      "data:image/png;base64,",
		"only whitespace b64": "data:image/png;base64,   ",
	}
}

func assertRefused(t *testing.T, label string, err error, prefix string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: accepted", label)
	}
	text := err.Error()
	if !strings.HasPrefix(text, prefix+" : ") || len(text) <= len(prefix)+4 {
		t.Fatalf("%s: err = %q, want « %s : <raison> »", label, text, prefix)
	}
	for _, english := range []string{"EOF", "illegal base64", "png:", "jpeg:", "invalid"} {
		if strings.Contains(text, english) {
			t.Fatalf("%s: %q leaks %q", label, text, english)
		}
	}
}

// A failed site logo or employee photo upload says what was refused and
// why, and keeps the previous picture.
func TestFailedPictureUploadsKeepThePreviousPicture(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.images", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := app.store.SaveSite(ctx, store.Site{ID: "SITE-02", Name: "Agadir", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	site, err := app.SetSiteLogo("SITE-02", importTestPNG(t, 300))
	if err != nil || site.Logo == "" {
		t.Fatalf("valid logo: %v", err)
	}
	if err := app.store.Upsert(ctx, payroll.Employee{ID: "EMP-0700", FirstName: "Salma", LastName: "Tazi", CIN: "AB700456",
		DaysWorked: 26, GrossCentimes: 800_000}); err != nil {
		t.Fatal(err)
	}
	photo, err := app.SetEmployeePhoto("EMP-0700", importTestPNG(t, 300))
	if err != nil || photo == "" {
		t.Fatalf("valid photo: %v", err)
	}
	for name, upload := range badPictureUploads(t) {
		_, err := app.SetSiteLogo("SITE-02", upload)
		assertRefused(t, "logo / "+name, err, "Logo refusé")
		_, err = app.SetEmployeePhoto("EMP-0700", upload)
		assertRefused(t, "photo / "+name, err, "Photo refusée")
	}
	after, err := app.store.SiteByID(ctx, "SITE-02")
	if err != nil || after.Logo != site.Logo {
		t.Fatalf("logo changed by refused uploads (%v)", err)
	}
	if stored, err := app.GetEmployeePhoto("EMP-0700"); err != nil || stored != photo {
		t.Fatalf("photo changed by refused uploads (%v)", err)
	}
}

// Letterhead logo, stamp, signature and header/footer images: same refusals.
func TestDocumentPictureUploadsAreRefusedWithTheirName(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.assets", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	endpoints := map[string]func(string) (string, error){
		"Logo refusé":       app.NormalizeLogo,
		"Cachet refusé":     func(c string) (string, error) { return app.NormalizeDocumentAsset("cachet", c) },
		"Signature refusée": func(c string) (string, error) { return app.NormalizeDocumentAsset("signature", c) },
		"Image refusée":     app.NormalizeLetterheadImage,
	}
	for prefix, call := range endpoints {
		if out, err := call(importTestPNG(t, 60)); err != nil || out == "" {
			t.Fatalf("%s: valid PNG refused: %v", prefix, err)
		}
		for name, upload := range badPictureUploads(t) {
			_, err := call(upload)
			assertRefused(t, prefix+" / "+name, err, prefix)
		}
	}
	if _, err := app.NormalizeDocumentAsset("tampon", importTestPNG(t, 10)); err == nil {
		t.Fatal("unknown asset kind accepted")
	}
}

// Chosen import files: missing, folder, oversized or unreadable files are
// refused in French before anything is read into memory.
func TestImportFilesAreCheckedBeforeReading(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	big := filepath.Join(dir, "navette.csv")
	if err := os.WriteFile(big, bytes.Repeat([]byte("x"), 2048), 0o600); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(dir, "verrouille.csv")
	if err := os.WriteFile(locked, []byte("NOM;1\n"), 0o000); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		path, want string
	}{
		"missing file": {filepath.Join(dir, "absent.csv"), "fichier introuvable"},
		"folder":       {dir, "c'est un dossier"},
		"too large":    {big, "fichier trop volumineux"},
	}
	if os.Geteuid() != 0 && runtime.GOOS != "windows" { // root reads anything; Windows ignores chmod
		cases["no permission"] = struct{ path, want string }{locked, "accès refusé"}
	}
	for name, tc := range cases {
		_, err := readImportFile(tc.path, 1024)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
	if _, err := openImportFile(dir); err == nil || !strings.Contains(err.Error(), "dossier") {
		t.Errorf("folder opened for streaming: %v", err)
	}
	if _, err := openImportFile(filepath.Join(dir, "absent.csv")); err == nil || !strings.Contains(err.Error(), "introuvable") {
		t.Errorf("missing file: %v", err)
	}
	if content, err := readImportFile(big, 4096); err != nil || len(content) != 2048 {
		t.Errorf("valid file: %d bytes / %v", len(content), err)
	}
}
