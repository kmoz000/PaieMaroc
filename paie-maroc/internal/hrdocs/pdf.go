package hrdocs

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // embedded template images
	_ "image/png"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"

	"codeberg.org/go-pdf/fpdf"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/brand"
	"golang.org/x/text/unicode/norm"
)

// PDF output uses the PDF base-14 fonts (Helvetica, Times, Courier) with the
// Windows-1252 encoding: vector text, no font files to embed or license, and
// every French character (é è à ç ô œ « » ’ € …) is covered. Characters outside
// Windows-1252 are transliterated (accents stripped) or replaced by « ? ».

// PDF is a generated document.
type PDF struct {
	Title string `json:"title"`
	Data  []byte `json:"-"`
	Pages int    `json:"pages"`
}

const ptToMM = 25.4 / 72
const pxToMM = 25.4 / 96

var (
	colorInk    = [3]int{17, 24, 39}
	colorNavy   = [3]int{31, 36, 33} // headings and frames: neutral print ink
	colorBrand  = [3]int{2, 82, 42}  // Radex green #02522A: thin letterhead rule only
	colorMuted  = [3]int{85, 96, 122}
	colorBorder = [3]int{201, 207, 219}
	colorHeadBg = [3]int{238, 241, 246}
)

// disableCompression lets tests read the content streams.
var disableCompression = false

// fixedTime lets tests produce byte-identical PDFs.
var fixedTime = func() time.Time { return time.Now() }

func pdfFamily(name string) string {
	switch normalizeFontName(name) {
	case "Times New Roman", "Georgia":
		return "Times"
	case "Courier New":
		return "Courier"
	}
	return "Helvetica"
}

type resolvedStyle struct {
	family                          string
	size                            float64 // pt
	bold, italic, underline, strike bool
	color, background               string
}

func (s resolvedStyle) fontStyle() string {
	out := ""
	if s.bold {
		out += "B"
	}
	if s.italic {
		out += "I"
	}
	return out
}

func hexRGB(value string) ([3]int, bool) {
	value = normalizeColor(value)
	if len(value) != 7 {
		return [3]int{}, false
	}
	n, err := strconv.ParseUint(value[1:], 16, 32)
	if err != nil {
		return [3]int{}, false
	}
	return [3]int{int(n >> 16 & 0xff), int(n >> 8 & 0xff), int(n & 0xff)}, true
}

type writer struct {
	f                      *fpdf.Fpdf
	tr                     func(string) string
	trCache                map[rune]string
	page                   PageSetup
	pageW, pageH           float64
	left, right            float64
	top, bottom            float64
	y                      float64
	company                Company
	letterhead             Letterhead
	showHeader, showFooter bool
	headerEveryPage        bool
	logoName               string
	logoW, logoH           float64
	images                 int
	multiPage              bool
	frames                 *Frames         // designed header/footer (nil = classic)
	logos                  map[string]bool // registered logo images (registerLogo)
	pendingIdentity        *pdfIdentity    // applied by the next newPage (setIdentity)
	frameValues            map[string]string
	frameImages            map[string]bool
	noFooter               bool // payslip sheets: no footer, no page number (two bulletins per page)
	paged                  bool // a payslip on full pages: its rubrics continue on the next page
}

func newWriter(page PageSetup, company Company, letterhead Letterhead, showHeader, showFooter bool) *writer {
	page = page.Resolved()
	orientation := "P"
	if page.Landscape {
		orientation = "L"
	}
	f := fpdf.New(orientation, "mm", "A4", "")
	f.SetAutoPageBreak(false, 0)
	f.SetCompression(!disableCompression)
	f.SetMargins(page.MarginLeft, page.MarginTop, page.MarginRight)
	f.SetCreator(brand.DisplayName, true)
	f.SetProducer(brand.DisplayName, true)
	f.SetAuthor(company.Name, true)
	f.SetCreationDate(fixedTime())
	f.SetModificationDate(fixedTime())
	f.AliasNbPages("{nb}")
	letterhead = letterhead.Sanitized()
	w := &writer{f: f, page: page, company: company, letterhead: letterhead, showHeader: showHeader,
		showFooter: showFooter && !letterhead.HideFooter, trCache: map[rune]string{}}
	if letterhead.Layout.Active() {
		w.frames = letterhead.Layout
		w.headerEveryPage = true // a designed header repeats like a word-processor header
	}
	w.tr = f.UnicodeTranslatorFromDescriptor("cp1252")
	w.pageW, w.pageH = f.GetPageSize()
	w.left, w.right = page.MarginLeft, w.pageW-page.MarginRight
	w.bottom = w.pageH - page.MarginBottom
	w.registerLogo(letterhead.LogoPNG)
	f.SetFooterFunc(w.footer)
	return w
}

// registerLogo registers the classic-header logo (once per distinct image).
func (w *writer) registerLogo(logoPNG string) {
	w.logoName, w.logoW, w.logoH = "", 0, 0
	if logoPNG == "" {
		return
	}
	data, err := base64.StdEncoding.DecodeString(logoPNG)
	if err != nil {
		return
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return
	}
	sum := sha256.Sum256(data)
	name := "logo-" + hex.EncodeToString(sum[:8])
	if w.logos == nil {
		w.logos = map[string]bool{}
	}
	ok, seen := w.logos[name]
	if !seen {
		info := w.f.RegisterImageOptionsReader(name, fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(data))
		ok = info != nil && w.f.Ok()
		if !ok {
			w.f.ClearError()
		}
		w.logos[name] = ok
	}
	if !ok {
		return
	}
	w.logoName = name
	w.logoH = 18
	w.logoW = w.logoH * float64(cfg.Width) / float64(cfg.Height)
	if w.logoW > 48 {
		w.logoW = 48
		w.logoH = w.logoW * float64(cfg.Height) / float64(cfg.Width)
	}
}

type pdfIdentity struct {
	company                Company
	letterhead             Letterhead
	showHeader, showFooter bool
}

// setIdentity changes the company and letterhead from the next page on. The
// footer of the current page is drawn when the next page is added, so the
// change is applied in newPage, after that footer.
func (w *writer) setIdentity(company Company, letterhead Letterhead, showHeader, showFooter bool) {
	w.pendingIdentity = &pdfIdentity{company: company, letterhead: letterhead, showHeader: showHeader, showFooter: showFooter}
}

func (w *writer) applyIdentity(identity pdfIdentity) {
	letterhead := identity.letterhead.Sanitized()
	w.company, w.letterhead = identity.company, letterhead
	// Header/footer field values (name, ICE…) follow the new identity.
	w.frameValues = nil
	w.showHeader = identity.showHeader
	w.showFooter = identity.showFooter && !letterhead.HideFooter
	w.frames = nil
	if letterhead.Layout.Active() {
		w.frames = letterhead.Layout
		w.headerEveryPage = true
	}
	w.registerLogo(letterhead.LogoPNG)
}

// text converts UTF-8 to Windows-1252 for the base-14 fonts.
func (w *writer) text(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x80 {
			b.WriteRune(r)
			continue
		}
		if cached, ok := w.trCache[r]; ok {
			b.WriteString(cached)
			continue
		}
		out := w.tr(string(r))
		if out == "." {
			out = "?"
			switch r {
			case ' ', ' ', ' ':
				out = w.tr(" ")
			case '‐', '‑':
				out = "-"
			default:
				base := ""
				for _, d := range norm.NFD.String(string(r)) {
					if !unicode.Is(unicode.Mn, d) {
						base += string(d)
					}
				}
				if base != "" && base != string(r) {
					if t := w.tr(base); !strings.Contains(t, ".") {
						out = t
					}
				}
			}
		}
		w.trCache[r] = out
		b.WriteString(out)
	}
	return b.String()
}

func (w *writer) setFont(s resolvedStyle) {
	w.f.SetFont(s.family, s.fontStyle(), s.size)
}

func (w *writer) width(text string, s resolvedStyle) float64 {
	w.setFont(s)
	return w.f.GetStringWidth(w.text(text))
}

func (w *writer) setTextColor(c [3]int) { w.f.SetTextColor(c[0], c[1], c[2]) }
func (w *writer) setDrawColor(c [3]int) { w.f.SetDrawColor(c[0], c[1], c[2]) }
func (w *writer) setFillColor(c [3]int) { w.f.SetFillColor(c[0], c[1], c[2]) }

func (w *writer) baseStyle() resolvedStyle {
	return resolvedStyle{family: pdfFamily(w.page.FontFamily), size: w.page.FontSize}
}

// newPage starts a page and draws the letterhead where it applies.
func (w *writer) newPage() {
	if w.f.PageCount() > 0 {
		w.multiPage = true
	}
	w.f.AddPage()
	if w.pendingIdentity != nil {
		w.applyIdentity(*w.pendingIdentity)
		w.pendingIdentity = nil
	}
	w.y = w.page.MarginTop
	w.bottom = w.pageH - w.page.MarginBottom
	if w.frames != nil && w.showFooter {
		// The body stops above this page's footer band.
		w.bottom = math.Min(w.bottom, w.pageH-w.frames.footerFor(w.f.PageNo()).HeightMM-2)
	}
	if w.showHeader && (w.f.PageNo() == 1 || w.headerEveryPage) {
		w.y = w.header()
	}
	w.top = w.y
}

func (w *writer) ensure(height float64) {
	if w.f.PageCount() == 0 || (w.y+height > w.bottom && w.y > w.top+0.1) {
		w.newPage()
	}
}

// letterheadRow places the logo and the company block of the classic header
// on one row: the taller of the two starts at the top line, the other is
// centred on it. It returns both offsets from the top and the row height.
func letterheadRow(logoH, textH float64) (logoDY, textDY, rowH float64) {
	rowH = math.Max(logoH, textH)
	return (rowH - logoH) / 2, (rowH - textH) / 2, rowH
}

// header draws the company letterhead and returns the y where content starts.
func (w *writer) header() float64 {
	if w.frames != nil {
		band := w.frames.headerFor(w.f.PageNo())
		w.drawFrame(band, 0)
		return math.Max(w.page.MarginTop, band.HeightMM+2)
	}
	c, l := w.company, w.letterhead
	y := math.Max(8, w.page.MarginTop-8)
	center := l.LogoPosition == "center"
	textX, textW := w.left, w.right-w.left
	if w.logoName != "" && !center {
		textX = w.left + w.logoW + 5
		textW = w.right - textX
	}
	align := "L"
	if center {
		align = "C"
	}
	type headerLine struct {
		text  string
		style resolvedStyle
		color [3]int
	}
	var lines []headerLine
	for _, item := range []headerLine{
		{c.Name, resolvedStyle{family: "Helvetica", size: 14, bold: true}, colorNavy},
		{l.Tagline, resolvedStyle{family: "Helvetica", size: 9, italic: true}, colorMuted},
		{addressLine(c), resolvedStyle{family: "Helvetica", size: 8.5}, colorMuted},
		{contactLine(l), resolvedStyle{family: "Helvetica", size: 8.5}, colorMuted},
	} {
		if strings.TrimSpace(item.text) != "" {
			item.text = w.text(item.text)
			lines = append(lines, item)
		}
	}
	lineH := func(style resolvedStyle) float64 { return style.size * ptToMM * 1.3 }
	// Measure the company block first so it can sit vertically centred on
	// the logo (or the logo on it when the block is the taller one).
	textH := 0.0
	for _, item := range lines {
		w.setFont(item.style)
		textH += float64(len(w.f.SplitLines([]byte(item.text), textW))) * lineH(item.style)
	}
	logoH := 0.0
	if w.logoName != "" {
		logoH = w.logoH
	}
	var textY, bottom float64
	if center {
		if w.logoName != "" {
			w.f.ImageOptions(w.logoName, (w.pageW-w.logoW)/2, y, w.logoW, w.logoH, false, fpdf.ImageOptions{}, 0, "")
			y += w.logoH + 2.5
		}
		textY, bottom = y, y+textH
	} else {
		logoDY, textDY, rowH := letterheadRow(logoH, textH)
		if w.logoName != "" {
			w.f.ImageOptions(w.logoName, w.left, y+logoDY, w.logoW, w.logoH, false, fpdf.ImageOptions{}, 0, "")
		}
		textY, bottom = y+textDY, y+rowH
	}
	for _, item := range lines {
		w.setFont(item.style)
		w.setTextColor(item.color)
		w.f.SetXY(textX, textY)
		w.f.MultiCell(textW, lineH(item.style), item.text, "", align, false)
		textY = w.f.GetY()
	}
	bottom += 2.5
	w.setDrawColor(colorBrand)
	w.f.SetLineWidth(0.4)
	w.f.Line(w.left, bottom, w.right, bottom)
	w.setTextColor(colorInk)
	return math.Max(bottom+8, w.page.MarginTop)
}

func (w *writer) footer() {
	if w.noFooter {
		return
	}
	if w.frames != nil && w.showFooter {
		band := w.frames.footerFor(w.f.PageNo())
		w.drawFrame(band, w.pageH-band.HeightMM)
		return
	}
	multi := w.multiPage
	if !w.showFooter && !multi {
		return
	}
	y := w.bottom + 5
	style := resolvedStyle{family: "Helvetica", size: 7.5}
	w.setFont(style)
	w.setTextColor(colorMuted)
	numberW := 0.0
	if multi {
		numberW = 22
		w.f.SetXY(w.right-numberW, y+1)
		w.f.CellFormat(numberW, 3.4, w.text(fmt.Sprintf("Page %d / {nb}", w.f.PageNo())), "", 0, "R", false, 0, "")
	}
	if w.showFooter {
		w.setDrawColor(colorBorder)
		w.f.SetLineWidth(0.2)
		w.f.Line(w.left, y, w.right, y)
		w.f.SetXY(w.left+numberW, y+1)
		w.f.MultiCell(w.right-w.left-2*numberW, 3.4, w.text(FooterLine(w.company, w.letterhead)), "", "C", false)
	}
	w.setTextColor(colorInk)
}

// ---------- inline layout ----------

type frag struct {
	text  string
	style resolvedStyle
	width float64
}

type word struct {
	frags  []frag
	width  float64
	space  float64 // width of the space that follows (0 = none)
	breakB bool    // forced line break after this word
}

type line struct {
	words  []word
	width  float64
	size   float64 // largest font size in pt
	forced bool
}

func (w *writer) resolve(base resolvedStyle, s runStyle) resolvedStyle {
	out := base
	if s.Font != "" {
		out.family = pdfFamily(s.Font)
	}
	if s.Size > 0 {
		out.size = s.Size
	}
	out.bold = out.bold || s.Bold
	out.italic = out.italic || s.Italic
	out.underline = s.Underline
	out.strike = s.Strike
	out.color = s.Color
	out.background = s.Background
	return out
}

func (w *writer) words(runs []run, base resolvedStyle) []word {
	out := []word{}
	var current word
	flush := func(space float64) {
		if len(current.frags) > 0 {
			current.space = space
			out = append(out, current)
			current = word{}
		} else if space > 0 && len(out) > 0 && out[len(out)-1].space == 0 && !out[len(out)-1].breakB {
			out[len(out)-1].space = space
		}
	}
	for _, r := range runs {
		style := w.resolve(base, r.Style)
		if r.Break {
			flush(0)
			if len(out) == 0 {
				out = append(out, word{})
			}
			out[len(out)-1].breakB = true
			continue
		}
		text := strings.Map(func(c rune) rune {
			if c == '\n' || c == '\t' || c == '\r' {
				return ' '
			}
			return c
		}, r.Text)
		for len(text) > 0 {
			i := strings.IndexByte(text, ' ')
			if i == 0 {
				flush(w.width(" ", style))
				text = strings.TrimLeft(text, " ")
				continue
			}
			token := text
			if i > 0 {
				token = text[:i]
				text = text[i:]
			} else {
				text = ""
			}
			fw := w.width(token, style)
			current.frags = append(current.frags, frag{text: token, style: style, width: fw})
			current.width += fw
		}
	}
	flush(0)
	return out
}

// splitLong breaks a word wider than the line into pieces.
func (w *writer) splitLong(wd word, avail float64) []word {
	if wd.width <= avail || len(wd.frags) == 0 {
		return []word{wd}
	}
	out := []word{}
	current := word{}
	for _, f := range wd.frags {
		for _, r := range f.text {
			rw := w.width(string(r), f.style)
			if current.width+rw > avail && current.width > 0 {
				out = append(out, current)
				current = word{}
			}
			n := len(current.frags)
			if n > 0 && current.frags[n-1].style == f.style {
				current.frags[n-1].text += string(r)
				current.frags[n-1].width += rw
			} else {
				current.frags = append(current.frags, frag{text: string(r), style: f.style, width: rw})
			}
			current.width += rw
		}
	}
	current.space, current.breakB = wd.space, wd.breakB
	return append(out, current)
}

func (w *writer) lines(words []word, avail float64, baseSize float64) []line {
	out := []line{}
	current := line{size: baseSize}
	push := func(forced bool) {
		current.forced = forced
		out = append(out, current)
		current = line{size: baseSize}
	}
	expanded := []word{}
	for _, wd := range words {
		expanded = append(expanded, w.splitLong(wd, avail)...)
	}
	for _, wd := range expanded {
		gap := 0.0
		if n := len(current.words); n > 0 {
			gap = current.words[n-1].space
		}
		if len(current.words) > 0 && current.width+gap+wd.width > avail {
			push(false)
			gap = 0
		}
		current.width += gap + wd.width
		current.words = append(current.words, wd)
		for _, f := range wd.frags {
			current.size = math.Max(current.size, f.style.size)
		}
		if wd.breakB {
			push(true)
		}
	}
	if len(current.words) > 0 || len(out) == 0 {
		push(true)
	}
	return out
}

func (w *writer) drawLine(ln line, x0, avail, y, height float64, align string) {
	extra := avail - ln.width
	x := x0
	gapExtra := 0.0
	switch align {
	case "center":
		x += extra / 2
	case "right":
		x += extra
	case "justify":
		if !ln.forced && len(ln.words) > 1 && extra > 0 {
			gapExtra = extra / float64(len(ln.words)-1)
		}
	}
	sizeMM := ln.size * ptToMM
	baseline := y + (height-sizeMM)/2 + sizeMM*0.8
	for i, wd := range ln.words {
		for j, f := range wd.frags {
			fw := f.width
			trailing := 0.0
			last := j == len(wd.frags)-1
			if last && i < len(ln.words)-1 {
				trailing = wd.space + gapExtra
			}
			if bg, ok := hexRGB(f.style.background); ok {
				w.setFillColor(bg)
				span := fw
				if last && i < len(ln.words)-1 && ln.words[i+1].frags[0].style.background == f.style.background {
					span += trailing
				}
				w.f.Rect(x, y+(height-sizeMM*1.18)/2, span, sizeMM*1.18, "F")
			}
			color := colorInk
			if c, ok := hexRGB(f.style.color); ok {
				color = c
			}
			w.setTextColor(color)
			w.setFont(f.style)
			w.f.Text(x, baseline, w.text(f.text))
			if f.style.underline || f.style.strike {
				span := fw
				if last && i < len(ln.words)-1 && ln.words[i+1].frags[0].style.underline && f.style.underline {
					span += trailing
				}
				w.f.SetDrawColor(color[0], color[1], color[2])
				w.f.SetLineWidth(math.Max(0.15, f.style.size*ptToMM*0.06))
				fs := f.style.size * ptToMM
				if f.style.underline {
					w.f.Line(x, baseline+fs*0.12, x+span, baseline+fs*0.12)
				}
				if f.style.strike {
					w.f.Line(x, baseline-fs*0.28, x+fw, baseline-fs*0.28)
				}
			}
			x += fw
			if last {
				x += trailing
			}
		}
		if len(wd.frags) == 0 && i < len(ln.words)-1 {
			x += wd.space + gapExtra
		}
	}
	w.setTextColor(colorInk)
}

// paragraph lays out runs in [x0, x0+avail] starting at w.y, with page breaks.
func (w *writer) paragraph(runs []run, base resolvedStyle, x0, avail float64, align string, lineHeight float64, keepLines int) {
	lines := w.lines(w.words(runs, base), avail, base.size)
	for i, ln := range lines {
		height := ln.size * ptToMM * lineHeight
		need := height
		if i == 0 && keepLines > 1 {
			need = height * float64(min(keepLines, len(lines)+keepLines-1))
		}
		w.ensure(need)
		w.drawLine(ln, x0, avail, w.y, height, align)
		w.y += height
	}
}

// measure returns the height of runs laid out at width avail.
func (w *writer) measure(runs []run, base resolvedStyle, avail, lineHeight float64) (float64, []line) {
	lines := w.lines(w.words(runs, base), avail, base.size)
	total := 0.0
	for _, ln := range lines {
		total += ln.size * ptToMM * lineHeight
	}
	return total, lines
}

// ---------- blocks ----------

func (w *writer) blocks(blocks []block) {
	for index, b := range blocks {
		base := w.baseStyle()
		lineHeight := w.page.LineHeight
		if b.LineHeight > 0 {
			lineHeight = b.LineHeight
		}
		x0 := w.left + b.IndentPx*pxToMM
		avail := w.right - x0
		switch b.Kind {
		case blockParagraph:
			w.paragraph(b.Runs, base, x0, avail, b.Align, lineHeight, 2)
			w.y += 6 * ptToMM
		case blockHeading1, blockHeading2, blockHeading3:
			size, before, after := 15.0, 4.0, 10.0
			if b.Kind == blockHeading2 {
				size, before, after = 13, 10, 4
			} else if b.Kind == blockHeading3 {
				size, before, after = 11.5, 8, 3
			}
			base.size, base.bold = size, true
			if index > 0 {
				w.y += before * ptToMM
			}
			w.ensure(size*ptToMM*lineHeight + 3*w.page.FontSize*ptToMM*w.page.LineHeight)
			w.paragraph(b.Runs, base, x0, avail, b.Align, 1.2, 1)
			w.y += after * ptToMM
		case blockListItem:
			indent := 7.0 * float64(b.Level+1)
			x := x0 + indent
			lineH := base.size * ptToMM * lineHeight
			w.ensure(lineH)
			if b.Number >= 0 {
				marker := "•"
				if b.Ordered {
					marker = strconv.Itoa(b.Number) + "."
				}
				markerStyle := base
				w.setFont(markerStyle)
				w.setTextColor(colorInk)
				sizeMM := base.size * ptToMM
				w.f.Text(x-5, w.y+(lineH-sizeMM)/2+sizeMM*0.8, w.text(marker))
			}
			w.paragraph(b.Runs, base, x, w.right-x, b.Align, lineHeight, 1)
			w.y += 2 * ptToMM
			if index == len(blocks)-1 || blocks[index+1].Kind != blockListItem {
				w.y += 4 * ptToMM
			}
		case blockRule:
			w.ensure(4)
			w.y += 2
			w.setDrawColor([3]int{138, 148, 168})
			w.f.SetLineWidth(0.3)
			w.f.Line(w.left, w.y, w.right, w.y)
			w.y += 4
		case blockPageBreak:
			w.newPage()
		case blockImage:
			w.image(b)
		case blockAsset:
			if b.Signoff.empty() {
				continue
			}
			height := w.signoff(b.Signoff, x0, avail, 0, base, lineHeight, false)
			w.ensure(height)
			w.signoff(b.Signoff, x0, avail, w.y, base, lineHeight, true)
			w.y += height + 6*ptToMM
		case blockTable:
			w.table(b, base, lineHeight)
		}
	}
}

func (w *writer) image(b block) {
	name, width, height := "", 0.0, 0.0
	if b.ImageLogo {
		if w.logoName == "" {
			return
		}
		name, width, height = w.logoName, w.logoW, w.logoH
		if b.WidthPx > 0 {
			width = b.WidthPx * pxToMM
			height = width * w.logoH / w.logoW
		}
	} else {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(b.ImageData))
		if err != nil || cfg.Width == 0 || cfg.Height == 0 {
			return
		}
		w.images++
		name = fmt.Sprintf("img%d", w.images)
		if info := w.f.RegisterImageOptionsReader(name, fpdf.ImageOptions{ImageType: b.ImageType}, bytes.NewReader(b.ImageData)); info == nil || !w.f.Ok() {
			w.f.ClearError()
			return
		}
		width = float64(cfg.Width) * pxToMM
		if b.WidthPx > 0 {
			width = b.WidthPx * pxToMM
		}
		height = width * float64(cfg.Height) / float64(cfg.Width)
	}
	if width > w.right-w.left {
		height *= (w.right - w.left) / width
		width = w.right - w.left
	}
	if height > w.bottom-w.top {
		width *= (w.bottom - w.top) / height
		height = w.bottom - w.top
	}
	w.ensure(height)
	x := w.left
	switch b.Align {
	case "center":
		x = (w.left + w.right - width) / 2
	case "right":
		x = w.right - width
	}
	w.f.ImageOptions(name, x, w.y, width, height, false, fpdf.ImageOptions{}, 0, "")
	w.y += height + 6*ptToMM
}

// pngImage registers a PNG once per distinct content and returns its name
// ("" when the image cannot be used: it is then skipped, never drawn broken).
func (w *writer) pngImage(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	sum := sha256.Sum256(data)
	name := "asset-" + hex.EncodeToString(sum[:8])
	if w.logos == nil {
		w.logos = map[string]bool{}
	}
	ok, seen := w.logos[name]
	if !seen {
		info := w.f.RegisterImageOptionsReader(name, fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(data))
		ok = info != nil && w.f.Ok()
		if !ok {
			w.f.ClearError()
		}
		w.logos[name] = ok
	}
	if !ok {
		return ""
	}
	return name
}

// signoff measures (draw=false) or draws a stamp/signature group at y in the
// column [x0, x0+avail]: the images, then the caption (name in bold, title).
// It returns the height used.
func (w *writer) signoff(s *signoff, x0, avail, y float64, base resolvedStyle, lineHeight float64, draw bool) float64 {
	if s.empty() {
		return 0
	}
	sig, stamp, width, height := signoffLayout(s)
	if width > avail && width > 0 {
		k := avail / width
		for _, box := range []*signoffBox{&sig, &stamp} {
			box.x, box.y, box.w, box.h = box.x*k, box.y*k, box.w*k, box.h*k
		}
		width, height = avail, height*k
	}
	x := x0
	switch s.Align {
	case "center":
		x = x0 + (avail-width)/2
	case "right":
		x = x0 + avail - width
	}
	if draw {
		for _, part := range []struct {
			box  signoffBox
			data []byte
		}{{sig, s.Signature}, {stamp, s.Stamp}} {
			if name := w.pngImage(part.data); name != "" && part.box.w > 0 {
				w.f.ImageOptions(name, x+part.box.x, y+part.box.y, part.box.w, part.box.h, false, fpdf.ImageOptions{}, 0, "")
			}
		}
	}
	used := height
	runs := []run{}
	if s.Name != "" {
		runs = append(runs, run{Text: s.Name, Style: runStyle{Bold: true}})
	}
	if s.Title != "" {
		if len(runs) > 0 {
			runs = append(runs, run{Break: true})
		}
		runs = append(runs, run{Text: s.Title})
	}
	if len(runs) > 0 {
		if used > 0 {
			used += 1
		}
		textH, lines := w.measure(runs, base, avail, lineHeight)
		if draw {
			ly := y + used
			for _, ln := range lines {
				lh := ln.size * ptToMM * lineHeight
				w.drawLine(ln, x0, avail, ly, lh, s.Align)
				ly += lh
			}
		}
		used += textH
	}
	return used
}

func (w *writer) table(b block, base resolvedStyle, lineHeight float64) {
	columns := 0
	for _, row := range b.Rows {
		n := 0
		for _, c := range row {
			n += max(c.Colspan, 1)
		}
		columns = max(columns, n)
	}
	if columns == 0 {
		return
	}
	total := w.right - w.left
	widths := make([]float64, columns)
	for i := range widths {
		widths[i] = total / float64(columns)
	}
	if b.Plain && columns == 2 {
		widths[0], widths[1] = total*0.68, total*0.32
	}
	padX, padY := 2.0, 1.4
	cellBase := base
	if !b.Signature {
		cellBase.size = math.Max(8, base.size-1)
		lineHeight = math.Min(lineHeight, 1.3)
	}
	if b.Signature {
		padX, padY = 3, 0
		w.y += 4
	}
	for _, row := range b.Rows {
		type laid struct {
			x, width float64
			lines    []line
			c        cell
			style    resolvedStyle
		}
		cells := []laid{}
		x := w.left
		col := 0
		rowH := 0.0
		textRowH := 0.0
		for _, c := range row {
			span := max(c.Colspan, 1)
			cw := 0.0
			for k := col; k < min(col+span, columns); k++ {
				cw += widths[k]
			}
			col += span
			style := cellBase
			if c.Header {
				style.bold = true
			}
			h, lines := w.measure(c.Runs, style, cw-2*padX, lineHeight)
			textRowH = math.Max(textRowH, h+2*padY)
			if c.Signoff != nil {
				if h > 0 {
					h++
				}
				h += w.signoff(c.Signoff, 0, cw-2*padX, 0, style, lineHeight, false)
			}
			rowH = math.Max(rowH, h+2*padY)
			cells = append(cells, laid{x: x, width: cw, lines: lines, c: c, style: style})
			x += cw
		}
		if b.Signature {
			// room for the signature and the company stamp (drawn there when configured)
			rowH = math.Max(textRowH+26, rowH+2)
		}
		w.ensure(rowH)
		for _, lc := range cells {
			if !b.Signature && !b.Borderless {
				w.f.SetLineWidth(0.2)
				w.setDrawColor(colorBorder)
				style := "D"
				if lc.c.Header {
					w.setFillColor(colorHeadBg)
					style = "FD"
				}
				w.f.Rect(lc.x, w.y, lc.width, rowH, style)
			}
			y := w.y + padY
			for _, ln := range lc.lines {
				height := ln.size * ptToMM * lineHeight
				w.drawLine(ln, lc.x+padX, lc.width-2*padX, y, height, lc.c.Align)
				y += height
			}
			if lc.c.Signoff != nil {
				if len(lc.lines) > 0 {
					y++
				}
				w.signoff(lc.c.Signoff, lc.x+padX, lc.width-2*padX, y, lc.style, lineHeight, true)
			}
		}
		w.y += rowH
	}
	w.y += 8 * ptToMM
}

func (w *writer) output(title string) (PDF, error) {
	w.f.SetTitle(title, true)
	if w.f.PageCount() == 0 {
		w.newPage()
	}
	var buf bytes.Buffer
	if err := w.f.Output(&buf); err != nil {
		return PDF{}, fmt.Errorf("génération du PDF: %w", err)
	}
	if buf.Len() == 0 {
		return PDF{}, errors.New("PDF vide")
	}
	return PDF{Title: title, Data: buf.Bytes(), Pages: w.f.PageCount()}, nil
}

// RenderPDF produces the A4 PDF of an HR document (vector text, letterhead,
// legal footer and page numbers).
func RenderPDF(request Request) (PDF, error) {
	p, err := prepare(request)
	if err != nil {
		return PDF{}, err
	}
	w := newWriter(p.page, request.Company, request.Letterhead, !p.page.HideHeader, !p.page.HideFooter)
	w.newPage()
	w.blocks(p.resolvedBlocks())
	return w.output(p.title)
}
