package hrdocs

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"image"
	"image/draw"
	_ "image/jpeg" // logo uploads
	"image/png"
	"regexp"
	"strings"

	xdraw "golang.org/x/image/draw"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/mavalid"
)

// Letterhead is the company « en-tête » printed on HR documents (and on
// payslips when OnPayslips is set). It is stored apart from the company
// settings (app_settings key "letterhead") because the logo is large.
type Letterhead struct {
	LogoPNG      string `json:"logoPng"`      // base64 PNG, normalised by NormalizeLogo
	LogoPosition string `json:"logoPosition"` // "left" (default) or "center"
	Tagline      string `json:"tagline"`
	LegalForm    string `json:"legalForm"` // SARL, SA, SARL AU…
	Capital      string `json:"capital"`   // free text or amount in dirhams
	Phone        string `json:"phone"`
	Email        string `json:"email"`
	Website      string `json:"website"`
	FooterLine   string `json:"footerLine"` // empty = built from the company identifiers
	HideFooter   bool   `json:"hideFooter"`
	OnPayslips   bool   `json:"onPayslips"`
	// Layout is the designed header/footer (frames.go). When enabled it
	// replaces the classic header and footer on every generated PDF.
	Layout *Frames `json:"layout,omitempty"`
	// StampPNG is the company stamp (« cachet »), base64 PNG with a
	// transparent background (NormalizeStamp).
	StampPNG string `json:"stampPng,omitempty"`
	// Signatories are the authorised signatures (image + name + title). The
	// first one is the default: used by « Bloc signature » when the document
	// names no signatory and by template signatures without a signatory.
	Signatories []Signatory `json:"signatories,omitempty"`
}

// Signatory is one authorised signature printed on HR documents.
type Signatory struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Title    string `json:"title"`    // « Le Directeur des Ressources Humaines »
	ImagePNG string `json:"imagePng"` // base64 PNG, transparent background (NormalizeSignature)
}

// MaxSignatories caps the authorised signatures of one letterhead.
const MaxSignatories = 6

var signatoryIDPattern = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

// Signatory returns the signatory with id ("" = the default, first one).
func (l Letterhead) Signatory(id string) (Signatory, bool) {
	if id == "" {
		if len(l.Signatories) > 0 {
			return l.Signatories[0], true
		}
		return Signatory{}, false
	}
	for _, s := range l.Signatories {
		if s.ID == id {
			return s, true
		}
	}
	return Signatory{}, false
}

// SignatoryNamed returns the signatory whose name matches (case and spacing
// insensitive).
func (l Letterhead) SignatoryNamed(name string) (Signatory, bool) {
	key := strings.Join(strings.Fields(strings.ToLower(name)), " ")
	if key == "" {
		return Signatory{}, false
	}
	for _, s := range l.Signatories {
		if strings.Join(strings.Fields(strings.ToLower(s.Name)), " ") == key {
			return s, true
		}
	}
	return Signatory{}, false
}

// Sanitized returns the letterhead with its designed layout sanitized.
func (l Letterhead) Sanitized() Letterhead {
	l.Layout = SanitizeFrames(l.Layout)
	return l
}

const (
	maxLogoUploadBytes = 2 << 20 // 2 MB before normalisation
	maxLogoPixels      = 600     // longest side after normalisation
)

// Validate checks the text fields of the letterhead.
func (l Letterhead) Validate() error {
	for label, value := range map[string]string{"Le slogan": l.Tagline, "La forme juridique": l.LegalForm, "Le capital": l.Capital,
		"Le téléphone": l.Phone, "L'e-mail": l.Email, "Le site web": l.Website} {
		if len([]rune(value)) > 120 {
			return fmt.Errorf("%s est trop long (120 caractères maximum)", label)
		}
	}
	if len([]rune(l.FooterLine)) > 400 {
		return errors.New("le pied de page est trop long (400 caractères maximum)")
	}
	if l.LogoPosition != "" && l.LogoPosition != "left" && l.LogoPosition != "center" {
		return errors.New("position du logo invalide")
	}
	if _, err := mavalid.Email(l.Email); err != nil {
		return errors.New("adresse e-mail invalide")
	}
	if err := l.Layout.Validate(); err != nil {
		return err
	}
	if err := validatePNG(l.LogoPNG, "logo"); err != nil {
		return err
	}
	if err := validatePNG(l.StampPNG, "cachet"); err != nil {
		return err
	}
	if len(l.Signatories) > MaxSignatories {
		return fmt.Errorf("%d signataires au maximum", MaxSignatories)
	}
	ids := map[string]bool{}
	for _, s := range l.Signatories {
		if !signatoryIDPattern.MatchString(s.ID) || ids[s.ID] {
			return errors.New("identifiant de signataire invalide")
		}
		ids[s.ID] = true
		if strings.TrimSpace(s.Name) == "" {
			return errors.New("le nom du signataire est obligatoire")
		}
		if len([]rune(s.Name)) > 120 || len([]rune(s.Title)) > 120 {
			return errors.New("nom ou qualité du signataire trop long (120 caractères maximum)")
		}
		if err := validatePNG(s.ImagePNG, "signature de "+strings.TrimSpace(s.Name)); err != nil {
			return err
		}
	}
	return nil
}

// validatePNG checks a stored base64 PNG (empty = none).
func validatePNG(b64, label string) error {
	if b64 == "" {
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return fmt.Errorf("%s illisible", label)
	}
	if len(data) > maxImageBytes {
		return fmt.Errorf("%s trop volumineux", label)
	}
	if _, err := png.DecodeConfig(bytes.NewReader(data)); err != nil {
		return fmt.Errorf("%s : image PNG attendue", label)
	}
	return nil
}

// NormalizeLogo decodes a PNG or JPEG upload (SVG is rasterised by the UI),
// scales it down to 600 px and re-encodes it as an 8-bit RGBA PNG, a form
// every PDF reader and the PDF writer accept.
func NormalizeLogo(data []byte) ([]byte, error) {
	return normalizeImage(data, maxLogoPixels, maxImageBytes, maxLogoUploadBytes)
}

// NormalizeStamp converts a stamp (« cachet ») upload: PNG or JPEG, scaled to
// 600 px, white background made transparent when the image has none, so the
// stamp can overlap a signature.
func NormalizeStamp(data []byte) ([]byte, error) {
	return normalizeTransparent(data)
}

// NormalizeSignature converts a signature upload (scan, photo or drawing) the
// same way as the stamp.
func NormalizeSignature(data []byte) ([]byte, error) {
	return normalizeTransparent(data)
}

func normalizeTransparent(data []byte) ([]byte, error) {
	normalized, err := normalizeImage(data, maxLogoPixels, maxImageBytes, maxLogoUploadBytes)
	if err != nil {
		return nil, err
	}
	img, err := png.Decode(bytes.NewReader(normalized))
	if err != nil {
		return nil, err
	}
	// An opaque image is re-read as RGB: work on an NRGBA copy.
	nrgba := image.NewNRGBA(img.Bounds())
	draw.Draw(nrgba, nrgba.Bounds(), img, img.Bounds().Min, draw.Src)
	if !knockOutWhite(nrgba) {
		return normalized, nil
	}
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, nrgba); err != nil {
		return nil, err
	}
	if out.Len() > maxImageBytes {
		return nil, errors.New("image trop détaillée : utilisez une image plus simple ou plus petite")
	}
	return out.Bytes(), nil
}

// knockOutWhite makes the paper of an opaque scan transparent (soft ramp
// between light grey and white). Images that already have transparency are
// left alone. Reports whether the image changed.
func knockOutWhite(img *image.NRGBA) bool {
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] < 250 {
			return false
		}
	}
	const dark, light = 190.0, 240.0
	for i := 0; i < len(img.Pix); i += 4 {
		luma := 0.299*float64(img.Pix[i]) + 0.587*float64(img.Pix[i+1]) + 0.114*float64(img.Pix[i+2])
		switch {
		case luma >= light:
			img.Pix[i+3] = 0
		case luma > dark:
			img.Pix[i+3] = uint8(255 * (light - luma) / (light - dark))
		}
	}
	return true
}

// normalizeImage scales an upload down to maxPixels (longest side) and
// re-encodes it as an 8-bit RGBA PNG of at most maxOut bytes.
func normalizeImage(data []byte, maxPixels, maxOut, maxUpload int) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("fichier vide")
	}
	if len(data) > maxUpload {
		return nil, fmt.Errorf("image trop volumineuse (%d Mo maximum)", maxUpload>>20)
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("format d'image non reconnu (PNG, JPEG ou SVG)")
	}
	if config.Width*config.Height > 40_000_000 {
		return nil, errors.New("image trop grande")
	}
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("lecture de l'image: %w", err)
	}
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width == 0 || height == 0 {
		return nil, errors.New("image vide")
	}
	scale := 1.0
	if longest := max(width, height); longest > maxPixels {
		scale = float64(maxPixels) / float64(longest)
	}
	target := image.NewNRGBA(image.Rect(0, 0, max(1, int(float64(width)*scale)), max(1, int(float64(height)*scale))))
	if scale == 1 {
		draw.Draw(target, target.Bounds(), source, bounds.Min, draw.Src)
	} else {
		xdraw.CatmullRom.Scale(target, target.Bounds(), source, bounds, draw.Src, nil)
	}
	var out bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestCompression}
	if err := encoder.Encode(&out, target); err != nil {
		return nil, err
	}
	if out.Len() > maxOut {
		return nil, errors.New("image trop détaillée : utilisez une image plus simple ou plus petite")
	}
	return out.Bytes(), nil
}

func capitalText(capital string) string {
	capital = strings.TrimSpace(capital)
	if capital == "" {
		return ""
	}
	digits := strings.NewReplacer(" ", "", " ", "", ".", "", ",", "").Replace(capital)
	allDigits := digits != ""
	for _, r := range digits {
		if r < '0' || r > '9' {
			allDigits = false
		}
	}
	if allDigits && !strings.ContainsAny(capital, ",.") {
		var value int64
		fmt.Sscan(digits, &value)
		return strings.TrimSuffix(mad(value*100), ",00 MAD") + " MAD"
	}
	return capital
}

// FooterLine builds the legal footer: raison sociale · forme · capital · RC ·
// IF · ICE · CNSS · patente · adresse (or the custom line when set).
func FooterLine(c Company, l Letterhead) string {
	if strings.TrimSpace(l.FooterLine) != "" {
		return strings.TrimSpace(l.FooterLine)
	}
	parts := []string{}
	add := func(prefix, value string) {
		if value = strings.TrimSpace(value); value != "" {
			parts = append(parts, prefix+value)
		}
	}
	add("", c.Name)
	add("", l.LegalForm)
	add("au capital de ", capitalText(l.Capital))
	add("RC ", c.RC)
	add("IF ", c.IF)
	add("ICE ", c.ICE)
	add("CNSS ", c.AffiliateCNSS)
	add("Patente ", c.Patente)
	address := strings.TrimSpace(c.Address)
	if c.City != "" {
		if address != "" {
			address += ", "
		}
		address += c.City
	}
	add("", address)
	return strings.Join(parts, " · ")
}

func contactLine(l Letterhead) string {
	parts := []string{}
	if l.Phone != "" {
		parts = append(parts, "Tél. "+l.Phone)
	}
	if l.Email != "" {
		parts = append(parts, l.Email)
	}
	if l.Website != "" {
		parts = append(parts, l.Website)
	}
	return strings.Join(parts, " · ")
}

func addressLine(c Company) string {
	address := strings.TrimSpace(c.Address)
	if c.City != "" {
		if address != "" {
			address += " — "
		}
		address += c.City
	}
	return address
}

// letterheadHTML is the classic header of the HTML preview, laid out like the
// PDF header (pdf.go): logo at the left, the company block beside it and
// vertically centred on it, the rule under both (CSS in render.go).
func letterheadHTML(c Company, l Letterhead) string {
	class := "letterhead"
	if l.LogoPosition == "center" {
		class += " is-center"
	}
	var b strings.Builder
	b.WriteString(`<div class="` + class + `">`)
	if l.LogoPNG != "" {
		b.WriteString(`<img alt="" src="data:image/png;base64,` + l.LogoPNG + `">`)
	}
	b.WriteString(`<div class="lh-text"><strong>` + html.EscapeString(c.Name) + `</strong>`)
	if strings.TrimSpace(l.Tagline) != "" {
		b.WriteString(`<em>` + html.EscapeString(l.Tagline) + `</em>`)
	}
	for _, line := range []string{addressLine(c), contactLine(l)} {
		if strings.TrimSpace(line) != "" {
			b.WriteString(`<small>` + html.EscapeString(line) + `</small>`)
		}
	}
	b.WriteString(`</div></div>`)
	return b.String()
}

func encodeBase64(data []byte) string { return base64.StdEncoding.EncodeToString(data) }
