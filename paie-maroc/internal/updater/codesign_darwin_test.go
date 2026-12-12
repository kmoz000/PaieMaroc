package updater

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// An ad-hoc signed bundle must still verify after WriteTree + ExtractTree,
// otherwise a staged update would be refused (or worse, fail at launch).
func TestCodesignSurvivesTreeRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("codesign"); err != nil {
		t.Skip("codesign unavailable")
	}
	dir := t.TempDir()
	app := filepath.Join(dir, "PaieMaroc.app")
	macos := filepath.Join(app, "Contents", "MacOS")
	resources := filepath.Join(app, "Contents", "Resources", "postgres")
	for _, d := range []string{macos, resources} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>PaieMaroc</string>
<key>CFBundleIdentifier</key><string>com.example.paiemaroc.test</string>
<key>CFBundlePackageType</key><string>APPL</string>
</dict></plist>`
	os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0o644)
	os.WriteFile(filepath.Join(resources, "postgres-darwin.txz"), bytes.Repeat([]byte("pg"), 1000), 0o644)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	copyFile(t, self, filepath.Join(macos, "PaieMaroc"))
	if out, err := exec.Command("codesign", "--force", "--deep", "--sign", "-", app).CombinedOutput(); err != nil {
		t.Fatalf("codesign: %v %s", err, out)
	}
	var archive bytes.Buffer
	if err := WriteTree(app, "PaieMaroc.app", &archive); err != nil {
		t.Fatal(err)
	}
	staged := filepath.Join(dir, "PaieMaroc.app.new")
	if err := ExtractTree(&archive, "PaieMaroc.app", staged); err != nil {
		t.Fatal(err)
	}
	if err := OSSystem().VerifyBundle(staged); err != nil {
		t.Fatalf("extracted bundle fails verification: %v", err)
	}
	// A modified resource must be caught.
	os.WriteFile(filepath.Join(staged, "Contents", "Resources", "postgres", "postgres-darwin.txz"), []byte("altéré"), 0o644)
	if err := OSSystem().VerifyBundle(staged); err == nil {
		t.Fatal("tampered bundle verified")
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	in, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	out.Close()
}
