package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var (
	pngHead  = []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0}
	jpegHead = []byte{0xff, 0xd8, 0xff, 0xe0, 0, 0}
)

func writeTemp(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadPickedFileSniffsBytesNotName(t *testing.T) {
	// A PNG saved as .jpg (Windows often reports the wrong type): the bytes decide.
	path := writeTemp(t, "logo.jpg", pngHead)
	got, err := readPickedFile(path, pickKinds["image"])
	if err != nil {
		t.Fatal(err)
	}
	if got.Mime != "image/png" || got.Name != "logo.jpg" || got.Size != int64(len(pngHead)) || got.TooLarge {
		t.Fatalf("got %+v", got)
	}
	if data, _ := base64.StdEncoding.DecodeString(got.Content); string(data) != string(pngHead) {
		t.Fatalf("content not returned whole")
	}
	// Unknown bytes: content still returned (the window names the problem), no MIME.
	path = writeTemp(t, "notes.png", []byte("hello"))
	got, err = readPickedFile(path, pickKinds["image"])
	if err != nil || got.Mime != "" || got.Content == "" {
		t.Fatalf("got %+v %v", got, err)
	}
}

func TestReadPickedFileTooLargeKeepsOnlyTheHead(t *testing.T) {
	kind := pickKinds["image"]
	kind.maxBytes = 64
	big := append(append([]byte{}, jpegHead...), make([]byte, 4096)...)
	got, err := readPickedFile(writeTemp(t, "scan.jpeg", big), kind)
	if err != nil {
		t.Fatal(err)
	}
	if !got.TooLarge || got.Content != "" || got.Size != int64(len(big)) || got.Mime != "image/jpeg" {
		t.Fatalf("got %+v", got)
	}
	head, _ := base64.StdEncoding.DecodeString(got.Head)
	if len(head) != pickHeadBytes || head[0] != 0xff {
		t.Fatalf("head %d bytes", len(head))
	}
}

func TestReadPickedFileErrorsAreFrench(t *testing.T) {
	if _, err := readPickedFile(filepath.Join(t.TempDir(), "absent.png"), pickKinds["image"]); err != errPickRead {
		t.Fatalf("missing file: %v", err)
	}
	if _, err := readPickedFile(t.TempDir(), pickKinds["image"]); err != errPickRead {
		t.Fatalf("directory: %v", err)
	}
}

func TestPickKindsSniff(t *testing.T) {
	cases := []struct {
		kind, name string
		data       []byte
		want       string
	}{
		{"image-svg", "a.svg", []byte("\ufeff<svg xmlns='x'/>"), "image/svg+xml"},
		{"image", "a.svg", []byte("<svg/>"), ""},
		{"document", "a.pdf", []byte("%PDF-1.7"), "application/pdf"},
		{"document", "a.heic", []byte("\x00\x00\x00\x18ftypheic"), "image/heic"},
		{"document", "a.docx", []byte("PK\x03\x04"), ""},
		{"docx", "Modèle.DOCX", []byte("PK\x03\x04rest"), "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
		{"docx", "archive.zip", []byte("PK\x03\x04rest"), ""},
		{"photo", "a.webp", []byte("RIFF\x00\x00\x00\x00WEBPVP8 "), "image/webp"},
		{"sign-document", "a.pdf", []byte("%PDF-1.4"), "application/pdf"},
		{"sign-document", "a.png", pngHead, "image/png"},
	}
	for _, c := range cases {
		if got := pickKinds[c.kind].sniff(c.data, c.name); got != c.want {
			t.Errorf("%s %s: got %q want %q", c.kind, c.name, got, c.want)
		}
	}
	// Every kind filters on extensions only (Windows ignores registry MIME types).
	for name, kind := range pickKinds {
		for _, f := range kind.filters {
			if strings.Contains(f.Pattern, "/") || !strings.HasPrefix(f.Pattern, "*.") {
				t.Errorf("%s: pattern %q", name, f.Pattern)
			}
		}
	}
}

func TestPickFilesUnknownKindAndAuth(t *testing.T) {
	app := &App{appCore: &appCore{}}
	if _, err := app.PickFiles("image", false); err == nil {
		t.Fatal("PickFiles must require a session")
	}
	if _, err := app.TakeDroppedFiles("image", []string{"/x.png"}); err == nil {
		t.Fatal("TakeDroppedFiles must require a session")
	}
}

func TestFileDropsServeOnlyTheNamedDrop(t *testing.T) {
	d := &fileDrops{ready: make(chan struct{}, 1)}
	now := time.Now()
	clock := func() time.Time { return now }
	if got := d.take([]string{"/a.pdf"}, 10*time.Millisecond, clock); got != nil {
		t.Fatalf("nothing dropped yet: %v", got)
	}
	// The window's callback may ask before Go's listener stored the paths.
	go func() {
		time.Sleep(20 * time.Millisecond)
		d.put([]string{"/a.pdf", "/b.png"}, now)
	}()
	if got := d.take([]string{"/a.pdf", "/b.png"}, time.Second, clock); len(got) != 2 || got[0] != "/a.pdf" {
		t.Fatalf("got %v", got)
	}
	if got := d.take([]string{"/a.pdf", "/b.png"}, 10*time.Millisecond, clock); got != nil {
		t.Fatalf("a drop is taken once: %v", got)
	}
	// A path the window names but Go did not record is refused (no arbitrary read).
	d.put([]string{"/outside-zone.pdf"}, now)
	if got := d.take([]string{"/etc/passwd"}, 10*time.Millisecond, clock); got != nil {
		t.Fatalf("served a path Go never recorded: %v", got)
	}
	// An older drop left pending (dropped outside the zone) is not handed out
	// for a newer drop; the newer one is served once Go records it.
	go func() {
		time.Sleep(20 * time.Millisecond)
		d.put([]string{"/new.pdf"}, now)
	}()
	if got := d.take([]string{"/new.pdf"}, time.Second, clock); len(got) != 1 || got[0] != "/new.pdf" {
		t.Fatalf("got %v", got)
	}
	// A drop nobody took for long is not served.
	d.put([]string{"/old.pdf"}, now.Add(-time.Minute))
	if got := d.take([]string{"/old.pdf"}, 10*time.Millisecond, clock); got != nil {
		t.Fatalf("stale drop returned: %v", got)
	}
}
