package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	mathrand "math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater"
)

// The CI pipeline (release → manifest → sign → verify), served as the
// bucket would be, is consumed by the in-app client.
func TestPipelineOutputIsAcceptedByTheClient(t *testing.T) {
	work := t.TempDir()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	// Incompressible content, so a patch beats the full download.
	body := make([]byte, 1<<20)
	rng := mathrand.New(mathrand.NewPCG(1, 2))
	for i := range body {
		body[i] = byte(rng.Uint32())
	}
	payload := func(version string) []byte {
		return append(append([]byte(nil), body...), []byte(version)...)
	}
	v1, v2 := filepath.Join(work, "v1.exe"), filepath.Join(work, "v2.exe")
	os.WriteFile(v1, payload("1.0.0"), 0o644)
	os.WriteFile(v2, payload("1.1.0"), 0o644)
	// The previous release as CI downloads it: the published .xz full file.
	if _, err := compressTo(filepath.Join(work, "prev.xz"), payload("1.0.0")); err != nil {
		t.Fatal(err)
	}
	dist := filepath.Join(work, "dist")
	steps := [][]string{
		{"release", "-version", "1.1.0", "-platform", updater.PlatformWindows, "-payload", v2, "-out", dist, "-prev", "1.0.0=" + filepath.Join(work, "prev.xz")},
	}
	for _, args := range steps {
		if err := release(args[1:]); err != nil {
			t.Fatal(err)
		}
	}
	notes := filepath.Join(work, "notes.txt")
	os.WriteFile(notes, []byte("Corrections du calcul IR."), 0o644)
	unsigned := filepath.Join(work, "manifest.json")
	if err := manifest([]string{"-version", "1.1.0", "-notes-file", notes, "-entries", filepath.Join(dist, "entries"), "-out", unsigned}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("UPDATE_SIGNING_KEY", base64.StdEncoding.EncodeToString(private.Seed()))
	envelope := filepath.Join(dist, "stable", "manifest.json")
	if err := sign([]string{"-in", unsigned, "-out", envelope}); err != nil {
		t.Fatal(err)
	}
	pub := base64.StdEncoding.EncodeToString(public)
	if err := verify([]string{"-in", envelope, "-pubkey", pub}); err != nil {
		t.Fatal(err)
	}
	if err := verify([]string{"-in", envelope}); err == nil {
		t.Fatal("manifest signed by a test key verified against the production key")
	}
	// resign refreshes the expiry; an expired manifest fails verify.
	expired := filepath.Join(work, "expired.json")
	if err := resign([]string{"-in", envelope, "-out", expired, "-pubkey", pub, "-expires-in", "-1h"}); err != nil {
		t.Fatal(err)
	}
	if err := verify([]string{"-in", expired, "-pubkey", pub}); err == nil {
		t.Fatal("expired manifest verified")
	}
	if err := resign([]string{"-in", expired, "-out", envelope, "-pubkey", pub}); err != nil {
		t.Fatal(err)
	}
	if err := verify([]string{"-in", envelope, "-pubkey", pub}); err != nil {
		t.Fatalf("re-signed manifest: %v", err)
	}

	server := httptest.NewServer(http.FileServer(http.Dir(dist)))
	defer server.Close()
	install := t.TempDir()
	exe := filepath.Join(install, "PaieMaroc.exe")
	os.WriteFile(exe, payload("1.0.0"), 0o755)
	var fetched []string
	client := &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
		fetched = append(fetched, r.URL.Path)
		return http.DefaultTransport.RoundTrip(r)
	})}
	svc := updater.NewService(updater.Config{
		Version: "1.0.0", StateDir: filepath.Join(work, "state"), BaseURL: server.URL + "/", PublicKey: pub, HTTP: client,
		Layout: updater.Layout{Mode: updater.ModeSwap, PlatformKey: updater.PlatformWindows, Kind: updater.KindExe, Target: exe},
	})
	status := svc.Check(context.Background())
	if status.State != "ready" || status.Notes != "Corrections du calcul IR." {
		t.Fatalf("status = %+v", status)
	}
	if staged, _ := os.ReadFile(exe + ".new"); !bytes.Equal(staged, payload("1.1.0")) {
		t.Fatal("staged payload differs")
	}
	if len(fetched) != 2 || filepath.Ext(fetched[1]) != ".pmdiff1" {
		t.Fatalf("expected manifest + patch, fetched %v", fetched)
	}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
