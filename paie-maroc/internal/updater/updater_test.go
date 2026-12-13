package updater

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater/delta"
	"github.com/ulikunitz/xz"
)

func hexSum(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func xzBytes(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w, err := xz.NewWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	w.Write(data)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func testKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return public, private
}

// fakeServer serves files from a map and records every request.
type fakeServer struct {
	mu       sync.Mutex
	files    map[string][]byte
	requests []*http.Request
}

func (f *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests = append(f.requests, r)
	data, ok := f.files[strings.TrimPrefix(r.URL.Path, "/")]
	f.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Write(data)
}

func signed(t *testing.T, key ed25519.PrivateKey, m Manifest) []byte {
	t.Helper()
	if m.Expires == "" {
		m.Expires = time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := SignManifest(data, key)
	if err != nil {
		t.Fatal(err)
	}
	return envelope
}

func TestVersionCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{{"1.2.3", "1.2.3", 0}, {"1.10.0", "1.9.9", 1}, {"v0.3.1", "0.4.0", -1}}
	for _, c := range cases {
		a, err := ParseVersion(c.a)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := ParseVersion(c.b)
		if got := a.Compare(b); got != c.want {
			t.Fatalf("%s vs %s = %d", c.a, c.b, got)
		}
	}
	for _, bad := range []string{"dev", "1.2", "1.2.3-beta", "01.2.3", ""} {
		if _, err := ParseVersion(bad); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
}

func TestPublicKeyIsValid(t *testing.T) {
	if _, err := ParsePublicKey(PublicKey); err != nil {
		t.Fatal(err)
	}
}

func TestParsePrivateKeyAcceptsSeed(t *testing.T) {
	public, private := testKey(t)
	for _, raw := range [][]byte{private.Seed(), private} {
		key, err := ParsePrivateKey(base64.StdEncoding.EncodeToString(raw))
		if err != nil {
			t.Fatal(err)
		}
		if !key.Public().(ed25519.PublicKey).Equal(public) {
			t.Fatal("wrong key")
		}
	}
}

func validManifest() Manifest {
	sum := strings.Repeat("a", 64)
	return Manifest{Schema: 1, Version: "1.1.0", Notes: "Corrections.", Platforms: map[string]Platform{
		PlatformWindows: {Kind: KindExe, Size: 10, SHA256: sum,
			Full: Artifact{URL: "releases/1.1.0/windows-amd64/PaieMaroc.exe.xz", Size: 5, SHA256: sum, Encoding: "xz"}},
	}}
}

func TestManifestSignatureAndValidation(t *testing.T) {
	public, private := testKey(t)
	otherPublic, _ := testKey(t)
	envelope := signed(t, private, validManifest())
	if _, err := VerifyManifest(envelope, public); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
	if _, err := VerifyManifest(envelope, otherPublic); !errors.Is(err, ErrSignature) {
		t.Fatalf("wrong key: %v", err)
	}
	// Tamper with the payload but keep the signature.
	var env Envelope
	json.Unmarshal(envelope, &env)
	payload, _ := base64.StdEncoding.DecodeString(env.Payload)
	env.Payload = base64.StdEncoding.EncodeToString(bytes.Replace(payload, []byte("1.1.0"), []byte("9.9.9"), 1))
	tampered, _ := json.Marshal(env)
	if _, err := VerifyManifest(tampered, public); !errors.Is(err, ErrSignature) {
		t.Fatalf("tampered: %v", err)
	}
	unsigned, _ := json.Marshal(validManifest())
	if _, err := VerifyManifest(unsigned, public); !errors.Is(err, ErrSignature) {
		t.Fatalf("unsigned: %v", err)
	}

	for name, url := range map[string]string{
		"absolute": "https://evil.example/x", "rooted": "/x", "dotdot": "releases/../../x", "query": "x?y=1",
	} {
		m := validManifest()
		p := m.Platforms[PlatformWindows]
		p.Full.URL = url
		m.Platforms[PlatformWindows] = p
		data, _ := json.Marshal(m)
		if _, err := SignManifest(data, private); err == nil {
			t.Fatalf("%s URL accepted", name)
		}
	}
}

func TestTreeTarIsCanonicalAndRoundTrips(t *testing.T) {
	dir := t.TempDir()
	app := filepath.Join(dir, "PaieMaroc.app")
	writeBundle(t, app, "v1")
	first, err := HashTree(app, "PaieMaroc.app")
	if err != nil {
		t.Fatal(err)
	}
	// Times, extra permission bits and xattr-free copies do not matter.
	os.Chtimes(filepath.Join(app, "Contents", "Info.plist"), timeZero, timeZero)
	os.Chmod(filepath.Join(app, "Contents", "MacOS", "PaieMaroc"), 0o700)
	second, _ := HashTree(app, "PaieMaroc.app")
	if first != second {
		t.Fatal("hash depends on metadata")
	}
	var archive bytes.Buffer
	if err := WriteTree(app, "PaieMaroc.app", &archive); err != nil {
		t.Fatal(err)
	}
	copyPath := filepath.Join(dir, "PaieMaroc.app.new")
	if err := ExtractTree(bytes.NewReader(archive.Bytes()), "PaieMaroc.app", copyPath); err != nil {
		t.Fatal(err)
	}
	third, _ := HashTree(copyPath, "PaieMaroc.app")
	if third != first {
		t.Fatal("extracted tree differs")
	}
	if target, err := os.Readlink(filepath.Join(copyPath, "Contents", "Current")); err != nil || target != "MacOS" {
		t.Fatalf("symlink lost: %q %v", target, err)
	}
}

func TestExtractTreeRefusesEscapes(t *testing.T) {
	dir := t.TempDir()
	evil := filepath.Join(dir, "evil.app")
	os.MkdirAll(evil, 0o755)
	if err := os.Symlink("../../outside", filepath.Join(evil, "link")); err != nil {
		t.Skipf("symlinks unavailable here: %v", err)
	}
	var archive bytes.Buffer
	if err := WriteTree(evil, "PaieMaroc.app", &archive); err != nil {
		t.Fatal(err)
	}
	if err := ExtractTree(&archive, "PaieMaroc.app", filepath.Join(dir, "out.app")); err == nil {
		t.Fatal("escaping symlink accepted")
	}
	var other bytes.Buffer
	WriteTree(evil, "Other.app", &other)
	if err := ExtractTree(&other, "PaieMaroc.app", filepath.Join(dir, "out2.app")); err == nil {
		t.Fatal("foreign root accepted")
	}
}

func writeBundle(t *testing.T, app, content string) {
	t.Helper()
	for path, data := range map[string]string{
		"Contents/Info.plist":                   "<plist>" + content + "</plist>",
		"Contents/MacOS/PaieMaroc":              "binary " + content + strings.Repeat("x", 4096),
		"Contents/Resources/postgres/pg.txz":    strings.Repeat("postgres", 2048),
		"Contents/_CodeSignature/CodeResources": "seal " + content,
	} {
		full := filepath.Join(app, filepath.FromSlash(path))
		os.MkdirAll(filepath.Dir(full), 0o755)
		mode := os.FileMode(0o644)
		if strings.Contains(path, "MacOS/") {
			mode = 0o755
		}
		if err := os.WriteFile(full, []byte(data), mode); err != nil {
			t.Fatal(err)
		}
	}
	os.Symlink("MacOS", filepath.Join(app, "Contents", "Current"))
}

type harness struct {
	t        *testing.T
	server   *fakeServer
	http     *httptest.Server
	public   ed25519.PublicKey
	private  ed25519.PrivateKey
	stateDir string
	layout   Layout
	launched []string
}

func newHarness(t *testing.T, layout Layout) *harness {
	h := &harness{t: t, server: &fakeServer{files: map[string][]byte{}}, stateDir: filepath.Join(t.TempDir(), "updates"), layout: layout}
	h.public, h.private = testKey(t)
	h.http = httptest.NewServer(h.server)
	t.Cleanup(h.http.Close)
	return h
}

func (h *harness) system() System {
	return System{
		Launch:       func(target string) error { h.launched = append(h.launched, target); return nil },
		VerifyBundle: func(string) error { return nil },
	}
}

func (h *harness) service(version string) *Service {
	return NewService(Config{
		Version: version, Layout: h.layout, StateDir: h.stateDir, BaseURL: h.http.URL + "/",
		PublicKey: base64.StdEncoding.EncodeToString(h.public), System: h.system(),
	})
}

func (h *harness) swapper(version string) *Swapper {
	return &Swapper{Version: version, Layout: h.layout, StateDir: h.stateDir, System: h.system()}
}

// publish puts a release on the fake server: full xz payload plus a patch
// from each given base.
func (h *harness) publish(version, platform, kind string, payload []byte, bases ...[]byte) {
	dir := "releases/" + version + "/" + platform + "/"
	full := xzBytes(h.t, payload)
	h.server.files[dir+"full.xz"] = full
	entry := Platform{Kind: kind, Size: int64(len(payload)), SHA256: hexSum(payload),
		Full: Artifact{URL: dir + "full.xz", Size: int64(len(full)), SHA256: hexSum(full), Encoding: "xz"}}
	for i, base := range bases {
		var patch bytes.Buffer
		if err := delta.Diff(base, payload, &patch); err != nil {
			h.t.Fatal(err)
		}
		name := dir + "patch" + string(rune('a'+i))
		h.server.files[name] = patch.Bytes()
		entry.Patches = append(entry.Patches, Patch{FromSHA256: hexSum(base), Format: delta.Format, URL: name,
			Size: int64(patch.Len()), SHA256: hexSum(patch.Bytes())})
	}
	m := Manifest{Schema: 1, Version: version, ReleaseDate: "2026-12-12", Notes: "Nouveautés " + version,
		Platforms: map[string]Platform{platform: entry}}
	h.server.files["stable/manifest.json"] = signed(h.t, h.private, m)
}

func fakeExe(version string) []byte {
	data := bytes.Repeat([]byte("PaieMaroc executable code "), 20000)
	return append(data, []byte("version="+version)...)
}

func TestWindowsUpdateViaPatchSwapHealthAndRequests(t *testing.T) {
	install := t.TempDir()
	exe := filepath.Join(install, "PaieMaroc.exe")
	old := fakeExe("1.0.0")
	os.WriteFile(exe, old, 0o755)
	h := newHarness(t, Layout{Mode: ModeSwap, PlatformKey: PlatformWindows, Kind: KindExe, Target: exe})
	next := fakeExe("1.1.0")
	h.publish("1.1.0", PlatformWindows, KindExe, next, old)

	svc := h.service("1.0.0")
	status := svc.Check(context.Background())
	if status.State != "ready" || status.AvailableVersion != "1.1.0" || status.Error != "" {
		t.Fatalf("status = %+v", status)
	}
	// The patch was used, not the full file; no user data in requests.
	for _, r := range h.server.requests {
		if strings.HasSuffix(r.URL.Path, "full.xz") {
			t.Fatal("full download despite a matching patch")
		}
		if r.URL.RawQuery != "" || r.Header.Get("Cookie") != "" || r.Header.Get("User-Agent") != "RadexPaieRH/1.0.0" {
			t.Fatalf("unexpected request %s %v", r.URL, r.Header)
		}
	}
	staged, _ := os.ReadFile(exe + ".new")
	if !bytes.Equal(staged, next) {
		t.Fatal("staged payload differs")
	}

	// A new service (next start) remembers the staged update.
	if got := h.service("1.0.0").Status().State; got != "ready" {
		t.Fatalf("restarted status = %s", got)
	}

	// Restart: the old binary swaps in main() and launches the new one.
	exit, err := h.swapper("1.0.0").Bootstrap()
	if err != nil || !exit || len(h.launched) != 1 || h.launched[0] != exe {
		t.Fatalf("bootstrap exit=%v err=%v launched=%v", exit, err, h.launched)
	}
	if got, _ := os.ReadFile(exe); !bytes.Equal(got, next) {
		t.Fatal("new version not in place")
	}
	if got, _ := os.ReadFile(exe + ".old"); !bytes.Equal(got, old) {
		t.Fatal("previous version not kept")
	}

	// New version starts, backs up, becomes healthy.
	if exit, err := h.swapper("1.1.0").Bootstrap(); exit || err != nil {
		t.Fatalf("new version bootstrap: %v %v", exit, err)
	}
	if !PendingBackup(h.stateDir, "1.1.0") {
		t.Fatal("pre-upgrade backup not requested")
	}
	MarkBackupDone(h.stateDir, "1.1.0", "/tmp/avant.paiebak")
	if PendingBackup(h.stateDir, "1.1.0") {
		t.Fatal("backup requested twice")
	}
	MarkHealthy(h.stateDir, "1.1.0")
	for range 5 {
		if exit, err := h.swapper("1.1.0").Bootstrap(); exit || err != nil {
			t.Fatalf("healthy version restarted: %v %v", exit, err)
		}
	}
	if got, _ := os.ReadFile(exe); !bytes.Equal(got, next) {
		t.Fatal("healthy version was rolled back")
	}
	// Same version again: up to date.
	if status := h.service("1.1.0").Check(context.Background()); status.State != "uptodate" {
		t.Fatalf("status = %+v", status)
	}
}

func TestRollbackAfterTwoUnhealthyStarts(t *testing.T) {
	install := t.TempDir()
	exe := filepath.Join(install, "PaieMaroc.exe")
	old, next := fakeExe("1.0.0"), fakeExe("1.1.0")
	os.WriteFile(exe, old, 0o755)
	h := newHarness(t, Layout{Mode: ModeSwap, PlatformKey: PlatformWindows, Kind: KindExe, Target: exe})
	h.publish("1.1.0", PlatformWindows, KindExe, next)
	if s := h.service("1.0.0").Check(context.Background()); s.State != "ready" {
		t.Fatalf("%+v", s)
	}
	if exit, _ := h.swapper("1.0.0").Bootstrap(); !exit {
		t.Fatal("no swap")
	}
	MarkBackupDone(h.stateDir, "1.1.0", "/tmp/avant.paiebak")
	for attempt := 1; attempt <= MaxUnhealthyStarts; attempt++ {
		if exit, err := h.swapper("1.1.0").Bootstrap(); exit || err != nil {
			t.Fatalf("attempt %d: %v %v", attempt, exit, err)
		}
		// ... crashes before MarkHealthy.
	}
	exit, err := h.swapper("1.1.0").Bootstrap()
	if err != nil || !exit {
		t.Fatalf("rollback: %v %v", exit, err)
	}
	if got, _ := os.ReadFile(exe); !bytes.Equal(got, old) {
		t.Fatal("previous version not restored")
	}
	// The restored version starts normally and does not re-offer 1.1.0.
	if exit, err := h.swapper("1.0.0").Bootstrap(); exit || err != nil {
		t.Fatalf("restored bootstrap: %v %v", exit, err)
	}
	if _, err := os.Stat(exe + ".failed"); !os.IsNotExist(err) {
		t.Fatal("failed version not cleaned up")
	}
	svc := h.service("1.0.0")
	if st := svc.Status(); st.RolledBackFrom != "1.1.0" || st.BackupPath != "/tmp/avant.paiebak" {
		t.Fatalf("rollback not reported: %+v", st)
	}
	// Never re-downloaded in the background, but still offered…
	if st := svc.checkNow(context.Background(), false); st.State != "available" || st.AvailableVersion != "1.1.0" || !strings.Contains(st.Reason, "retirée automatiquement") {
		t.Fatalf("rolled-back version hidden or re-downloaded: %+v", st)
	}
	if _, err := os.Stat(exe + ".new"); !os.IsNotExist(err) {
		t.Fatal("background check downloaded the rolled-back version")
	}
	// …and « Rechercher maintenant » retries it (it is no longer skipped forever).
	if st := svc.Check(context.Background()); st.State != "ready" {
		t.Fatalf("manual retry refused: %+v", st)
	}
}

func TestCorruptPatchFallsBackToFullDownload(t *testing.T) {
	install := t.TempDir()
	exe := filepath.Join(install, "PaieMaroc.exe")
	old, next := fakeExe("1.0.0"), fakeExe("1.2.0")
	os.WriteFile(exe, old, 0o755)
	h := newHarness(t, Layout{Mode: ModeSwap, PlatformKey: PlatformWindows, Kind: KindExe, Target: exe})
	h.publish("1.2.0", PlatformWindows, KindExe, next, old)
	// Serve different bytes than the manifest announces.
	for name, data := range h.server.files {
		if strings.HasSuffix(name, "patcha") {
			h.server.files[name] = bytes.Repeat([]byte{0}, len(data))
		}
	}
	if st := h.service("1.0.0").Check(context.Background()); st.State != "ready" {
		t.Fatalf("%+v", st)
	}
	if staged, _ := os.ReadFile(exe + ".new"); !bytes.Equal(staged, next) {
		t.Fatal("full download not staged")
	}
}

func TestRejectsTamperedOrForeignManifests(t *testing.T) {
	install := t.TempDir()
	exe := filepath.Join(install, "PaieMaroc.exe")
	os.WriteFile(exe, fakeExe("1.0.0"), 0o755)
	h := newHarness(t, Layout{Mode: ModeSwap, PlatformKey: PlatformWindows, Kind: KindExe, Target: exe})
	h.publish("1.1.0", PlatformWindows, KindExe, fakeExe("1.1.0"))

	// Signed by another key.
	_, intruder := testKey(t)
	var m Manifest
	var env Envelope
	json.Unmarshal(h.server.files["stable/manifest.json"], &env)
	payload, _ := base64.StdEncoding.DecodeString(env.Payload)
	json.Unmarshal(payload, &m)
	h.server.files["stable/manifest.json"] = signed(t, intruder, m)
	if st := h.service("1.0.0").Check(context.Background()); st.State != "error" {
		t.Fatalf("foreign signature accepted: %+v", st)
	}
	// Older or equal version.
	m.Version = "1.0.0"
	h.server.files["stable/manifest.json"] = signed(t, h.private, m)
	if st := h.service("1.0.0").Check(context.Background()); st.State != "uptodate" {
		t.Fatalf("%+v", st)
	}
	// Payload hash mismatch: nothing staged.
	m.Version = "1.1.0"
	p := m.Platforms[PlatformWindows]
	p.SHA256 = strings.Repeat("b", 64)
	m.Platforms[PlatformWindows] = p
	h.server.files["stable/manifest.json"] = signed(t, h.private, m)
	if st := h.service("1.0.0").Check(context.Background()); st.State != "error" {
		t.Fatalf("%+v", st)
	}
	if _, err := os.Stat(exe + ".new"); !os.IsNotExist(err) {
		t.Fatal("unverified payload staged")
	}
	// Only macOS published: Windows gets a notice, nothing downloaded.
	h.server.files["stable/manifest.json"] = signed(t, h.private, Manifest{Schema: 1, Version: "1.3.0", Platforms: map[string]Platform{}})
	if st := h.service("1.0.0").Check(context.Background()); st.State != "available" {
		t.Fatalf("%+v", st)
	}
}

func TestDevBuildAndNoticeModesNeverDownload(t *testing.T) {
	install := t.TempDir()
	exe := filepath.Join(install, "PaieMaroc.exe")
	os.WriteFile(exe, fakeExe("1.0.0"), 0o755)
	h := newHarness(t, Layout{Mode: ModeSwap, PlatformKey: PlatformWindows, Kind: KindExe, Target: exe})
	h.publish("1.1.0", PlatformWindows, KindExe, fakeExe("1.1.0"))
	if st := h.service(DevVersion).Check(context.Background()); st.Enabled || st.State != "disabled" {
		t.Fatalf("dev: %+v", st)
	}
	if exit, err := h.swapper(DevVersion).Bootstrap(); exit || err != nil {
		t.Fatal("dev build bootstrap acted")
	}
	if len(h.server.requests) != 0 {
		t.Fatal("dev build contacted the server")
	}
	if _, err := os.Stat(h.stateDir); !os.IsNotExist(err) {
		t.Fatal("dev build wrote state")
	}
	h.layout = Layout{Mode: ModeNotice, PlatformKey: PlatformLinux, Reason: "deb"}
	if st := h.service("1.0.0").Check(context.Background()); st.State != "available" || st.AvailableVersion != "1.1.0" {
		t.Fatalf("notice: %+v", st)
	}
	if len(h.server.requests) != 1 {
		t.Fatalf("notice mode downloaded: %d requests", len(h.server.requests))
	}
	noKey := NewService(Config{Version: "1.0.0", Layout: h.layout, StateDir: h.stateDir, BaseURL: h.http.URL + "/"})
	if noKey.Status().Enabled {
		t.Fatal("updater enabled without a public key")
	}
}

func TestMacBundleUpdateViaPatchAndSwap(t *testing.T) {
	apps := t.TempDir()
	app := filepath.Join(apps, "PaieMaroc.app")
	writeBundle(t, app, "1.0.0")
	var oldTar bytes.Buffer
	WriteTree(app, "PaieMaroc.app", &oldTar)

	// Build the next bundle elsewhere to get its payload.
	nextApp := filepath.Join(t.TempDir(), "PaieMaroc.app")
	writeBundle(t, nextApp, "1.1.0")
	var newTar bytes.Buffer
	WriteTree(nextApp, "PaieMaroc.app", &newTar)

	h := newHarness(t, Layout{Mode: ModeSwap, PlatformKey: PlatformMac, Kind: KindAppTar, Target: app})
	h.publish("1.1.0", PlatformMac, KindAppTar, newTar.Bytes(), oldTar.Bytes())
	verified := 0
	svc := NewService(Config{Version: "1.0.0", Layout: h.layout, StateDir: h.stateDir, BaseURL: h.http.URL + "/",
		PublicKey: base64.StdEncoding.EncodeToString(h.public),
		System:    System{VerifyBundle: func(string) error { verified++; return nil }, Launch: h.system().Launch}})
	if st := svc.Check(context.Background()); st.State != "ready" {
		t.Fatalf("%+v", st)
	}
	if verified != 1 {
		t.Fatal("staged bundle signature not verified")
	}
	if err := svc.RestartNow(); err != nil {
		t.Fatal(err)
	}
	got, _ := HashTree(app, "PaieMaroc.app")
	if got != hexSum(newTar.Bytes()) {
		t.Fatal("new bundle not in place")
	}
	if old, _ := HashTree(app+".old", "PaieMaroc.app"); old != hexSum(oldTar.Bytes()) {
		t.Fatal("previous bundle not kept")
	}
	if len(h.launched) != 1 || h.launched[0] != app {
		t.Fatalf("launched %v", h.launched)
	}
	if _, err := os.Stat(filepath.Join(h.stateDir, "work")); !os.IsNotExist(err) {
		t.Fatal("work directory left behind")
	}
}

func TestBootstrapDropsTamperedStagedUpdate(t *testing.T) {
	install := t.TempDir()
	exe := filepath.Join(install, "PaieMaroc.exe")
	old := fakeExe("1.0.0")
	os.WriteFile(exe, old, 0o755)
	h := newHarness(t, Layout{Mode: ModeSwap, PlatformKey: PlatformWindows, Kind: KindExe, Target: exe})
	h.publish("1.1.0", PlatformWindows, KindExe, fakeExe("1.1.0"))
	h.service("1.0.0").Check(context.Background())
	os.WriteFile(exe+".new", []byte("malware"), 0o755)
	exit, err := h.swapper("1.0.0").Bootstrap()
	if exit || err == nil {
		t.Fatalf("tampered staged update applied: %v %v", exit, err)
	}
	if got, _ := os.ReadFile(exe); !bytes.Equal(got, old) {
		t.Fatal("installation modified")
	}
	if _, err := os.Stat(exe + ".new"); !os.IsNotExist(err) {
		t.Fatal("tampered file kept")
	}
}

var timeZero = time.Unix(0, 0)

// A replayed old manifest stops being trusted once its signed expiry has
// passed: the client reports "stale", never "up to date", and downloads nothing.
func TestExpiredManifestIsReportedAsStale(t *testing.T) {
	install := t.TempDir()
	exe := filepath.Join(install, "PaieMaroc.exe")
	os.WriteFile(exe, fakeExe("1.0.0"), 0o755)
	h := newHarness(t, Layout{Mode: ModeSwap, PlatformKey: PlatformWindows, Kind: KindExe, Target: exe})
	m := validManifest()
	m.Expires = time.Now().Add(-ClockSkew - time.Minute).UTC().Format(time.RFC3339)
	h.server.files["stable/manifest.json"] = signed(t, h.private, m)
	st := h.service("1.0.0").Check(context.Background())
	if st.State != "stale" || st.Error != "" {
		t.Fatalf("status = %+v", st)
	}
	if len(h.server.requests) != 1 {
		t.Fatal("expired manifest triggered downloads")
	}
	// Within the clock-skew allowance it is still accepted.
	m.Expires = time.Now().Add(-ClockSkew / 2).UTC().Format(time.RFC3339)
	if err := m.CheckFresh(time.Now()); err != nil {
		t.Fatal(err)
	}
	// Expiry is part of the signed payload: it cannot be stripped.
	m.Expires = ""
	data, _ := json.Marshal(m)
	if _, err := SignManifest(data, h.private); err == nil {
		t.Fatal("manifest without expiry accepted")
	}
}

// R/a -> ".", R/a/b -> "..", R/a/b/x would land outside the destination.
func TestExtractTreeRefusesSymlinkChain(t *testing.T) {
	var archive bytes.Buffer
	tw := tar.NewWriter(&archive)
	entries := []*tar.Header{
		{Name: "PaieMaroc.app/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: "PaieMaroc.app/a", Typeflag: tar.TypeSymlink, Linkname: ".", Mode: 0o777},
		{Name: "PaieMaroc.app/a/b", Typeflag: tar.TypeSymlink, Linkname: "..", Mode: 0o777},
		{Name: "PaieMaroc.app/a/b/x", Typeflag: tar.TypeReg, Mode: 0o644, Size: 4},
	}
	for _, header := range entries {
		tw.WriteHeader(header)
		if header.Typeflag == tar.TypeReg {
			tw.Write([]byte("evil"))
		}
	}
	tw.Close()
	parent := t.TempDir()
	dest := filepath.Join(parent, "PaieMaroc.app.new")
	if err := ExtractTree(&archive, "PaieMaroc.app", dest); err == nil {
		t.Fatal("symlink chain accepted")
	}
	for _, escaped := range []string{filepath.Join(parent, "x"), filepath.Join(filepath.Dir(parent), "x")} {
		if _, err := os.Lstat(escaped); err == nil {
			t.Fatalf("file written outside destination: %s", escaped)
		}
	}
}
