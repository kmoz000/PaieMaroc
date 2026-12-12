package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// hangingServer accepts requests and never answers (headers or body) until
// the test ends.
func hangingServer(t *testing.T, handler func(http.ResponseWriter, *http.Request, <-chan struct{})) *httptest.Server {
	t.Helper()
	done := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler(w, r, done)
	}))
	t.Cleanup(func() {
		close(done)
		server.CloseClientConnections()
		server.Close()
	})
	return server
}

func TestManifestRequestTimesOutQuicklyWithFrenchMessage(t *testing.T) {
	t.Parallel()
	server := hangingServer(t, func(_ http.ResponseWriter, r *http.Request, done <-chan struct{}) {
		select {
		case <-done:
		case <-r.Context().Done():
		}
	})
	public, _ := testKey(t)
	client, err := NewClient(server.URL+"/", public, "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if client.HTTP.Timeout != 0 || client.ManifestTimeout != DefaultManifestTimeout || DefaultManifestTimeout > 20*time.Second {
		t.Fatalf("timeouts: http %v manifest %v", client.HTTP.Timeout, client.ManifestTimeout)
	}
	client.ManifestTimeout = 300 * time.Millisecond
	started := time.Now()
	_, err = client.FetchManifest(context.Background())
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Fatalf("FetchManifest took %v", elapsed)
	}
	if err == nil || !strings.Contains(err.Error(), "injoignable") || !strings.Contains(err.Error(), "aucune réponse") ||
		strings.Contains(err.Error(), "deadline") {
		t.Fatalf("error = %v", err)
	}
}

func TestCheckLeavesCheckingStateWhenTheManifestHangs(t *testing.T) {
	t.Parallel()
	server := hangingServer(t, func(_ http.ResponseWriter, r *http.Request, done <-chan struct{}) {
		select {
		case <-done:
		case <-r.Context().Done():
		}
	})
	public, _ := testKey(t)
	service := NewService(Config{
		Version: "1.0.0", Layout: Layout{Mode: ModeNotice}, StateDir: filepath.Join(t.TempDir(), "updates"), BaseURL: server.URL + "/",
		PublicKey: base64.StdEncoding.EncodeToString(public), System: System{},
	})
	if service.client == nil {
		t.Fatalf("service disabled: %s", service.Status().Reason)
	}
	service.client.ManifestTimeout = 300 * time.Millisecond
	status := service.Check(context.Background())
	if status.State != "error" || !strings.Contains(status.Error, "injoignable") {
		t.Fatalf("status = %s: %s", status.State, status.Error)
	}
}

// A payload that stalls mid-way fails after the idle limit; a slow but steady
// one (each chunk within the limit, total well above it) completes.
func TestDownloadIdleTimeoutAllowsSlowButSteadyPayloads(t *testing.T) {
	t.Parallel()
	payload := bytes.Repeat([]byte("0123456789abcdef"), 4096) // 64 KiB
	sum := sha256.Sum256(payload)
	artifact := func(name string) Artifact {
		return Artifact{URL: name, Size: int64(len(payload)), SHA256: hex.EncodeToString(sum[:])}
	}
	server := hangingServer(t, func(w http.ResponseWriter, r *http.Request, done <-chan struct{}) {
		w.Header().Set("Content-Length", "65536")
		flusher := w.(http.Flusher)
		for i := 0; i < 8; i++ {
			if strings.HasSuffix(r.URL.Path, "stall") && i == 4 {
				select {
				case <-done:
				case <-r.Context().Done():
				}
				return
			}
			_, _ = w.Write(payload[i*8192 : (i+1)*8192])
			flusher.Flush()
			time.Sleep(100 * time.Millisecond)
		}
	})
	public, _ := testKey(t)
	client, err := NewClient(server.URL+"/", public, "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	client.IdleTimeout = 400 * time.Millisecond

	var out bytes.Buffer
	if err := client.Download(context.Background(), artifact("steady"), &out); err != nil || !bytes.Equal(out.Bytes(), payload) {
		t.Fatalf("steady download: %v (%d bytes)", err, out.Len())
	}
	started := time.Now()
	err = client.Download(context.Background(), artifact("stall"), &bytes.Buffer{})
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Fatalf("stalled download took %v", elapsed)
	}
	if err == nil || !strings.Contains(err.Error(), "aucune réponse pour le téléchargement") {
		t.Fatalf("stalled download error = %v", err)
	}
}
