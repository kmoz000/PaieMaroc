package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFetchAppInstallerAcceptsOnlyAppInstallerFiles(t *testing.T) {
	body := map[string]string{
		"/ok":   `<?xml version="1.0"?><AppInstaller xmlns="http://schemas.microsoft.com/appx/appinstaller/2018" Version="0.5.20.0"/>`,
		"/html": `<html><body>Not found</body></html>`,
		"/big":  "<AppInstaller " + strings.Repeat("x", appInstallerMaxBytes),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := body[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(b))
	}))
	defer srv.Close()

	dir := t.TempDir()
	ok := filepath.Join(dir, "ok.appinstaller")
	if err := fetchAppInstaller(t.Context(), srv.Client(), srv.URL+"/ok", ok); err != nil {
		t.Fatalf("valid file refused: %v", err)
	}
	if got, _ := os.ReadFile(ok); !strings.Contains(string(got), "<AppInstaller") {
		t.Fatalf("written file = %q", got)
	}
	for _, path := range []string{"/html", "/big", "/missing"} {
		out := filepath.Join(dir, strings.TrimPrefix(path, "/"))
		if err := fetchAppInstaller(t.Context(), srv.Client(), srv.URL+path, out); err == nil {
			t.Fatalf("%s accepted", path)
		}
		if _, err := os.Stat(out); err == nil {
			t.Fatalf("%s was written to disk", path)
		}
	}
}
