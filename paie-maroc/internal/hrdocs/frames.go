package hrdocs

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"image"
	"image/png"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"codeberg.org/go-pdf/fpdf"
)

// Designed « en-tête » and « pied de page » (Paramètres › En-tête et pied de
// page). A frame is a band at the top (header) or the bottom (footer) of every
// page holding items positioned in millimetres: rich-text boxes, images,
// lines and column blocks. The same model drives the PDF writer (header() /
// footer()), the HTML preview (Render) and the editor, so the editor's
// « Aperçu PDF » is the generated PDF itself.
//
// Coordinates: X from the left edge of the page; Y from the top of the band
// (the page top for a header, the top of the footer band for a footer).
// Anchor "left" / "center" / "right" / "full" recomputes X (and W for "full")
// from the page margins, so anchored items follow landscape pages (Livre de paie).

// Frames is the designed header/footer of the letterhead.
type Frames struct {
	Enabled            bool  `json:"enabled"`
	FirstPageDifferent bool  `json:"firstPageDifferent"`
	Header             Frame `json:"header"`
	Footer             Frame `json:"footer"`
	FirstHeader        Frame `json:"firstHeader"`
	FirstFooter        Frame `json:"firstFooter"`
}

// Frame is one band.
type Frame struct {
	HeightMM float64     `json:"heightMm"`
	Items    []FrameItem `json:"items"`
}

// FrameItem is a positioned element of a band.
type FrameItem struct {
	ID     string  `json:"id"`
	Kind   string  `json:"kind"`   // text | image | line | columns
	Anchor string  `json:"anchor"` // free (default) | left | center | right | full
	X      float64 `json:"x"`      // mm
	Y      float64 `json:"y"`      // mm
	W      float64 `json:"w"`      // mm
	H      float64 `json:"h"`      // mm
	Z      int     `json:"z"`
	// Text and columns.
	HTML        string        `json:"html,omitempty"`
	Columns     []FrameColumn `json:"columns,omitempty"`
	Padding     float64       `json:"padding,omitempty"` // mm, inner margin
	VAlign      string        `json:"valign,omitempty"`  // top (default) | middle | bottom
	Border      float64       `json:"border,omitempty"`  // mm, 0 = none
	BorderColor string        `json:"borderColor,omitempty"`
	Background  string        `json:"background,omitempty"`
	// Image.
	Image      string  `json:"image,omitempty"` // base64 PNG (NormalizeFrameImage)
	KeepRatio  bool    `json:"keepRatio,omitempty"`
	CropTop    float64 `json:"cropTop,omitempty"` // % of the source image
	CropRight  float64 `json:"cropRight,omitempty"`
	CropBottom float64 `json:"cropBottom,omitempty"`
	CropLeft   float64 `json:"cropLeft,omitempty"`
	// Line.
	Color       string  `json:"color,omitempty"`
	Thickness   float64 `json:"thickness,omitempty"`   // mm
	Orientation string  `json:"orientation,omitempty"` // h (default) | v
}

// FrameColumn is one cell of a "columns" item (widths are relative weights).
type FrameColumn struct {
	Weight float64 `json:"weight"`
	HTML   string  `json:"html"`
}

const (
	maxFrameHeightMM  = 120
	maxFrameItems     = 40
	maxFrameImages    = 8
	maxFrameHTMLBytes = 40_000
	maxFrameImageB64  = 1_600_000 // ~1.2 MB of PNG
	maxFramePixels    = 1800      // longest side of a frame image
	maxFramePageMM    = 420       // A4 landscape width + slack
)

var frameIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

// FrameFields are the dynamic fields of a header/footer text.
var FrameFields = []Placeholder{
	{Key: "societe.nom", Label: "Raison sociale", Example: "Atlas Conseil SARL", Category: "Société"},
	{Key: "societe.forme", Label: "Forme juridique", Example: "SARL", Category: "Société"},
	{Key: "societe.capital", Label: "Capital", Example: "100 000 MAD", Category: "Société"},
	{Key: "societe.slogan", Label: "Slogan", Example: "Conseil RH", Category: "Société"},
	{Key: "societe.ice", Label: "ICE", Example: "001525698000084", Category: "Société"},
	{Key: "societe.if", Label: "IF", Example: "40187652", Category: "Société"},
	{Key: "societe.rc", Label: "RC", Example: "412345", Category: "Société"},
	{Key: "societe.cnss", Label: "N° affiliation CNSS", Example: "6389408", Category: "Société"},
	{Key: "societe.patente", Label: "Taxe professionnelle", Example: "35214567", Category: "Société"},
	{Key: "societe.adresse", Label: "Adresse", Example: "12 bd Zerktouni", Category: "Société"},
	{Key: "societe.ville", Label: "Ville", Example: "Casablanca", Category: "Société"},
	{Key: "societe.telephone", Label: "Téléphone", Example: "+212 5 22 00 00 00", Category: "Société"},
	{Key: "societe.email", Label: "E-mail", Example: "rh@atlas.ma", Category: "Société"},
	{Key: "societe.site_web", Label: "Site web", Example: "www.atlas.ma", Category: "Société"},
	{Key: "societe.coordonnees", Label: "Coordonnées (tél. · e-mail · web)", Example: "Tél. +212 5 22 00 00 00 · rh@atlas.ma", Category: "Société"},
	{Key: "mentions_legales", Label: "Mentions légales (RC, IF, ICE…)", Example: "Atlas Conseil · RC 412345 · IF 40187652 · ICE 001525698000084", Category: "Société"},
	{Key: "date", Label: "Date du jour", Example: "14/12/2026", Category: "Document"},
	{Key: "page", Label: "N° de page", Example: "1", Category: "Document"},
	{Key: "pages", Label: "Nombre de pages", Example: "2", Category: "Document"},
}

var frameFieldKeys = func() map[string]bool {
	out := map[string]bool{}
	for _, f := range FrameFields {
		out[f.Key] = true
	}
	return out
}()

// Active reports whether the designed header/footer replaces the classic one.
func (f *Frames) Active() bool { return f != nil && f.Enabled }

func (f *Frames) headerFor(page int) Frame {
	if f.FirstPageDifferent && page == 1 {
		return f.FirstHeader
	}
	return f.Header
}

func (f *Frames) footerFor(page int) Frame {
	if f.FirstPageDifferent && page == 1 {
		return f.FirstFooter
	}
	return f.Footer
}

// SanitizeFrames returns the frames with every text sanitized, numbers
// clamped and unknown kinds dropped. It runs on save and before rendering.
func SanitizeFrames(f *Frames) *Frames {
	if f == nil {
		return nil
	}
	out := *f
	for _, band := range []*Frame{&out.Header, &out.Footer, &out.FirstHeader, &out.FirstFooter} {
		*band = sanitizeFrame(*band)
	}
	return &out
}

func clampMM(v, lo, hi float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return lo
	}
	return math.Round(math.Max(lo, math.Min(hi, v))*100) / 100
}

func sanitizeFrame(band Frame) Frame {
	out := Frame{HeightMM: clampMM(band.HeightMM, 0, maxFrameHeightMM)}
	for _, item := range band.Items {
		if len(out.Items) >= maxFrameItems {
			break
		}
		switch item.Kind {
		case "text", "image", "line", "columns":
		default:
			continue
		}
		if !frameIDPattern.MatchString(item.ID) {
			item.ID = fmt.Sprintf("item-%d", len(out.Items)+1)
		}
		switch item.Anchor {
		case "left", "center", "right", "full":
		default:
			item.Anchor = "free"
		}
		item.X = clampMM(item.X, -50, maxFramePageMM)
		item.Y = clampMM(item.Y, -20, maxFrameHeightMM)
		item.W = clampMM(item.W, 0, maxFramePageMM)
		item.H = clampMM(item.H, 0, maxFrameHeightMM)
		item.Z = max(-99, min(99, item.Z))
		item.Padding = clampMM(item.Padding, 0, 20)
		item.Border = clampMM(item.Border, 0, 3)
		item.Thickness = clampMM(item.Thickness, 0, 5)
		item.BorderColor = normalizeColor(item.BorderColor)
		item.Background = normalizeColor(item.Background)
		item.Color = normalizeColor(item.Color)
		if item.VAlign != "middle" && item.VAlign != "bottom" {
			item.VAlign = "top"
		}
		if item.Orientation != "v" {
			item.Orientation = "h"
		}
		for _, crop := range []*float64{&item.CropTop, &item.CropRight, &item.CropBottom, &item.CropLeft} {
			*crop = clampMM(*crop, 0, 45)
		}
		item.HTML = sanitizeFrameHTML(item.HTML)
		columns := item.Columns
		item.Columns = nil
		if item.Kind == "columns" {
			for _, column := range columns {
				if len(item.Columns) == 6 {
					break
				}
				item.Columns = append(item.Columns, FrameColumn{Weight: clampMM(column.Weight, 0.1, 100), HTML: sanitizeFrameHTML(column.HTML)})
			}
			if len(item.Columns) == 0 {
				continue
			}
		}
		if item.Kind != "image" {
			item.Image = ""
		} else if item.Image == "" {
			continue
		}
		out.Items = append(out.Items, item)
	}
	return out
}

// sanitizeFrameHTML keeps the rich-text subset and drops what a header text
// box cannot hold (images, tables, page breaks are not drawn there).
func sanitizeFrameHTML(value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	if len(value) > maxFrameHTMLBytes*2 {
		value = value[:maxFrameHTMLBytes*2]
	}
	return SanitizeHTML(value)
}

// Validate reports the first problem of a designed header/footer.
func (f *Frames) Validate() error {
	if f == nil {
		return nil
	}
	images := 0
	for name, band := range map[string]Frame{"L'en-tête": f.Header, "Le pied de page": f.Footer,
		"L'en-tête de la première page": f.FirstHeader, "Le pied de page de la première page": f.FirstFooter} {
		if band.HeightMM < 0 || band.HeightMM > maxFrameHeightMM {
			return fmt.Errorf("%s doit mesurer entre 0 et %d mm", name, maxFrameHeightMM)
		}
		if len(band.Items) > maxFrameItems {
			return fmt.Errorf("%s contient trop d'éléments (%d maximum)", name, maxFrameItems)
		}
		for _, item := range band.Items {
			if len(item.HTML) > maxFrameHTMLBytes {
				return fmt.Errorf("%s : un texte est trop long", name)
			}
			for _, column := range item.Columns {
				if len(column.HTML) > maxFrameHTMLBytes {
					return fmt.Errorf("%s : une colonne est trop longue", name)
				}
			}
			if item.Kind != "image" {
				continue
			}
			images++
			if len(item.Image) > maxFrameImageB64 {
				return fmt.Errorf("%s : image trop volumineuse", name)
			}
			data, err := base64.StdEncoding.DecodeString(item.Image)
			if err != nil {
				return fmt.Errorf("%s : image illisible", name)
			}
			if _, err := png.DecodeConfig(bytes.NewReader(data)); err != nil {
				return fmt.Errorf("%s : l'image doit être un PNG", name)
			}
		}
	}
	if images > maxFrameImages {
		return fmt.Errorf("trop d'images dans l'en-tête et le pied de page (%d maximum)", maxFrameImages)
	}
	return nil
}

// NormalizeFrameImage turns a PNG or JPEG upload into the PNG stored in a
// frame (longest side 1800 px: a full-width banner stays sharp at 300 dpi
// over ~150 mm).
func NormalizeFrameImage(data []byte) ([]byte, error) {
	return normalizeImage(data, maxFramePixels, maxFrameImageB64*3/4, MaxFrameUploadBytes)
}

// MaxFrameUploadBytes is the largest header/footer image upload (before
// normalisation).
const MaxFrameUploadBytes = 6 << 20

// ---------- values ----------

// frameValues are the field values of a header/footer (page fields are
// resolved per page by the writer).
func frameValues(c Company, l Letterhead, now time.Time) map[string]string {
	address := strings.TrimSpace(c.Address)
	return map[string]string{
		"societe.nom": c.Name, "societe.forme": l.LegalForm, "societe.capital": capitalText(l.Capital),
		"societe.slogan": l.Tagline, "societe.ice": c.ICE, "societe.if": c.IF, "societe.rc": c.RC,
		"societe.cnss": c.AffiliateCNSS, "societe.patente": c.Patente, "societe.adresse": address,
		"societe.ville": c.City, "societe.telephone": l.Phone, "societe.email": l.Email,
		"societe.site_web": l.Website, "societe.coordonnees": contactLine(l),
		"mentions_legales": FooterLine(c, l), "date": now.Format("02/01/2006"),
	}
}

func resolveFrameRuns(runs []run, values map[string]string, page int) []run {
	out := make([]run, 0, len(runs))
	for _, r := range runs {
		switch r.Placeholder {
		case "":
			out = append(out, r)
		case "page":
			out = append(out, run{Text: strconv.Itoa(page), Style: r.Style})
		case "pages":
			out = append(out, run{Text: "{nb}", Style: r.Style})
		default:
			if !frameFieldKeys[r.Placeholder] {
				out = append(out, run{Text: "{{" + r.Placeholder + "}}", Style: r.Style})
				continue
			}
			out = append(out, run{Text: values[r.Placeholder], Style: r.Style})
		}
	}
	return out
}

// emptyFieldLine reports a paragraph whose only content is fields that
// resolved to nothing (e.g. no slogan): it is skipped instead of leaving a
// blank line. A paragraph left empty on purpose still takes its line.
func emptyFieldLine(source, resolved []run) bool {
	hasField := false
	for _, r := range source {
		if r.Placeholder != "" {
			hasField = true
		}
	}
	if !hasField {
		return false
	}
	for _, r := range resolved {
		if strings.TrimSpace(strings.Trim(r.Text, "—–-·,:|/ ")) != "" {
			return false
		}
	}
	return true
}

// placed returns the item rectangle on a page of width pageW with margins.
func (item FrameItem) placed(pageW, left, right float64) (x, w float64) {
	x, w = item.X, item.W
	switch item.Anchor {
	case "left":
		x = left
	case "center":
		x = (pageW - w) / 2
	case "right":
		x = pageW - right - w
	case "full":
		x, w = left, pageW-left-right
	}
	return x, w
}

func sortedItems(items []FrameItem) []FrameItem {
	out := append([]FrameItem(nil), items...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Z < out[j].Z })
	return out
}

// ---------- PDF ----------

// drawFrame draws a band whose top is at top (mm from the page top). It never
// starts a page: text that overflows its box is clipped.
func (w *writer) drawFrame(band Frame, top float64) {
	if w.frameValues == nil {
		w.frameValues = frameValues(w.company, w.letterhead, fixedTime())
	}
	marginRight := w.pageW - w.right
	for _, item := range sortedItems(band.Items) {
		x, width := item.placed(w.pageW, w.left, marginRight)
		y := top + item.Y
		switch item.Kind {
		case "line":
			color := colorBrand
			if c, ok := hexRGB(item.Color); ok {
				color = c
			}
			thickness := item.Thickness
			if thickness <= 0 {
				thickness = 0.3
			}
			w.setDrawColor(color)
			w.f.SetLineWidth(thickness)
			if item.Orientation == "v" {
				w.f.Line(x, y, x, y+item.H)
			} else {
				w.f.Line(x, y, x+width, y)
			}
		case "image":
			name, ok := w.frameImage(item)
			if !ok || width <= 0 || item.H <= 0 {
				continue
			}
			w.f.ImageOptions(name, x, y, width, item.H, false, fpdf.ImageOptions{}, 0, "")
		case "text":
			w.frameBox(item, item.HTML, x, y, width, item.H)
		case "columns":
			total := 0.0
			for _, column := range item.Columns {
				total += column.Weight
			}
			cx := x
			for _, column := range item.Columns {
				cw := width * column.Weight / total
				w.frameBox(item, column.HTML, cx, y, cw, item.H)
				cx += cw
			}
		}
	}
	w.setTextColor(colorInk)
}

// frameBox draws the background, border and clipped rich text of a box.
func (w *writer) frameBox(item FrameItem, sanitized string, x, y, width, height float64) {
	if width <= 0 || height <= 0 {
		return
	}
	if bg, ok := hexRGB(item.Background); ok {
		w.setFillColor(bg)
		w.f.Rect(x, y, width, height, "F")
	}
	if item.Border > 0 {
		color := colorBorder
		if c, ok := hexRGB(item.BorderColor); ok {
			color = c
		}
		w.setDrawColor(color)
		w.f.SetLineWidth(item.Border)
		w.f.Rect(x, y, width, height, "D")
	}
	pad := item.Padding
	innerX, innerW := x+pad, width-2*pad
	innerTop, innerH := y+pad, height-2*pad
	if innerW <= 1 || innerH <= 0 {
		return
	}
	type laidLine struct {
		ln     line
		height float64
		align  string
	}
	laid := []laidLine{}
	total := 0.0
	base := resolvedStyle{family: "Helvetica", size: 9}
	for _, b := range parseBlocks(sanitized) {
		style := base
		switch b.Kind {
		case blockHeading1:
			style.size, style.bold = 16, true
		case blockHeading2:
			style.size, style.bold = 13, true
		case blockHeading3:
			style.size, style.bold = 11, true
		case blockParagraph, blockListItem:
		default:
			continue
		}
		lineHeight := 1.2
		if b.LineHeight > 0 {
			lineHeight = b.LineHeight
		}
		runs := resolveFrameRuns(b.Runs, w.frameValues, w.f.PageNo())
		if emptyFieldLine(b.Runs, runs) {
			continue // a line made only of empty fields is dropped (like the classic header)
		}
		if b.Kind == blockListItem {
			runs = append([]run{{Text: "• "}}, runs...)
		}
		for _, ln := range w.lines(w.words(runs, style), innerW, style.size) {
			h := ln.size * ptToMM * lineHeight
			laid = append(laid, laidLine{ln: ln, height: h, align: b.Align})
			total += h
		}
	}
	cursor := innerTop
	switch item.VAlign {
	case "middle":
		cursor += math.Max(0, (innerH-total)/2)
	case "bottom":
		cursor += math.Max(0, innerH-total)
	}
	for _, l := range laid {
		if cursor+l.height > innerTop+innerH+0.5 {
			break // clipped: a header never grows into the body
		}
		w.drawLine(l.ln, innerX, innerW, cursor, l.height, l.align)
		cursor += l.height
	}
}

// frameImage registers the (cropped) image of an item once per document.
func (w *writer) frameImage(item FrameItem) (string, bool) {
	// The image hash keeps two letterheads (sites) with the same frame item apart.
	sum := sha256.Sum256([]byte(item.Image))
	key := fmt.Sprintf("frame-%s-%.1f-%.1f-%.1f-%.1f-%x", item.ID, item.CropTop, item.CropRight, item.CropBottom, item.CropLeft, sum[:8])
	if w.frameImages == nil {
		w.frameImages = map[string]bool{}
	}
	if ok, seen := w.frameImages[key]; seen {
		return key, ok
	}
	data, err := croppedPNG(item)
	ok := err == nil
	if ok {
		info := w.f.RegisterImageOptionsReader(key, fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(data))
		if info == nil || !w.f.Ok() {
			w.f.ClearError()
			ok = false
		}
	}
	w.frameImages[key] = ok
	return key, ok
}

func croppedPNG(item FrameItem) ([]byte, error) {
	data, err := base64.StdEncoding.DecodeString(item.Image)
	if err != nil {
		return nil, err
	}
	if item.CropTop == 0 && item.CropRight == 0 && item.CropBottom == 0 && item.CropLeft == 0 {
		return data, nil
	}
	source, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	b := source.Bounds()
	rect := image.Rect(
		b.Min.X+int(float64(b.Dx())*item.CropLeft/100), b.Min.Y+int(float64(b.Dy())*item.CropTop/100),
		b.Max.X-int(float64(b.Dx())*item.CropRight/100), b.Max.Y-int(float64(b.Dy())*item.CropBottom/100))
	if rect.Dx() < 1 || rect.Dy() < 1 {
		return nil, errors.New("recadrage vide")
	}
	cropped := image.NewNRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	for y := 0; y < rect.Dy(); y++ {
		for x := 0; x < rect.Dx(); x++ {
			cropped.Set(x, y, source.At(rect.Min.X+x, rect.Min.Y+y))
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, cropped); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// ---------- HTML ----------

// framesHTML renders a band as absolutely positioned boxes (HTML preview).
func framesHTML(band Frame, c Company, l Letterhead, page PageSetup, footer bool) string {
	if band.HeightMM <= 0 && len(band.Items) == 0 {
		return ""
	}
	page = page.Resolved()
	pageW := 210.0
	if page.Landscape {
		pageW = 297
	}
	values := frameValues(c, l, fixedTime())
	class := "lh-frame lh-header"
	if footer {
		class = "lh-frame lh-footer"
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="%s" style="position:relative;height:%smm;margin-left:-%smm;width:%smm">`, class,
		mmText(band.HeightMM), mmText(page.MarginLeft), mmText(pageW))
	for _, item := range sortedItems(band.Items) {
		x, width := item.placed(pageW, page.MarginLeft, page.MarginRight)
		style := fmt.Sprintf("position:absolute;left:%smm;top:%smm;width:%smm;z-index:%d", mmText(x), mmText(item.Y), mmText(width), item.Z+100)
		switch item.Kind {
		case "line":
			color := item.Color
			if color == "" {
				color = "#02522a"
			}
			thickness := item.Thickness
			if thickness <= 0 {
				thickness = 0.3
			}
			if item.Orientation == "v" {
				style = fmt.Sprintf("position:absolute;left:%smm;top:%smm;height:%smm;border-left:%smm solid %s", mmText(x), mmText(item.Y), mmText(item.H), mmText(thickness), color)
			} else {
				style += fmt.Sprintf(";border-top:%smm solid %s", mmText(thickness), color)
			}
			b.WriteString(`<div style="` + style + `"></div>`)
		case "image":
			data, err := croppedPNG(item)
			if err != nil {
				continue
			}
			b.WriteString(`<img alt="" style="` + style + `;height:` + mmText(item.H) + `mm" src="data:image/png;base64,` + base64.StdEncoding.EncodeToString(data) + `">`)
		case "text", "columns":
			style += ";height:" + mmText(item.H) + "mm;overflow:hidden;box-sizing:border-box;font-size:9pt;line-height:1.2;padding:" + mmText(item.Padding) + "mm"
			if item.Border > 0 {
				color := item.BorderColor
				if color == "" {
					color = "#c9cfdb"
				}
				style += ";border:" + mmText(item.Border) + "mm solid " + color
			}
			if item.Background != "" {
				style += ";background:" + item.Background
			}
			if item.Kind == "columns" {
				style += ";display:flex"
			}
			b.WriteString(`<div style="` + style + `">`)
			cells := []FrameColumn{{Weight: 1, HTML: item.HTML}}
			if item.Kind == "columns" {
				cells = item.Columns
			}
			for _, cell := range cells {
				var buf bytes.Buffer
				for _, block := range parseBlocks(cell.HTML) {
					resolved := resolveFrameRuns(block.Runs, values, 1)
					if emptyFieldLine(block.Runs, resolved) {
						continue
					}
					block.Runs = resolved
					for i := range block.Runs {
						block.Runs[i].Text = strings.ReplaceAll(block.Runs[i].Text, "{nb}", "1")
					}
					writeBlockHTML(&buf, block, nil)
				}
				if item.Kind == "columns" {
					fmt.Fprintf(&b, `<div style="flex:%s 1 0">`, strconv.FormatFloat(cell.Weight, 'f', -1, 64))
				}
				b.WriteString(buf.String())
				if item.Kind == "columns" {
					b.WriteString(`</div>`)
				}
			}
			b.WriteString(`</div>`)
		}
	}
	b.WriteString(`</div>`)
	return b.String()
}

func mmText(v float64) string {
	return html.EscapeString(strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64))
}

// DefaultFrames builds a designed header/footer equivalent to the classic
// letterhead (logo, company block, rule; legal footer and page number), the
// starting point offered by the editor.
func DefaultFrames(l Letterhead) Frames {
	header := Frame{HeightMM: 34}
	textX := 20.0
	if l.LogoPNG != "" {
		if data, err := base64.StdEncoding.DecodeString(l.LogoPNG); err == nil {
			if cfg, err := png.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Height > 0 {
				h := 18.0
				w := math.Min(48, h*float64(cfg.Width)/float64(cfg.Height))
				h = w * float64(cfg.Height) / float64(cfg.Width)
				header.Items = append(header.Items, FrameItem{ID: "logo", Kind: "image", Anchor: "left", X: 20, Y: 8, W: w, H: h, Image: l.LogoPNG, KeepRatio: true})
				textX = 20 + w + 5
			}
		}
	}
	field := func(key string) string { return `<span data-placeholder="` + key + `">{{` + key + `}}</span>` }
	header.Items = append(header.Items,
		FrameItem{ID: "societe", Kind: "text", X: textX, Y: 8, W: 190 - textX, H: 22, Z: 1,
			HTML: `<p><strong><span style="font-size: 14pt">` + field("societe.nom") + `</span></strong></p>` +
				`<p><em><span style="color: #55607a">` + field("societe.slogan") + `</span></em></p>` +
				`<p><span style="font-size: 8.5pt; color: #55607a">` + field("societe.adresse") + ` — ` + field("societe.ville") + `</span></p>` +
				`<p><span style="font-size: 8.5pt; color: #55607a">` + field("societe.coordonnees") + `</span></p>`},
		FrameItem{ID: "filet", Kind: "line", Anchor: "full", Y: 31, Thickness: 0.4, Color: "#02522a", Z: 2},
	)
	footer := Frame{HeightMM: 16, Items: []FrameItem{
		{ID: "filet-bas", Kind: "line", Anchor: "full", Y: 2, Thickness: 0.2, Color: "#c9cfdb"},
		{ID: "mentions", Kind: "text", Anchor: "left", Y: 3, W: 144, H: 11, Z: 1,
			HTML: `<p style="text-align: center"><span style="font-size: 7.5pt; color: #55607a">` + field("mentions_legales") + `</span></p>`},
		{ID: "pagination", Kind: "text", Anchor: "right", Y: 3, W: 22, H: 5, Z: 1,
			HTML: `<p style="text-align: right"><span style="font-size: 7.5pt; color: #55607a">Page ` + field("page") + ` / ` + field("pages") + `</span></p>`},
	}}
	return Frames{Enabled: true, Header: header, Footer: footer, FirstHeader: header, FirstFooter: footer}
}
