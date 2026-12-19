package imgasset

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"strings"
)

// Shared upload checks for every picture the app accepts (site logo,
// employee photo, letterhead logo, stamp, signature, header/footer image):
// the content is sniffed, never the file name or the MIME type the UI sent,
// and every refusal is a French sentence (no Go decoder text).

// DecodeUploadMax accepts raw base64 or a data: URL of at most maxBytes once
// decoded and returns the bytes.
func DecodeUploadMax(content string, maxBytes int) ([]byte, error) {
	content = strings.TrimSpace(content)
	if comma := strings.Index(content, ","); strings.HasPrefix(content, "data:") && comma > 0 {
		content = content[comma+1:]
	}
	if content == "" {
		return nil, errors.New("fichier vide")
	}
	if base64.StdEncoding.DecodedLen(len(content)) > maxBytes+3 {
		return nil, tooLarge(maxBytes)
	}
	data, err := base64.StdEncoding.DecodeString(content)
	if err != nil {
		return nil, errors.New("fichier illisible")
	}
	return data, nil
}

// Decode checks an upload (not empty, at most maxBytes, PNG or JPEG by
// content, sane dimensions) and decodes it. kind is "png" or "jpeg".
func Decode(data []byte, maxBytes int) (image.Image, string, error) {
	if len(data) == 0 {
		return nil, "", errors.New("fichier vide")
	}
	if len(data) > maxBytes {
		return nil, "", tooLarge(maxBytes)
	}
	if name := unsupportedFormat(data); name != "" {
		return nil, "", fmt.Errorf("format %s non pris en charge : enregistrez l'image en PNG ou JPEG", name)
	}
	config, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (kind != "png" && kind != "jpeg") {
		return nil, "", errors.New("format d'image non reconnu : le fichier n'est pas une image PNG ou JPEG valide")
	}
	if config.Width < 1 || config.Height < 1 {
		return nil, "", errors.New("image vide (0 pixel)")
	}
	if int64(config.Width)*int64(config.Height) > maxPixels {
		return nil, "", errors.New("image trop grande (40 mégapixels maximum)")
	}
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", errors.New("image illisible ou tronquée : le fichier est peut-être endommagé")
	}
	return source, kind, nil
}

func tooLarge(maxBytes int) error {
	return fmt.Errorf("image trop volumineuse (%d Mo maximum)", max(1, maxBytes>>20))
}

// unsupportedFormat names a recognisable image or document format the app
// does not accept, so the refusal says what the file is ("" = not one of them).
func unsupportedFormat(data []byte) string {
	head := data[:min(len(data), 512)]
	trimmed := bytes.TrimLeft(bytes.TrimPrefix(head, []byte("\xEF\xBB\xBF")), " \t\r\n")
	lower := bytes.ToLower(trimmed)
	switch {
	case bytes.HasPrefix(lower, []byte("<svg")) || (bytes.HasPrefix(lower, []byte("<?xml")) && bytes.Contains(lower, []byte("<svg"))):
		return "SVG"
	case len(head) >= 12 && string(head[4:8]) == "ftyp" && (strings.HasPrefix(string(head[8:12]), "hei") || strings.HasPrefix(string(head[8:12]), "mif") || strings.HasPrefix(string(head[8:12]), "hev") || string(head[8:12]) == "avif"):
		if string(head[8:12]) == "avif" {
			return "AVIF"
		}
		return "HEIC"
	case len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP":
		return "WebP"
	case bytes.HasPrefix(head, []byte("GIF8")):
		return "GIF"
	case len(head) > 14 && bytes.HasPrefix(head, []byte("BM")) && bytes.Equal(head[6:10], []byte{0, 0, 0, 0}):
		return "BMP"
	case bytes.HasPrefix(head, []byte("II*\x00")) || bytes.HasPrefix(head, []byte("MM\x00*")):
		return "TIFF"
	case bytes.HasPrefix(head, []byte("%PDF")):
		return "PDF"
	}
	return ""
}
