package imgasset

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"strings"
	"testing"
)

// pngHeaderOnly forges a PNG whose IHDR announces w×h pixels and that stops
// right after it: DecodeConfig reads only the header, so huge or zero
// dimensions are tested without allocating anything.
func pngHeaderOnly(w, h uint32) []byte {
	var out bytes.Buffer
	out.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = 8, 6 // 8-bit RGBA
	chunk := append([]byte("IHDR"), ihdr...)
	_ = binary.Write(&out, binary.BigEndian, uint32(len(ihdr)))
	out.Write(chunk)
	_ = binary.Write(&out, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return out.Bytes()
}

// assertFrenchRefusal fails unless err is a non-empty French sentence
// without Go decoder text, containing want.
func assertFrenchRefusal(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("accepted, want a refusal containing %q", want)
	}
	text := err.Error()
	if strings.TrimSpace(text) == "" || !strings.Contains(text, want) {
		t.Fatalf("error = %q, want it to contain %q", text, want)
	}
	for _, english := range []string{"unexpected EOF", "invalid", "unknown format", "not a PNG", "missing", "png:", "jpeg:"} {
		if strings.Contains(text, english) {
			t.Fatalf("error %q leaks decoder text %q", text, english)
		}
	}
}

func TestUploadRefusalsAreClearFrenchSentences(t *testing.T) {
	validPNG := pngOf(t, 40, 40)
	validJPEG := noisyJPEG(t, 40, 40)
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"empty file", nil, "fichier vide"},
		{"text renamed logo.png", []byte("Ceci est un fichier texte, pas une image.\n"), "pas une image PNG ou JPEG valide"},
		{"truncated PNG", validPNG[:len(validPNG)/2], "tronquée"},
		{"truncated JPEG", validJPEG[:len(validJPEG)/2], "tronquée"},
		{"too many bytes", append(append([]byte{}, validPNG...), make([]byte, MaxUploadBytes)...), "trop volumineuse (2 Mo maximum)"},
		{"SVG with a script", []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), "format SVG non pris en charge"},
		{"HEIC photo from an iPhone", append([]byte("\x00\x00\x00\x18ftypheic"), make([]byte, 32)...), "format HEIC non pris en charge"},
		{"WebP", append([]byte("RIFF\x24\x00\x00\x00WEBPVP8 "), make([]byte, 32)...), "format WebP non pris en charge"},
		{"GIF", []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), "format GIF non pris en charge"},
		{"PDF", []byte("%PDF-1.7\n%âãÏÓ\n"), "format PDF non pris en charge"},
		{"zero width", pngHeaderOnly(0, 10), "PNG ou JPEG"},
		{"enormous dimensions", pngHeaderOnly(100_000, 100_000), "trop grande"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := Decode(tc.data, MaxUploadBytes)
			assertFrenchRefusal(t, err, tc.want)
			_, err = SiteLogo(tc.data)
			assertFrenchRefusal(t, err, tc.want)
			_, err = EmployeePhoto(tc.data)
			assertFrenchRefusal(t, err, tc.want)
		})
	}
}

func TestUploadAcceptsPNGAndJPEGByContentNotName(t *testing.T) {
	for name, data := range map[string][]byte{"png": pngOf(t, 30, 20), "jpeg": noisyJPEG(t, 30, 20)} {
		img, kind, err := Decode(data, MaxUploadBytes)
		if err != nil || kind != name || img.Bounds().Dx() != 30 {
			t.Fatalf("%s: kind=%q err=%v", name, kind, err)
		}
	}
	// A JPEG sent as a data URL declared « image/png » is still a JPEG.
	data, err := DecodeUploadMax("data:image/png;base64,"+base64.StdEncoding.EncodeToString(noisyJPEG(t, 8, 8)), MaxUploadBytes)
	if err != nil {
		t.Fatal(err)
	}
	if _, kind, err := Decode(data, MaxUploadBytes); err != nil || kind != "jpeg" {
		t.Fatalf("kind=%q err=%v", kind, err)
	}
}

func TestDecodeUploadMaxRefusesEmptyBadAndOversizedPayloads(t *testing.T) {
	cases := []struct {
		name, content, want string
	}{
		{"empty", "  ", "fichier vide"},
		{"empty data URL", "data:image/png;base64,", "fichier vide"},
		{"not base64", "data:image/png;base64,@@@", "fichier illisible"},
		{"over the cap", base64.StdEncoding.EncodeToString(make([]byte, 1<<20+10)), "trop volumineuse (1 Mo maximum)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := DecodeUploadMax(tc.content, 1<<20)
			assertFrenchRefusal(t, err, tc.want)
		})
	}
}
