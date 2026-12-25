// Command updateserver is the fake update bucket of the end-to-end suite.
//
// It generates a throwaway ed25519 key, builds an ad-hoc signed application bundle
// payload (macOS codesign --verify accepts ad-hoc signatures), and serves
// stable/manifest.json in one of four modes chosen at runtime:
//
//	ok        valid, signed, fresh manifest offering -version
//	tampered  same envelope with the payload altered after signing
//	expired   valid signature but "expires" in the past
//	html      a bot-protection challenge page (HTTP 200, text/html)
//
// GET /__mode?m=<mode> switches the mode. The public key (base64) is written
// to -pubkey-out; the listening address to -addr-out once ready. Only the
// e2e build of the application (-tags e2e) accepts a key other than the embedded one.
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater"
)

func main() {
	version := flag.String("version", "1.0.1", "version offered")
	work := flag.String("work", "", "scratch directory")
	pubkeyOut := flag.String("pubkey-out", "", "file receiving the base64 public key")
	addrOut := flag.String("addr-out", "", "file receiving the listening address")
	payloadExe := flag.String("payload-exe", "/usr/bin/true", "executable put in the payload bundle (e2e/upgrade: the new build)")
	flag.Parse()
	if *work == "" || *pubkeyOut == "" || *addrOut == "" {
		log.Fatal("usage: updateserver -work DIR -pubkey-out FILE -addr-out FILE")
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	check(err)

	tarball, sum := buildPayload(*work, *payloadExe)
	tarName := "stable/RadexPaieRH-" + *version + ".app.tar"
	manifest := func(expires time.Time) []byte {
		data, err := json.Marshal(updater.Manifest{
			Schema: 1, Version: *version, ReleaseDate: time.Now().UTC().Format("2006-01-02"),
			Notes: "Version de test e2e", Expires: expires.UTC().Format(time.RFC3339),
			Platforms: map[string]updater.Platform{updater.PlatformMac: {
				Kind: updater.KindAppTar, Size: int64(len(tarball)), SHA256: sum,
				Full: updater.Artifact{URL: tarName, Size: int64(len(tarball)), SHA256: sum},
			}},
		})
		check(err)
		return data
	}
	okEnvelope, err := updater.SignManifest(manifest(time.Now().Add(30*24*time.Hour)), private)
	check(err)
	expiredEnvelope, err := updater.SignManifest(manifest(time.Now().Add(-48*time.Hour)), private)
	check(err)
	tamperedEnvelope := tamper(okEnvelope, *version)

	var mu sync.Mutex
	mode := "ok"
	mux := http.NewServeMux()
	mux.HandleFunc("/__mode", func(w http.ResponseWriter, r *http.Request) {
		next := r.URL.Query().Get("m")
		if next != "ok" && next != "tampered" && next != "expired" && next != "html" {
			http.Error(w, "mode inconnu", http.StatusBadRequest)
			return
		}
		mu.Lock()
		mode = next
		mu.Unlock()
		fmt.Fprintln(w, next)
	})
	mux.HandleFunc("/stable/manifest.json", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		current := mode
		mu.Unlock()
		if current == "html" {
			w.Header().Set("Content-Type", "text/html; charset=UTF-8")
			fmt.Fprint(w, "<!DOCTYPE html><html><head><title>Just a moment...</title></head><body>Checking your browser</body></html>")
			return
		}
		body := map[string][]byte{"ok": okEnvelope, "tampered": tamperedEnvelope, "expired": expiredEnvelope}[current]
		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	})
	mux.HandleFunc("/"+tarName, func(w http.ResponseWriter, _ *http.Request) { w.Write(tarball) })

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	check(err)
	check(os.WriteFile(*pubkeyOut, []byte(base64.StdEncoding.EncodeToString(public)), 0o600))
	check(os.WriteFile(*addrOut, []byte(listener.Addr().String()), 0o600))
	log.Printf("updateserver: http://%s/ (version %s)", listener.Addr(), *version)
	check(http.Serve(listener, mux))
}

// buildPayload makes an ad-hoc signed bundle (archived under
// updater.BundleRootName, like real payloads) and returns its canonical
// tar (updater.WriteTree) with the SHA-256 the client verifies. exePath is
// the bundle's executable (/usr/bin/true, or a real build for e2e/upgrade).
func buildPayload(work, exePath string) ([]byte, string) {
	app := filepath.Join(work, "payload", updater.BundleRootName)
	check(os.RemoveAll(app))
	check(os.MkdirAll(filepath.Join(app, "Contents", "MacOS"), 0o755))
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>RadexPaieRH</string>
<key>CFBundleIdentifier</key><string>ma.radex.paierh.e2e</string>
<key>CFBundlePackageType</key><string>APPL</string>
</dict></plist>
`
	check(os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0o644))
	exe, err := os.ReadFile(exePath)
	check(err)
	check(os.WriteFile(filepath.Join(app, "Contents", "MacOS", "RadexPaieRH"), exe, 0o755))
	if out, err := exec.Command("/usr/bin/codesign", "--force", "--deep", "-s", "-", app).CombinedOutput(); err != nil {
		log.Fatalf("codesign: %v\n%s", err, out)
	}
	var buffer bytes.Buffer
	check(updater.WriteTree(app, updater.BundleRootName, &buffer))
	sum := sha256.Sum256(buffer.Bytes())
	return buffer.Bytes(), hex.EncodeToString(sum[:])
}

// tamper rewrites the signed payload (offering another version) but keeps the
// original signature: the client must refuse it.
func tamper(envelope []byte, version string) []byte {
	var env updater.Envelope
	check(json.Unmarshal(envelope, &env))
	payload, err := base64.StdEncoding.DecodeString(env.Payload)
	check(err)
	payload = bytes.Replace(payload, []byte(`"version":"`+version+`"`), []byte(`"version":"9.9.9"`), 1)
	env.Payload = base64.StdEncoding.EncodeToString(payload)
	out, err := json.Marshal(env)
	check(err)
	return out
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
