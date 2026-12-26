package main

// Native file pickers and file drops for the window (logos, photos, cachets,
// signatures, template images, .docx imports, documents to sign, employee
// documents).
//
// The window asks Go for a file instead of clicking a hidden
// <input type="file">: Wails opens the OS dialog (NSOpenPanel on macOS, the
// common item dialog on Windows) with extension filters, so Windows never
// filters on the registry's MIME types (image-file.ts), and Go reads the file
// the user picked. A dropped file arrives the same way: Wails gives Go the
// paths (OnFileDrop), the window only asks for « the files just dropped ».
// No method here takes a path from the window or from MCP (mcpExcluded), so
// they cannot be used to read an arbitrary file.

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// PickedFile is one file chosen in the dialog or dropped on the window.
type PickedFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	// Mime is read from the file's first bytes ("" when the format is not one
	// the picker accepts); the window keeps its own checks and messages.
	Mime string `json:"mime"`
	// Content is the whole file in base64, empty when TooLarge.
	Content string `json:"content"`
	// TooLarge: above the picker's limit; Head holds the first bytes (base64)
	// so the window can still name the format in its message.
	TooLarge bool   `json:"tooLarge"`
	Head     string `json:"head"`
}

type pickKind struct {
	filters  []runtime.FileFilter
	maxBytes int64
	sniff    func([]byte, string) string
}

const pickHeadBytes = 512

var (
	errPickUnknownKind = errors.New("type de fichier à choisir inconnu")
	errPickDialog      = errors.New("le sélecteur de fichiers n’a pas pu s’ouvrir")
	errPickRead        = errors.New("lecture du fichier impossible")
)

const (
	patternImages   = "*.png;*.jpg;*.jpeg;*.jpe;*.jfif"
	patternImagesUp = "*.PNG;*.JPG;*.JPEG"
)

// pickKinds: the dialog filter and the size limit of each picker. The limits
// are the hard ceiling read into memory; each screen keeps its own (lower)
// limit and message (picture.tsx, letterhead-assets.tsx, …).
var pickKinds = map[string]pickKind{
	// PNG / JPEG: logo, photo, cachet, signatures, template images.
	"image": {
		filters:  []runtime.FileFilter{{DisplayName: "Images PNG ou JPEG", Pattern: patternImages + ";" + patternImagesUp}},
		maxBytes: 10 << 20,
		sniff:    sniffImage(false),
	},
	// Same, with SVG (letterhead logo, header/footer images).
	"image-svg": {
		filters:  []runtime.FileFilter{{DisplayName: "Images PNG, JPEG ou SVG", Pattern: patternImages + ";*.svg;" + patternImagesUp + ";*.SVG"}},
		maxBytes: 10 << 20,
		sniff:    sniffImage(true),
	},
	// Photos and scans the browser can draw (signature from a picture).
	"photo": {
		filters:  []runtime.FileFilter{{DisplayName: "Images", Pattern: patternImages + ";*.webp;*.gif;*.bmp;" + patternImagesUp}},
		maxBytes: 25 << 20,
		sniff:    sniffPhoto,
	},
	// Employee documents: PDF, JPEG, PNG, HEIC (store.SniffEmployeeDocument).
	"document": {
		filters:  []runtime.FileFilter{{DisplayName: "Documents PDF ou images", Pattern: "*.pdf;*.jpg;*.jpeg;*.jpe;*.jfif;*.png;*.heic;*.heif;*.PDF;*.JPG;*.JPEG;*.PNG;*.HEIC"}},
		maxBytes: store.MaxEmployeeDocumentBytes,
		sniff:    func(data []byte, _ string) string { return store.SniffEmployeeDocument(data) },
	},
	// Word document imported as a template.
	"docx": {
		filters:  []runtime.FileFilter{{DisplayName: "Document Word (*.docx)", Pattern: "*.docx;*.DOCX"}},
		maxBytes: 25 << 20,
		sniff:    sniffDocx,
	},
	// Document to sign: PDF, Word or a picture.
	"sign-document": {
		filters:  []runtime.FileFilter{{DisplayName: "PDF, Word ou image", Pattern: "*.pdf;*.docx;" + patternImages + ";*.webp;*.gif;*.bmp;*.PDF;*.DOCX;" + patternImagesUp}},
		maxBytes: 50 << 20,
		sniff: func(data []byte, name string) string {
			if bytes.HasPrefix(data, []byte("%PDF-")) {
				return "application/pdf"
			}
			if mime := sniffDocx(data, name); mime != "" {
				return mime
			}
			return sniffPhoto(data, name)
		},
	},
}

func sniffImage(svg bool) func([]byte, string) string {
	return func(data []byte, name string) string {
		switch {
		case len(data) >= 8 && bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}):
			return "image/png"
		case len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff:
			return "image/jpeg"
		}
		if svg {
			text := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(string(data), "\ufeff")))
			if strings.HasSuffix(strings.ToLower(name), ".svg") || strings.HasPrefix(text, "<svg") || (strings.HasPrefix(text, "<?xml") && strings.Contains(text, "<svg")) {
				return "image/svg+xml"
			}
		}
		return ""
	}
}

func sniffPhoto(data []byte, name string) string {
	if mime := sniffImage(false)(data, name); mime != "" {
		return mime
	}
	switch {
	case len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp"
	case bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")):
		return "image/gif"
	case len(data) >= 2 && data[0] == 'B' && data[1] == 'M':
		return "image/bmp"
	}
	return ""
}

func sniffDocx(data []byte, name string) string {
	if bytes.HasPrefix(data, []byte("PK\x03\x04")) && strings.HasSuffix(strings.ToLower(name), ".docx") {
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	}
	return ""
}

// readPickedFile reads a file chosen by the user, at most kind.maxBytes.
func readPickedFile(path string, kind pickKind) (PickedFile, error) {
	file, err := os.Open(path)
	if err != nil {
		return PickedFile{}, errPickRead
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.IsDir() {
		return PickedFile{}, errPickRead
	}
	picked := PickedFile{Name: filepath.Base(path), Size: info.Size()}
	if info.Size() > kind.maxBytes {
		head := make([]byte, pickHeadBytes)
		n, _ := io.ReadFull(file, head)
		picked.TooLarge = true
		picked.Head = base64.StdEncoding.EncodeToString(head[:n])
		picked.Mime = kind.sniff(head[:n], picked.Name)
		return picked, nil
	}
	data, err := io.ReadAll(io.LimitReader(file, kind.maxBytes+1))
	if err != nil {
		return PickedFile{}, errPickRead
	}
	if int64(len(data)) > kind.maxBytes { // grew while reading
		picked.TooLarge = true
		picked.Size = int64(len(data))
		picked.Head = base64.StdEncoding.EncodeToString(data[:min(len(data), pickHeadBytes)])
		picked.Mime = kind.sniff(data, picked.Name)
		return picked, nil
	}
	picked.Size = int64(len(data))
	picked.Mime = kind.sniff(data, picked.Name)
	picked.Content = base64.StdEncoding.EncodeToString(data)
	return picked, nil
}

func readPickedFiles(paths []string, kind pickKind) ([]PickedFile, error) {
	out := make([]PickedFile, 0, len(paths))
	for _, path := range paths {
		if strings.TrimSpace(path) == "" {
			continue
		}
		picked, err := readPickedFile(path, kind)
		if err != nil {
			return out, err
		}
		out = append(out, picked)
	}
	return out, nil
}

// PickFiles opens the OS file dialog for one kind of file ("image",
// "image-svg", "photo", "document", "docx", "sign-document") and returns the
// chosen files. Cancel returns an empty list and no error.
func (app *App) PickFiles(kind string, multiple bool) ([]PickedFile, error) {
	if _, err := app.requireAuthenticated(); err != nil {
		return nil, err
	}
	spec, ok := pickKinds[kind]
	if !ok {
		return nil, errPickUnknownKind
	}
	options := runtime.OpenDialogOptions{Filters: spec.filters}
	var paths []string
	if multiple {
		chosen, err := app.openMultipleFilesDialog(options)
		if err != nil {
			app.logPickError(err)
			return nil, errPickDialog
		}
		paths = chosen
	} else {
		chosen, err := app.openFileDialog(options)
		if err != nil {
			app.logPickError(err)
			return nil, errPickDialog
		}
		if chosen != "" {
			paths = []string{chosen}
		}
	}
	return readPickedFiles(paths, spec)
}

func (app *App) logPickError(err error) {
	if app.ctx != nil {
		runtime.LogWarningf(app.ctx, "file dialog: %v", err)
	}
}

// fileDrops keeps the paths of the last files dropped on the window (Wails
// OnFileDrop) until the window takes them.
type fileDrops struct {
	mu    sync.Mutex
	paths []string
	at    time.Time
	ready chan struct{}
}

var drops = &fileDrops{ready: make(chan struct{}, 1)}

// dropMaxAge: a drop the window did not take within this delay is dropped.
const dropMaxAge = 30 * time.Second

func (d *fileDrops) put(paths []string, now time.Time) {
	d.mu.Lock()
	d.paths = append([]string(nil), paths...)
	d.at = now
	d.mu.Unlock()
	select {
	case d.ready <- struct{}{}:
	default:
	}
}

// take returns the recorded drop when it is the one the window names
// (same paths), waiting up to wait for it: the window's drop callback and
// Go's OnFileDrop listener receive the same event in no fixed order. An
// older drop (outside the zone, not taken) is never handed out instead.
func (d *fileDrops) take(want []string, wait time.Duration, now func() time.Time) []string {
	if len(want) == 0 {
		return nil
	}
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	for {
		d.mu.Lock()
		paths, at := d.paths, d.at
		match := samePaths(paths, want)
		if match {
			d.paths = nil
		}
		d.mu.Unlock()
		if match {
			if now().Sub(at) > dropMaxAge {
				return nil
			}
			return paths
		}
		select {
		case <-d.ready:
		case <-deadline.C:
			return nil
		}
	}
}

func samePaths(a, b []string) bool {
	if len(a) != len(b) || len(a) == 0 {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// enableFileDrops records the files Wails reports dropped on the window
// (DragAndDrop.EnableFileDrop in main.go).
func enableFileDrops(ctx context.Context) {
	runtime.OnFileDrop(ctx, func(_, _ int, paths []string) {
		if len(paths) > 0 {
			drops.put(paths, time.Now())
		}
	})
}

// TakeDroppedFiles returns the files just dropped on the window, read and
// checked like PickFiles. dropped are the paths the window's drop callback
// received: Go serves them only when they are exactly the drop it recorded
// itself (Wails OnFileDrop), so the window cannot name any other file.
func (app *App) TakeDroppedFiles(kind string, dropped []string) ([]PickedFile, error) {
	if _, err := app.requireAuthenticated(); err != nil {
		return nil, err
	}
	spec, ok := pickKinds[kind]
	if !ok {
		return nil, errPickUnknownKind
	}
	return readPickedFiles(drops.take(dropped, time.Second, time.Now), spec)
}

// openMultipleFilesDialog asks for one or more files in the window's dialog
// (never for an MCP call: PickFiles is kept out of MCP).
func (app *App) openMultipleFilesDialog(options runtime.OpenDialogOptions) ([]string, error) {
	if app.principal != nil {
		return nil, errPickDialog
	}
	return openMultipleFilesDialog(app.ctx, options)
}
