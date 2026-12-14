// Command fetchpostgres downloads the pinned PostgreSQL binaries (zonky
// embedded-postgres-binaries from Maven Central), checks their SHA-256 and
// writes the inner .txz under the name the app looks for.
//
//	go run ./scripts/fetchpostgres -platform windows-amd64 -out build/postgres
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const version = "17.12.0"

type artifact struct {
	maven, sha256, inner, output string
}

// Pinned SHA-256 of each Maven jar for PostgreSQL 17.12.0.
var artifacts = map[string]artifact{
	"windows-amd64": {"windows-amd64", "bebadbe868ed53adb1c12033a381e41005915205ea9fedaa2349f5467fa7016b", "postgres-windows-x86_64.txz", "postgres-windows-x86_64.txz"},
	// The darwin archives contain universal (x86_64 + arm64) binaries.
	"darwin":      {"darwin-arm64v8", "31fcf0b329fa909e050c1bc615bdb0fd6180add1043c2612f5acd5a086449c0b", "postgres-darwin-arm_64.txz", "postgres-darwin.txz"},
	"linux-amd64": {"linux-amd64", "7a8951dc117490f2d4161600836c8b1055306aff86e0a472aad55457651e5cbd", "postgres-linux-x86_64.txz", "postgres-linux-x86_64.txz"},
}

func main() {
	platform := flag.String("platform", defaultPlatform(), "windows-amd64, darwin ou linux-amd64")
	out := flag.String("out", "build/postgres", "dossier de sortie")
	flag.Parse()
	if err := fetch(*platform, *out); err != nil {
		fmt.Fprintln(os.Stderr, "fetchpostgres:", err)
		os.Exit(1)
	}
}

func defaultPlatform() string {
	if runtime.GOOS == "darwin" {
		return "darwin"
	}
	return runtime.GOOS + "-" + runtime.GOARCH
}

func fetch(platform, out string) error {
	item, ok := artifacts[platform]
	if !ok {
		return fmt.Errorf("plateforme inconnue %q", platform)
	}
	target := filepath.Join(out, item.output)
	if _, err := os.Stat(target); err == nil {
		fmt.Println(target, "(déjà présent)")
		return nil
	}
	name := fmt.Sprintf("embedded-postgres-binaries-%s-%s.jar", item.maven, version)
	// Radex mirror first (Maven Central rate-limits CI runners with HTTP 429),
	// then Maven Central. Either way the pinned SHA-256 below is enforced.
	var jar []byte
	var err error
	for _, url := range []string{
		"https://paie-dl.radex.ma/deps/postgres/" + name,
		fmt.Sprintf("https://repo1.maven.org/maven2/io/zonky/test/postgres/embedded-postgres-binaries-%s/%s/%s", item.maven, version, name),
	} {
		if jar, err = download(url); err == nil {
			break
		}
		fmt.Fprintln(os.Stderr, "fetchpostgres:", err)
	}
	if err != nil {
		return err
	}
	sum := sha256.Sum256(jar)
	if got := hex.EncodeToString(sum[:]); !strings.EqualFold(got, item.sha256) {
		return fmt.Errorf("SHA-256 inattendu pour %s: %s", item.maven, got)
	}
	reader, err := zip.NewReader(bytes.NewReader(jar), int64(len(jar)))
	if err != nil {
		return err
	}
	for _, file := range reader.File {
		if file.Name != item.inner {
			continue
		}
		source, err := file.Open()
		if err != nil {
			return err
		}
		defer source.Close()
		if err := os.MkdirAll(out, 0o755); err != nil {
			return err
		}
		tmp := target + ".partial"
		destination, err := os.Create(tmp)
		if err != nil {
			return err
		}
		if _, err := io.Copy(destination, source); err != nil {
			destination.Close()
			return err
		}
		if err := destination.Close(); err != nil {
			return err
		}
		fmt.Println(target)
		return os.Rename(tmp, target)
	}
	return fmt.Errorf("%s absent du jar", item.inner)
}

// download retries transient failures (Maven Central answers 429 to busy CI
// runners), honouring Retry-After when present.
func download(url string) ([]byte, error) {
	client := &http.Client{Timeout: 10 * time.Minute}
	wait := 15 * time.Second
	var last error
	for attempt := 1; attempt <= 6; attempt++ {
		response, err := client.Get(url)
		if err == nil {
			if response.StatusCode == http.StatusOK {
				body, readErr := io.ReadAll(io.LimitReader(response.Body, 200<<20))
				response.Body.Close()
				if readErr == nil {
					return body, nil
				}
				err = readErr
			} else {
				err = fmt.Errorf("%s: HTTP %d", url, response.StatusCode)
				if seconds, convErr := strconv.Atoi(response.Header.Get("Retry-After")); convErr == nil && seconds > 0 && seconds <= 300 {
					wait = time.Duration(seconds) * time.Second
				}
				permanent := response.StatusCode == http.StatusNotFound
				response.Body.Close()
				if permanent {
					return nil, err
				}
			}
		}
		last = err
		if attempt < 6 {
			fmt.Fprintf(os.Stderr, "fetchpostgres: %v (essai %d/6, nouvel essai dans %s)\n", err, attempt, wait)
			time.Sleep(wait)
			wait *= 2
			if wait > 2*time.Minute {
				wait = 2 * time.Minute
			}
		}
	}
	return nil, last
}
