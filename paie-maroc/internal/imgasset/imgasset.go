// Package imgasset normalises the small pictures stored with records: a
// site's logo (top-bar site picker) and an employee's photo (fiche salarié).
// Uploads are PNG or JPEG of at most 2 MB; they are decoded (never trusted),
// turned upright (JPEG EXIF orientation), centre-cropped to a square, scaled
// down and re-encoded, so what is stored, synced and backed up is always a
// small image of a known type. Stored values are base64 without data: prefix.
package imgasset

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"strings"

	xdraw "golang.org/x/image/draw"
)

const (
	// MaxUploadBytes is the largest accepted upload (before normalisation).
	MaxUploadBytes = 2 << 20
	// LogoSide / PhotoSide / ThumbSide are the stored square sizes.
	LogoSide  = 128
	PhotoSide = 256
	ThumbSide = 64
	// MaxLogoBytes / MaxPhotoBytes / MaxThumbBytes cap the stored image (well
	// under the relay's per-change limit, base64 included).
	MaxLogoBytes  = 80 << 10 // an incompressible 128 px RGBA PNG is ~65 KB
	MaxPhotoBytes = 64 << 10
	MaxThumbBytes = 12 << 10
	maxPixels     = 40_000_000
)

// DecodeUpload accepts raw base64 or a data: URL and returns the bytes.
func DecodeUpload(content string) ([]byte, error) {
	content = strings.TrimSpace(content)
	if comma := strings.Index(content, ","); strings.HasPrefix(content, "data:") && comma > 0 {
		content = content[comma+1:]
	}
	if base64.StdEncoding.DecodedLen(len(content)) > MaxUploadBytes+3 {
		return nil, fmt.Errorf("image trop volumineuse (%d Mo maximum)", MaxUploadBytes>>20)
	}
	data, err := base64.StdEncoding.DecodeString(content)
	if err != nil {
		return nil, errors.New("fichier illisible")
	}
	return data, nil
}

// SiteLogo normalises a logo upload: a 128 px square PNG (transparency kept).
func SiteLogo(data []byte) ([]byte, error) {
	img, err := squareFromUpload(data, LogoSide)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, img); err != nil {
		return nil, err
	}
	if out.Len() > MaxLogoBytes {
		return nil, errors.New("logo trop détaillé : utilisez une image plus simple")
	}
	return out.Bytes(), nil
}

// EmployeePhoto normalises a photo upload: a 256 px square JPEG.
func EmployeePhoto(data []byte) ([]byte, error) {
	img, err := squareFromUpload(data, PhotoSide)
	if err != nil {
		return nil, err
	}
	return encodeJPEG(img, MaxPhotoBytes)
}

// Thumb derives the 64 px list thumbnail from a stored photo (JPEG bytes).
func Thumb(photo []byte) ([]byte, error) {
	source, err := jpeg.Decode(bytes.NewReader(photo))
	if err != nil {
		return nil, errors.New("photo illisible")
	}
	return encodeJPEG(scaleSquare(source, ThumbSide), MaxThumbBytes)
}

// ValidateLogo checks a stored logo (base64 PNG square ≤ 128 px; "" = none).
func ValidateLogo(b64 string) error {
	return validateStored(b64, "png", LogoSide, MaxLogoBytes, "logo du site")
}

// ValidatePhoto checks a stored photo (base64 JPEG square ≤ 256 px; "" = none).
func ValidatePhoto(b64 string) error {
	return validateStored(b64, "jpeg", PhotoSide, MaxPhotoBytes, "photo")
}

func validateStored(b64, format string, side, maxBytes int, label string) error {
	if b64 == "" {
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return fmt.Errorf("%s illisible", label)
	}
	if len(data) > maxBytes {
		return fmt.Errorf("%s trop volumineux", label)
	}
	config, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || kind != format {
		return fmt.Errorf("%s : image %s attendue", label, strings.ToUpper(format))
	}
	if config.Width != config.Height || config.Width < 1 || config.Width > side {
		return fmt.Errorf("%s : image carrée de %d px au plus attendue", label, side)
	}
	return nil
}

func squareFromUpload(data []byte, side int) (image.Image, error) {
	if len(data) == 0 {
		return nil, errors.New("fichier vide")
	}
	if len(data) > MaxUploadBytes {
		return nil, fmt.Errorf("image trop volumineuse (%d Mo maximum)", MaxUploadBytes>>20)
	}
	config, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (kind != "png" && kind != "jpeg") {
		return nil, errors.New("format d'image non reconnu (PNG ou JPEG)")
	}
	if config.Width < 1 || config.Height < 1 || config.Width*config.Height > maxPixels {
		return nil, errors.New("image trop grande")
	}
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("lecture de l'image: %w", err)
	}
	square := scaleSquare(source, side)
	if kind == "jpeg" {
		// A centred square crop commutes with the EXIF rotations and flips:
		// turn the small square upright rather than the full-size picture.
		return orient(square, jpegOrientation(data)), nil
	}
	return square, nil
}

// scaleSquare centre-crops to a square and scales it down to side (never up).
func scaleSquare(source image.Image, side int) *image.NRGBA {
	bounds := source.Bounds()
	edge := min(bounds.Dx(), bounds.Dy())
	crop := image.Rect(0, 0, edge, edge).Add(image.Pt(bounds.Min.X+(bounds.Dx()-edge)/2, bounds.Min.Y+(bounds.Dy()-edge)/2))
	size := min(edge, side)
	target := image.NewNRGBA(image.Rect(0, 0, size, size))
	if size == edge {
		draw.Draw(target, target.Bounds(), source, crop.Min, draw.Src)
	} else {
		xdraw.CatmullRom.Scale(target, target.Bounds(), source, crop, draw.Src, nil)
	}
	return target
}

// encodeJPEG flattens transparency on white and lowers the quality until the
// result fits maxBytes.
func encodeJPEG(img image.Image, maxBytes int) ([]byte, error) {
	flat := image.NewRGBA(img.Bounds())
	draw.Draw(flat, flat.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), img, img.Bounds().Min, draw.Over)
	for quality := 86; quality >= 40; quality -= 8 {
		var out bytes.Buffer
		if err := jpeg.Encode(&out, flat, &jpeg.Options{Quality: quality}); err != nil {
			return nil, err
		}
		if out.Len() <= maxBytes {
			return out.Bytes(), nil
		}
	}
	return nil, errors.New("image trop détaillée : utilisez une image plus simple")
}

// jpegOrientation reads the EXIF orientation (1–8) of a JPEG; 1 when absent.
func jpegOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	for i := 2; i+4 <= len(data); {
		if data[i] != 0xFF {
			return 1
		}
		marker := data[i+1]
		if marker == 0xDA || marker == 0xD9 { // start of scan / end: no EXIF before
			return 1
		}
		length := int(data[i+2])<<8 | int(data[i+3])
		if length < 2 || i+2+length > len(data) {
			return 1
		}
		segment := data[i+4 : i+2+length]
		if marker == 0xE1 && len(segment) > 14 && string(segment[:6]) == "Exif\x00\x00" {
			return exifOrientation(segment[6:])
		}
		i += 2 + length
	}
	return 1
}

func exifOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var u16 func([]byte) int
	var u32 func([]byte) int
	switch string(tiff[:2]) {
	case "II":
		u16 = func(b []byte) int { return int(b[0]) | int(b[1])<<8 }
		u32 = func(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 | int(b[3])<<24 }
	case "MM":
		u16 = func(b []byte) int { return int(b[1]) | int(b[0])<<8 }
		u32 = func(b []byte) int { return int(b[3]) | int(b[2])<<8 | int(b[1])<<16 | int(b[0])<<24 }
	default:
		return 1
	}
	ifd := u32(tiff[4:8])
	if ifd < 8 || ifd+2 > len(tiff) {
		return 1
	}
	count := u16(tiff[ifd : ifd+2])
	for n := 0; n < count; n++ {
		entry := ifd + 2 + n*12
		if entry+12 > len(tiff) {
			return 1
		}
		if u16(tiff[entry:entry+2]) == 0x0112 {
			if value := u16(tiff[entry+8 : entry+10]); value >= 1 && value <= 8 {
				return value
			}
			return 1
		}
	}
	return 1
}

// orient applies an EXIF orientation so the image is upright.
func orient(source image.Image, orientation int) image.Image {
	if orientation <= 1 || orientation > 8 {
		return source
	}
	bounds := source.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	swap := orientation >= 5
	dw, dh := w, h
	if swap {
		dw, dh = h, w
	}
	out := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch orientation {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			out.Set(dx, dy, source.At(bounds.Min.X+x, bounds.Min.Y+y))
		}
	}
	return out
}
