package hrdocs

import (
	"encoding/base64"
	"strings"
	"testing"
)

// Every document picture (letterhead logo, stamp, signature, header/footer
// image) goes through the shared imgasset checks: content sniffed, French
// refusals, never a Go decoder message.
func TestDocumentPictureUploadsRefuseBadFilesInFrench(t *testing.T) {
	scan := inkOnPaper(t, false)
	photo := inkOnPaper(t, true)
	normalizers := map[string]func([]byte) ([]byte, error){
		"logo": NormalizeLogo, "cachet": NormalizeStamp, "signature": NormalizeSignature, "frame image": NormalizeFrameImage,
	}
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"empty file", nil, "fichier vide"},
		{"text renamed .png", []byte("pas une image"), "pas une image PNG ou JPEG valide"},
		{"truncated PNG", scan[:len(scan)/3], "tronquée"},
		{"truncated JPEG", photo[:len(photo)/3], "tronquée"},
		{"SVG sent without rasterising", []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`), "format SVG non pris en charge"},
		{"HEIC", append([]byte("\x00\x00\x00\x18ftypheic"), make([]byte, 16)...), "format HEIC non pris en charge"},
	}
	for kind, normalize := range normalizers {
		for _, tc := range cases {
			_, err := normalize(tc.data)
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "EOF") {
				t.Errorf("%s / %s: err = %v, want %q", kind, tc.name, err, tc.want)
			}
		}
		if _, err := normalize(scan); err != nil {
			t.Errorf("%s: valid PNG refused: %v", kind, err)
		}
	}
	if _, err := NormalizeFrameImage(make([]byte, MaxFrameUploadBytes+1)); err == nil || !strings.Contains(err.Error(), "6 Mo") {
		t.Errorf("oversized frame image: %v", err)
	}
}

// A file renamed to .png and pasted into a template is dropped by the
// sanitiser instead of reaching the PDF writer; a real JPEG declared as PNG
// keeps its real type.
func TestTemplateImagesMustReallyBePNGOrJPEG(t *testing.T) {
	fake := base64.StdEncoding.EncodeToString([]byte("texte renommé en image"))
	if got := SanitizeHTML(`<p>a</p><img src="data:image/png;base64,` + fake + `">`); strings.Contains(got, "<img") {
		t.Fatalf("fake image kept: %s", got)
	}
	jpegB64 := base64.StdEncoding.EncodeToString(inkOnPaper(t, true))
	got := SanitizeHTML(`<img src="data:image/png;base64,` + jpegB64 + `">`)
	if !strings.Contains(got, `src="data:image/jpeg;base64,`) {
		t.Fatalf("real JPEG declared as PNG: %s", got[:min(len(got), 80)])
	}
}
