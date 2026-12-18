package imgasset

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand"
	"strings"
	"testing"
)

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.NRGBA{uint8(x), uint8(y), 120, 255})
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func noisyJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	random := rand.New(rand.NewSource(1))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	random.Read(img.Pix)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestSiteLogoIsSmallSquarePNG(t *testing.T) {
	logo, err := SiteLogo(pngOf(t, 600, 300))
	if err != nil {
		t.Fatal(err)
	}
	config, kind, err := image.DecodeConfig(bytes.NewReader(logo))
	if err != nil || kind != "png" || config.Width != LogoSide || config.Height != LogoSide {
		t.Fatalf("logo = %s %dx%d / %v", kind, config.Width, config.Height, err)
	}
	if err := ValidateLogo(base64.StdEncoding.EncodeToString(logo)); err != nil {
		t.Fatal(err)
	}
	// A small image is cropped square but never scaled up.
	small, err := SiteLogo(pngOf(t, 40, 30))
	if err != nil {
		t.Fatal(err)
	}
	if config, _, _ := image.DecodeConfig(bytes.NewReader(small)); config.Width != 30 || config.Height != 30 {
		t.Fatalf("small logo = %dx%d", config.Width, config.Height)
	}
}

func TestEmployeePhotoWorstCaseFitsTheRelay(t *testing.T) {
	// Pure noise at the stored size (no smoothing by the downscale) is the
	// worst case for JPEG: the quality steps down until it fits.
	if photo, err := EmployeePhoto(noisyJPEG(t, PhotoSide, PhotoSide)); err != nil || len(photo) > MaxPhotoBytes {
		t.Fatalf("noise photo %d bytes / %v", len(photo), err)
	}
	photo, err := EmployeePhoto(noisyJPEG(t, 600, 800)) // under the 2 Mo upload cap, still downscaled
	if err != nil {
		t.Fatal(err)
	}
	if len(photo) > MaxPhotoBytes {
		t.Fatalf("photo %d bytes", len(photo))
	}
	config, kind, _ := image.DecodeConfig(bytes.NewReader(photo))
	if kind != "jpeg" || config.Width != PhotoSide || config.Height != PhotoSide {
		t.Fatalf("photo = %s %dx%d", kind, config.Width, config.Height)
	}
	if err := ValidatePhoto(base64.StdEncoding.EncodeToString(photo)); err != nil {
		t.Fatal(err)
	}
	thumb, err := Thumb(photo)
	if err != nil || len(thumb) > MaxThumbBytes {
		t.Fatalf("thumb %d bytes / %v", len(thumb), err)
	}
	// Base64 of the photo stays far below the relay's 160 KB per change.
	if base64.StdEncoding.EncodedLen(len(photo)) > 100<<10 {
		t.Fatal("photo too large for a relay change")
	}
}

func TestUploadsAreRejected(t *testing.T) {
	cases := map[string][]byte{
		"vide":            nil,
		"non reconnu":     []byte("GIF89a not really"),
		"volumineuse":     make([]byte, MaxUploadBytes+1),
		"non reconnu svg": []byte("<svg xmlns='http://www.w3.org/2000/svg'/>"),
	}
	for want, data := range cases {
		if _, err := EmployeePhoto(data); err == nil || !strings.Contains(err.Error(), strings.Fields(want)[0]) {
			t.Errorf("%q: err = %v", want, err)
		}
	}
	if _, err := DecodeUpload("data:image/png;base64,@@@"); err == nil {
		t.Error("bad base64 accepted")
	}
	if data, err := DecodeUpload("data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("ok"))); err != nil || string(data) != "ok" {
		t.Errorf("data URL = %q / %v", data, err)
	}
}

func TestStoredValuesAreChecked(t *testing.T) {
	photo, _ := EmployeePhoto(pngOf(t, 300, 300))
	logo, _ := SiteLogo(pngOf(t, 300, 300))
	b64 := base64.StdEncoding.EncodeToString
	if ValidateLogo(b64(photo)) == nil {
		t.Error("JPEG accepted as logo")
	}
	if ValidatePhoto(b64(logo)) == nil {
		t.Error("PNG accepted as photo")
	}
	if ValidatePhoto(b64(pngOf(t, 10, 20))) == nil || ValidatePhoto("%%%") == nil {
		t.Error("bad photo accepted")
	}
	big, _ := SiteLogo(pngOf(t, 128, 128))
	if ValidatePhoto("") != nil || ValidateLogo(b64(big)) != nil {
		t.Error("valid values refused")
	}
	if ValidatePhoto(b64(noisyJPEG(t, 300, 300))) == nil {
		t.Error("oversized photo accepted")
	}
}

// A portrait photo taken sideways (EXIF orientation 6) comes out upright.
func TestJPEGOrientationIsApplied(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			c := color.RGBA{255, 255, 255, 255}
			if x < 32 { // left half black
				c = color.RGBA{0, 0, 0, 255}
			}
			img.Set(x, y, c)
		}
	}
	var raw bytes.Buffer
	if err := jpeg.Encode(&raw, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	// APP1 Exif, little endian, one IFD entry: Orientation (0x0112) = 6.
	tiff := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 0x01, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0}
	payload := append([]byte("Exif\x00\x00"), tiff...)
	segment := append([]byte{0xFF, 0xE1, byte((len(payload) + 2) >> 8), byte(len(payload) + 2)}, payload...)
	data := append(append([]byte{0xFF, 0xD8}, segment...), raw.Bytes()[2:]...)
	if got := jpegOrientation(data); got != 6 {
		t.Fatalf("orientation = %d", got)
	}
	photo, err := EmployeePhoto(data)
	if err != nil {
		t.Fatal(err)
	}
	out, err := jpeg.Decode(bytes.NewReader(photo))
	if err != nil {
		t.Fatal(err)
	}
	// Rotated 90° clockwise: the black half is now on top.
	top, _, _, _ := out.At(32, 8).RGBA()
	bottom, _, _, _ := out.At(32, 56).RGBA()
	if top > 0x4000 || bottom < 0xC000 {
		t.Fatalf("not upright: top %x bottom %x", top, bottom)
	}
}
