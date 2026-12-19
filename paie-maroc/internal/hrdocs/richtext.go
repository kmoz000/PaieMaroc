package hrdocs

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html"
	"image"
	"math"
	"regexp"
	"strconv"
	"strings"

	nethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Rich-text templates are stored as a strict HTML subset produced by the
// template editor. Everything that reaches the PDF or the preview goes through
// SanitizeHTML first: unknown elements are unwrapped (their text is kept),
// dangerous ones (script, style, iframe…) are dropped with their content, and
// only a short list of attributes and CSS properties survives.
//
// Allowed elements: p, h1–h3, strong, em, u, s, ul, ol, li, table, tbody, tr,
// td, th, br, hr, span, img, the page break <div data-page-break="true"> and
// the stamp/signature block <div data-doc-asset> (sanitizeDocAsset).
// Allowed attributes: style (filtered), data-placeholder (span), colspan (td/th),
// data-borders="none" (table), data-logo / src (img, data: PNG or JPEG only,
// size-capped) and the data-doc-asset attributes listed in sanitizeDocAsset.
// Allowed CSS: text-align, font-family (FontFamilies), font-size (pt/px),
// color and background-color (hex or rgb()), line-height (unitless),
// margin-left (px, indentation) and width (px, images only).

// FontFamilies are the print-safe fonts the editor offers. They map to the
// PDF base-14 fonts, which share their metrics (Arial≈Helvetica, Times New
// Roman≈Times, Courier New≈Courier), so editor pagination matches the PDF.
var FontFamilies = []string{"Arial", "Helvetica", "Times New Roman", "Georgia", "Courier New"}

const (
	maxImageBytes    = 600 * 1024 // decoded size of one embedded image
	maxBodyBytes     = 2_000_000
	defaultFontSize  = 11.0
	defaultLineScale = 1.35
)

var (
	hexColorPattern = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)
	rgbColorPattern = regexp.MustCompile(`^rgba?\(\s*(\d{1,3})\s*,\s*(\d{1,3})\s*,\s*(\d{1,3})\s*(?:,\s*[0-9.]+\s*)?\)$`)
	placeholderKey  = regexp.MustCompile(`^[a-z_.]{2,40}$`)
	dataImagePrefix = regexp.MustCompile(`^data:image/(png|jpeg|jpg);base64,`)
)

var droppedElements = map[atom.Atom]bool{
	atom.Script: true, atom.Style: true, atom.Iframe: true, atom.Object: true, atom.Embed: true,
	atom.Svg: true, atom.Math: true, atom.Template: true, atom.Head: true, atom.Title: true,
	atom.Noscript: true, atom.Form: true, atom.Input: true, atom.Button: true, atom.Select: true,
	atom.Textarea: true, atom.Link: true, atom.Meta: true, atom.Base: true, atom.Frame: true,
	atom.Frameset: true, atom.Applet: true, atom.Audio: true, atom.Video: true, atom.Canvas: true,
}

var blockAtoms = map[atom.Atom]bool{
	atom.P: true, atom.H1: true, atom.H2: true, atom.H3: true, atom.Ul: true, atom.Ol: true,
	atom.Li: true, atom.Table: true, atom.Tbody: true, atom.Tr: true, atom.Td: true, atom.Th: true,
	atom.Hr: true, atom.Div: true,
}

// SanitizeHTML returns the allow-listed form of a rich-text template body.
func SanitizeHTML(input string) string {
	if len(input) > maxBodyBytes {
		input = input[:maxBodyBytes]
	}
	context := &nethtml.Node{Type: nethtml.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := nethtml.ParseFragment(strings.NewReader(input), context)
	if err != nil {
		return "<p>" + html.EscapeString(input) + "</p>"
	}
	root := &nethtml.Node{Type: nethtml.ElementNode, Data: "div", DataAtom: atom.Div}
	for _, node := range nodes {
		for _, clean := range sanitizeNode(node) {
			root.AppendChild(clean)
		}
	}
	wrapLooseInline(root)
	var buf bytes.Buffer
	for child := root.FirstChild; child != nil; child = child.NextSibling {
		_ = nethtml.Render(&buf, child)
	}
	return buf.String()
}

// wrapLooseInline puts top-level text and inline elements into paragraphs.
func wrapLooseInline(root *nethtml.Node) {
	var current *nethtml.Node
	for child := root.FirstChild; child != nil; {
		next := child.NextSibling
		isBlock := child.Type == nethtml.ElementNode && blockAtoms[child.DataAtom]
		if child.Type == nethtml.ElementNode && child.DataAtom == atom.Img {
			isBlock = false
		}
		if isBlock {
			current = nil
		} else {
			if child.Type == nethtml.TextNode && strings.TrimSpace(child.Data) == "" && current == nil {
				root.RemoveChild(child)
				child = next
				continue
			}
			if current == nil {
				current = &nethtml.Node{Type: nethtml.ElementNode, Data: "p", DataAtom: atom.P}
				root.InsertBefore(current, child)
			}
			root.RemoveChild(child)
			current.AppendChild(child)
		}
		child = next
	}
}

func element(tag atom.Atom) *nethtml.Node {
	return &nethtml.Node{Type: nethtml.ElementNode, Data: tag.String(), DataAtom: tag}
}

func sanitizeChildren(node *nethtml.Node, into *nethtml.Node) {
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		for _, clean := range sanitizeNode(child) {
			into.AppendChild(clean)
		}
	}
}

func unwrap(node *nethtml.Node) []*nethtml.Node {
	holder := element(atom.Div)
	sanitizeChildren(node, holder)
	out := []*nethtml.Node{}
	for child := holder.FirstChild; child != nil; {
		next := child.NextSibling
		holder.RemoveChild(child)
		out = append(out, child)
		child = next
	}
	return out
}

func sanitizeNode(node *nethtml.Node) []*nethtml.Node {
	switch node.Type {
	case nethtml.TextNode:
		return []*nethtml.Node{{Type: nethtml.TextNode, Data: node.Data}}
	case nethtml.ElementNode:
	default:
		return nil
	}
	if droppedElements[node.DataAtom] {
		return nil
	}
	tag := node.DataAtom
	switch tag {
	case atom.B:
		tag = atom.Strong
	case atom.I:
		tag = atom.Em
	case atom.Strike, atom.Del:
		tag = atom.S
	case atom.Thead, atom.Tfoot:
		tag = atom.Tbody
	case atom.H4, atom.H5, atom.H6:
		tag = atom.H3
	case atom.Blockquote, atom.Pre, atom.Section, atom.Article, atom.Header, atom.Footer:
		tag = atom.P
	case atom.Mark, atom.Font, atom.Sub, atom.Sup, atom.Small, atom.Code, atom.Label:
		tag = atom.Span
	}
	attrs := attrMap(node)
	switch tag {
	case atom.Div:
		if attrs["data-page-break"] != "" || strings.Contains(attrs["class"], "page-break") {
			out := element(atom.Div)
			out.Attr = []nethtml.Attribute{{Key: "data-page-break", Val: "true"}}
			return []*nethtml.Node{out}
		}
		if _, ok := attrs["data-doc-asset"]; ok {
			return sanitizeDocAsset(attrs)
		}
		return unwrap(node)
	case atom.Br, atom.Hr:
		return []*nethtml.Node{element(tag)}
	case atom.Img:
		return sanitizeImage(attrs)
	case atom.P, atom.H1, atom.H2, atom.H3, atom.Li, atom.Ul, atom.Ol, atom.Table, atom.Tbody, atom.Tr,
		atom.Td, atom.Th, atom.Strong, atom.Em, atom.U, atom.S, atom.Span:
	default:
		return unwrap(node)
	}
	out := element(tag)
	if tag == atom.Span && attrs["data-placeholder"] != "" {
		key := strings.TrimSpace(attrs["data-placeholder"])
		if !placeholderKey.MatchString(key) {
			return []*nethtml.Node{{Type: nethtml.TextNode, Data: ""}}
		}
		out.Attr = append(out.Attr, nethtml.Attribute{Key: "data-placeholder", Val: key})
		if style := cleanStyle(attrs["style"], tag); style != "" {
			out.Attr = append(out.Attr, nethtml.Attribute{Key: "style", Val: style})
		}
		out.AppendChild(&nethtml.Node{Type: nethtml.TextNode, Data: "{{" + key + "}}"})
		return []*nethtml.Node{out}
	}
	if node.DataAtom == atom.Mark && attrs["data-color"] != "" && !strings.Contains(attrs["style"], "background") {
		attrs["style"] += ";background-color:" + attrs["data-color"]
	}
	if node.DataAtom == atom.Mark && !strings.Contains(attrs["style"], "background") {
		attrs["style"] += ";background-color:#fff176"
	}
	if node.DataAtom == atom.Font && attrs["color"] != "" {
		attrs["style"] += ";color:" + attrs["color"]
	}
	if style := cleanStyle(attrs["style"], tag); style != "" {
		out.Attr = append(out.Attr, nethtml.Attribute{Key: "style", Val: style})
	}
	if tag == atom.Td || tag == atom.Th {
		if span, err := strconv.Atoi(attrs["colspan"]); err == nil && span > 1 && span <= 20 {
			out.Attr = append(out.Attr, nethtml.Attribute{Key: "colspan", Val: strconv.Itoa(span)})
		}
	}
	if tag == atom.Table && attrs["data-borders"] == "none" {
		out.Attr = append(out.Attr, nethtml.Attribute{Key: "data-borders", Val: "none"})
	}
	sanitizeChildren(node, out)
	if tag == atom.Table {
		normalizeTable(out)
	}
	return []*nethtml.Node{out}
}

// normalizeTable keeps only rows (wrapped in a single tbody) and cells.
func normalizeTable(table *nethtml.Node) {
	body := element(atom.Tbody)
	var collect func(*nethtml.Node)
	collect = func(n *nethtml.Node) {
		for child := n.FirstChild; child != nil; {
			next := child.NextSibling
			switch {
			case child.Type == nethtml.ElementNode && child.DataAtom == atom.Tr:
				n.RemoveChild(child)
				row := element(atom.Tr)
				for cell := child.FirstChild; cell != nil; {
					nextCell := cell.NextSibling
					child.RemoveChild(cell)
					if cell.Type == nethtml.ElementNode && (cell.DataAtom == atom.Td || cell.DataAtom == atom.Th) {
						row.AppendChild(cell)
					}
					cell = nextCell
				}
				if row.FirstChild != nil {
					body.AppendChild(row)
				}
			case child.Type == nethtml.ElementNode && child.DataAtom == atom.Tbody:
				collect(child)
			}
			child = next
		}
	}
	collect(table)
	for child := table.FirstChild; child != nil; {
		next := child.NextSibling
		table.RemoveChild(child)
		child = next
	}
	table.AppendChild(body)
}

// Stamp and signature blocks reference the letterhead assets by id; the image
// bytes never live in the template:
//
//	<div data-doc-asset="cachet|signature" data-width-mm="15–90"
//	     data-align="left|center|right" data-signatory="id"
//	     data-with-cachet="true" data-caption="true"></div>
//
// data-signatory, data-with-cachet and data-caption apply to signatures only.
const (
	minAssetWidthMM = 15
	maxAssetWidthMM = 90
)

var assetDefaultWidthMM = map[string]int{"cachet": 40, "signature": 50}

func sanitizeDocAsset(attrs map[string]string) []*nethtml.Node {
	kind := strings.TrimSpace(attrs["data-doc-asset"])
	if _, ok := assetDefaultWidthMM[kind]; !ok {
		return nil
	}
	width := assetDefaultWidthMM[kind]
	if f, err := strconv.ParseFloat(strings.TrimSpace(attrs["data-width-mm"]), 64); err == nil && !math.IsNaN(f) {
		width = int(math.Round(math.Max(minAssetWidthMM, math.Min(maxAssetWidthMM, f))))
	}
	align := "left"
	switch attrs["data-align"] {
	case "center", "right":
		align = attrs["data-align"]
	}
	out := element(atom.Div)
	out.Attr = []nethtml.Attribute{{Key: "data-doc-asset", Val: kind}, {Key: "data-width-mm", Val: strconv.Itoa(width)}, {Key: "data-align", Val: align}}
	if kind == "signature" {
		if id := strings.TrimSpace(attrs["data-signatory"]); signatoryIDPattern.MatchString(id) {
			out.Attr = append(out.Attr, nethtml.Attribute{Key: "data-signatory", Val: id})
		}
		if attrs["data-with-cachet"] == "true" {
			out.Attr = append(out.Attr, nethtml.Attribute{Key: "data-with-cachet", Val: "true"})
		}
		if attrs["data-caption"] == "true" {
			out.Attr = append(out.Attr, nethtml.Attribute{Key: "data-caption", Val: "true"})
		}
	}
	return []*nethtml.Node{out}
}

func sanitizeImage(attrs map[string]string) []*nethtml.Node {
	out := element(atom.Img)
	if attrs["data-logo"] != "" {
		out.Attr = append(out.Attr, nethtml.Attribute{Key: "data-logo", Val: "company"})
	} else {
		src := strings.TrimSpace(attrs["src"])
		match := dataImagePrefix.FindStringSubmatch(src)
		if match == nil {
			return nil
		}
		payload := src[len(match[0]):]
		decoded, err := base64.StdEncoding.DecodeString(payload)
		if err != nil || len(decoded) == 0 || len(decoded) > maxImageBytes {
			return nil
		}
		// The bytes must really be a PNG or JPEG (a renamed file would break
		// the PDF writer); the declared type is replaced by the sniffed one.
		_, kind, err := image.DecodeConfig(bytes.NewReader(decoded))
		if err != nil || (kind != "png" && kind != "jpeg") {
			return nil
		}
		out.Attr = append(out.Attr, nethtml.Attribute{Key: "src", Val: "data:image/" + kind + ";base64," + payload})
	}
	if style := cleanStyle(attrs["style"], atom.Img); style != "" {
		out.Attr = append(out.Attr, nethtml.Attribute{Key: "style", Val: style})
	} else if width, err := strconv.Atoi(attrs["width"]); err == nil && width > 0 {
		out.Attr = append(out.Attr, nethtml.Attribute{Key: "style", Val: fmt.Sprintf("width:%dpx", min(width, 700))})
	}
	return []*nethtml.Node{out}
}

func attrMap(node *nethtml.Node) map[string]string {
	out := map[string]string{}
	for _, a := range node.Attr {
		out[strings.ToLower(a.Key)] = a.Val
	}
	return out
}

// cleanStyle keeps the allowed CSS declarations, normalised.
func cleanStyle(style string, tag atom.Atom) string {
	block := tag == atom.P || tag == atom.H1 || tag == atom.H2 || tag == atom.H3 || tag == atom.Li || tag == atom.Td || tag == atom.Th
	parts := []string{}
	seen := map[string]bool{}
	for _, declaration := range strings.Split(style, ";") {
		name, value, ok := strings.Cut(declaration, ":")
		if !ok {
			continue
		}
		name = strings.ToLower(strings.TrimSpace(name))
		value = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(value), "!important"))
		if name == "font-family" {
			value = strings.NewReplacer(`"`, "", "'", "").Replace(value)
		}
		if seen[name] || strings.ContainsAny(value, "\\<>{}\"'`") || strings.Contains(strings.ToLower(value), "url(") ||
			strings.Contains(strings.ToLower(value), "expression") {
			continue
		}
		clean := ""
		switch name {
		case "text-align":
			if block {
				switch strings.ToLower(value) {
				case "left", "center", "right", "justify":
					clean = strings.ToLower(value)
				}
			}
		case "font-family":
			if tag != atom.Img {
				clean = normalizeFontName(value)
				if clean != "" {
					clean = "'" + clean + "'"
				}
			}
		case "font-size":
			if pt := parseFontSize(value); pt > 0 && tag != atom.Img {
				clean = strconv.FormatFloat(pt, 'f', -1, 64) + "pt"
			}
		case "color", "background-color":
			if tag != atom.Img {
				clean = normalizeColor(value)
			}
		case "line-height":
			if f, err := strconv.ParseFloat(value, 64); err == nil && f >= 0.8 && f <= 3 && block {
				clean = strconv.FormatFloat(math.Round(f*100)/100, 'f', -1, 64)
			}
		case "margin-left":
			if px := parsePx(value); px > 0 && px <= 400 && block {
				clean = strconv.Itoa(int(math.Round(px))) + "px"
			}
		case "width":
			if px := parsePx(value); px > 0 && tag == atom.Img {
				clean = strconv.Itoa(int(math.Min(700, math.Round(px)))) + "px"
			}
		}
		if clean != "" {
			seen[name] = true
			parts = append(parts, name+":"+clean)
		}
	}
	return strings.Join(parts, ";")
}

func normalizeFontName(value string) string {
	first := strings.TrimSpace(strings.Split(value, ",")[0])
	first = strings.Trim(first, `'" `)
	for _, family := range FontFamilies {
		if strings.EqualFold(family, first) {
			return family
		}
	}
	switch strings.ToLower(first) {
	case "sans-serif", "calibri", "verdana", "segoe ui", "liberation sans", "inter", "aptos":
		return "Arial"
	case "serif", "cambria", "times", "liberation serif", "garamond", "book antiqua":
		return "Times New Roman"
	case "monospace", "courier", "consolas":
		return "Courier New"
	}
	return ""
}

func parseFontSize(value string) float64 {
	value = strings.ToLower(strings.TrimSpace(value))
	var number float64
	var err error
	switch {
	case strings.HasSuffix(value, "pt"):
		number, err = strconv.ParseFloat(strings.TrimSuffix(value, "pt"), 64)
	case strings.HasSuffix(value, "px"):
		number, err = strconv.ParseFloat(strings.TrimSuffix(value, "px"), 64)
		number *= 0.75
	default:
		return 0
	}
	if err != nil || number < 6 || number > 48 {
		return 0
	}
	return math.Round(number*2) / 2
}

func parsePx(value string) float64 {
	value = strings.ToLower(strings.TrimSpace(value))
	if !strings.HasSuffix(value, "px") {
		return 0
	}
	number, err := strconv.ParseFloat(strings.TrimSuffix(value, "px"), 64)
	if err != nil || number < 0 {
		return 0
	}
	return number
}

func normalizeColor(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if hexColorPattern.MatchString(value) {
		if len(value) == 4 {
			return "#" + strings.Repeat(value[1:2], 2) + strings.Repeat(value[2:3], 2) + strings.Repeat(value[3:4], 2)
		}
		return value
	}
	if match := rgbColorPattern.FindStringSubmatch(value); match != nil {
		out := "#"
		for _, part := range match[1:4] {
			n, _ := strconv.Atoi(part)
			out += fmt.Sprintf("%02x", min(n, 255))
		}
		return out
	}
	return ""
}

// LegacyToHTML converts the original plain-text template format (blank lines
// between paragraphs, **bold**, {{key}}) to the rich-text subset.
func LegacyToHTML(body string) string {
	var out strings.Builder
	for _, paragraph := range regexp.MustCompile(`\n\s*\n`).Split(strings.ReplaceAll(body, "\r\n", "\n"), -1) {
		paragraph = strings.TrimSpace(paragraph)
		if paragraph == "" {
			continue
		}
		escaped := html.EscapeString(paragraph)
		escaped = boldPattern.ReplaceAllString(escaped, "<strong>$1</strong>")
		escaped = placeholderPattern.ReplaceAllString(escaped, `<span data-placeholder="$1">{{$1}}</span>`)
		escaped = strings.ReplaceAll(escaped, "\n", "<br>")
		out.WriteString(`<p style="text-align:justify">` + escaped + "</p>")
	}
	return out.String()
}

// TemplateHTML returns the sanitized rich-text body of any template.
func TemplateHTML(t Template) string {
	if t.Format != FormatHTML {
		return LegacyToHTML(t.Body)
	}
	return SanitizeHTML(t.Body)
}

// ---------- Block model shared by the PDF writer ----------

type runStyle struct {
	Bold, Italic, Underline, Strike bool
	Font                            string  // one of FontFamilies, "" = inherit
	Size                            float64 // pt, 0 = inherit
	Color, Background               string  // #rrggbb
}

type run struct {
	Text        string
	Style       runStyle
	Placeholder string
	Break       bool
}

type blockKind int

const (
	blockParagraph blockKind = iota
	blockHeading1
	blockHeading2
	blockHeading3
	blockListItem
	blockRule
	blockPageBreak
	blockTable
	blockImage
	blockAsset // stamp / signature (resolved to Signoff by resolvedBlocks)
)

// assetRef is a parsed <div data-doc-asset>.
type assetRef struct {
	Kind      string // cachet | signature
	Signatory string // "" = default (first) signatory
	WidthMM   float64
	Align     string // left | center | right
	WithStamp bool
	Caption   bool
}

// signoff is a resolved stamp/signature group: the images to draw (nil when
// not configured) and the caption printed under them.
type signoff struct {
	Signature, Stamp     []byte // PNG
	SignatureMM, StampMM float64
	Name, Title          string
	Align                string
}

func (s *signoff) empty() bool {
	return s == nil || (len(s.Signature) == 0 && len(s.Stamp) == 0 && s.Name == "" && s.Title == "")
}

type cell struct {
	Header  bool
	Colspan int
	Align   string
	Runs    []run
	Asset   *assetRef // stamp/signature placed in the cell (drawn under the text)
	Signoff *signoff
}

type block struct {
	Kind       blockKind
	Align      string
	LineHeight float64
	IndentPx   float64
	Runs       []run
	// lists
	Ordered bool
	Number  int
	Level   int
	// tables
	Rows       [][]cell
	Plain      bool // generated tables (salary/STC) use the default look
	Signature  bool // signature block (two columns, kept together)
	Borderless bool // <table data-borders="none">: layout table, no rules
	// images
	ImageData []byte
	ImageType string // PNG or JPG
	ImageLogo bool
	WidthPx   float64
	// stamp / signature
	Asset   *assetRef
	Signoff *signoff
}

// parseBlocks reads sanitized HTML into blocks.
func parseBlocks(sanitized string) []block {
	context := &nethtml.Node{Type: nethtml.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := nethtml.ParseFragment(strings.NewReader(sanitized), context)
	if err != nil {
		return nil
	}
	p := &blockParser{}
	for _, node := range nodes {
		p.node(node, 0)
	}
	return p.out
}

type blockParser struct {
	out []block
}

func styleOf(node *nethtml.Node) map[string]string {
	out := map[string]string{}
	for _, declaration := range strings.Split(attrMap(node)["style"], ";") {
		if name, value, ok := strings.Cut(declaration, ":"); ok {
			out[strings.TrimSpace(name)] = strings.Trim(strings.TrimSpace(value), "'")
		}
	}
	return out
}

func (p *blockParser) node(node *nethtml.Node, level int) {
	if node.Type != nethtml.ElementNode {
		if node.Type == nethtml.TextNode && strings.TrimSpace(node.Data) != "" {
			p.out = append(p.out, block{Kind: blockParagraph, Runs: splitText(node.Data, runStyle{})})
		}
		return
	}
	css := styleOf(node)
	switch node.DataAtom {
	case atom.P, atom.H1, atom.H2, atom.H3:
		kind := map[atom.Atom]blockKind{atom.P: blockParagraph, atom.H1: blockHeading1, atom.H2: blockHeading2, atom.H3: blockHeading3}[node.DataAtom]
		p.paragraph(node, block{Kind: kind, Align: css["text-align"], LineHeight: atof(css["line-height"]), IndentPx: parsePx(css["margin-left"])})
	case atom.Ul, atom.Ol:
		number := 0
		for li := node.FirstChild; li != nil; li = li.NextSibling {
			if li.Type != nethtml.ElementNode || li.DataAtom != atom.Li {
				continue
			}
			number++
			first := true
			liCSS := styleOf(li)
			for child := li.FirstChild; child != nil; child = child.NextSibling {
				if child.Type == nethtml.ElementNode && (child.DataAtom == atom.Ul || child.DataAtom == atom.Ol) {
					p.node(child, level+1)
					continue
				}
				if child.Type == nethtml.ElementNode && child.DataAtom == atom.Div { // stamp/signature, page break
					p.node(child, level)
					continue
				}
				template := block{Kind: blockListItem, Ordered: node.DataAtom == atom.Ol, Number: number, Level: level, Align: liCSS["text-align"]}
				if !first {
					template.Number = -1 // continuation paragraph: no marker
				}
				if child.Type == nethtml.ElementNode && child.DataAtom == atom.P {
					c := styleOf(child)
					if c["text-align"] != "" {
						template.Align = c["text-align"]
					}
					template.LineHeight = atof(c["line-height"])
					p.paragraph(child, template)
				} else {
					holder := element(atom.P)
					holder.AppendChild(cloneShallowTree(child))
					p.paragraph(holder, template)
				}
				first = false
			}
		}
	case atom.Table:
		p.table(node)
	case atom.Hr:
		p.out = append(p.out, block{Kind: blockRule})
	case atom.Div:
		attrs := attrMap(node)
		if attrs["data-page-break"] != "" {
			p.out = append(p.out, block{Kind: blockPageBreak})
		} else if attrs["data-doc-asset"] != "" {
			width, _ := strconv.ParseFloat(attrs["data-width-mm"], 64)
			p.out = append(p.out, block{Kind: blockAsset, Align: attrs["data-align"], Asset: &assetRef{
				Kind: attrs["data-doc-asset"], Signatory: attrs["data-signatory"], WidthMM: width, Align: attrs["data-align"],
				WithStamp: attrs["data-with-cachet"] == "true", Caption: attrs["data-caption"] == "true"}})
		}
	case atom.Img:
		p.image(node)
	default:
		holder := element(atom.P)
		holder.AppendChild(cloneShallowTree(node))
		p.paragraph(holder, block{Kind: blockParagraph})
	}
}

func cloneShallowTree(node *nethtml.Node) *nethtml.Node {
	clone := &nethtml.Node{Type: node.Type, Data: node.Data, DataAtom: node.DataAtom, Attr: append([]nethtml.Attribute(nil), node.Attr...)}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		clone.AppendChild(cloneShallowTree(child))
	}
	return clone
}

func atof(value string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimSpace(value), 64)
	return f
}

func (p *blockParser) image(node *nethtml.Node) {
	attrs := attrMap(node)
	b := block{Kind: blockImage, WidthPx: parsePx(styleOf(node)["width"])}
	if attrs["data-logo"] != "" {
		b.ImageLogo = true
	} else if match := dataImagePrefix.FindStringSubmatch(attrs["src"]); match != nil {
		data, err := base64.StdEncoding.DecodeString(attrs["src"][len(match[0]):])
		if err != nil {
			return
		}
		b.ImageData = data
		b.ImageType = "PNG"
		if match[1] != "png" {
			b.ImageType = "JPG"
		}
	} else {
		return
	}
	p.out = append(p.out, b)
}

// paragraph collects the inline runs of node; images inside split the paragraph.
func (p *blockParser) paragraph(node *nethtml.Node, template block) {
	current := template
	flush := func() {
		if len(current.Runs) > 0 || current.Kind != blockParagraph {
			p.out = append(p.out, current)
		} else {
			// empty paragraph = blank line, as in the editor
			current.Runs = []run{{Text: ""}}
			p.out = append(p.out, current)
		}
	}
	var walk func(n *nethtml.Node, style runStyle)
	walk = func(n *nethtml.Node, style runStyle) {
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			switch child.Type {
			case nethtml.TextNode:
				current.Runs = append(current.Runs, splitText(child.Data, style)...)
			case nethtml.ElementNode:
				s := style
				css := styleOf(child)
				switch child.DataAtom {
				case atom.Strong:
					s.Bold = true
				case atom.Em:
					s.Italic = true
				case atom.U:
					s.Underline = true
				case atom.S:
					s.Strike = true
				case atom.Br:
					current.Runs = append(current.Runs, run{Break: true, Style: style})
					continue
				case atom.Img:
					if len(current.Runs) > 0 {
						p.out = append(p.out, current)
					}
					p.image(child)
					if last := len(p.out) - 1; last >= 0 && p.out[last].Kind == blockImage {
						p.out[last].Align = template.Align // an image follows its paragraph's alignment, as in the editor
					}
					current = template
					current.Runs = nil
					if current.Kind == blockListItem {
						current.Number = -1
					}
					continue
				}
				if f := css["font-family"]; f != "" {
					s.Font = f
				}
				if size := parseFontSize(css["font-size"]); size > 0 {
					s.Size = size
				}
				if c := css["color"]; c != "" {
					s.Color = c
				}
				if c := css["background-color"]; c != "" {
					s.Background = c
				}
				if key := attrMap(child)["data-placeholder"]; key != "" && child.DataAtom == atom.Span {
					current.Runs = append(current.Runs, run{Placeholder: key, Style: s})
					continue
				}
				walk(child, s)
			}
		}
	}
	walk(node, runStyle{})
	if len(current.Runs) == 0 && len(p.out) > 0 && p.out[len(p.out)-1].Kind == blockImage && node.FirstChild != nil {
		return
	}
	flush()
}

// splitText turns literal {{key}} tokens into placeholder runs.
func splitText(text string, style runStyle) []run {
	text = strings.ReplaceAll(text, "\u00a0", " ")
	out := []run{}
	last := 0
	for _, loc := range placeholderPattern.FindAllStringSubmatchIndex(text, -1) {
		if loc[0] > last {
			out = append(out, run{Text: text[last:loc[0]], Style: style})
		}
		out = append(out, run{Placeholder: text[loc[2]:loc[3]], Style: style})
		last = loc[1]
	}
	if last < len(text) {
		out = append(out, run{Text: text[last:], Style: style})
	}
	return out
}

func (p *blockParser) table(node *nethtml.Node) {
	b := block{Kind: blockTable, Borderless: attrMap(node)["data-borders"] == "none"}
	var rows func(*nethtml.Node)
	rows = func(n *nethtml.Node) {
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if child.Type != nethtml.ElementNode {
				continue
			}
			switch child.DataAtom {
			case atom.Tbody:
				rows(child)
			case atom.Tr:
				row := []cell{}
				for c := child.FirstChild; c != nil; c = c.NextSibling {
					if c.Type != nethtml.ElementNode || (c.DataAtom != atom.Td && c.DataAtom != atom.Th) {
						continue
					}
					span, _ := strconv.Atoi(attrMap(c)["colspan"])
					sub := &blockParser{}
					holder := element(atom.Div)
					for inner := c.FirstChild; inner != nil; inner = inner.NextSibling {
						holder.AppendChild(cloneShallowTree(inner))
					}
					// Inline content directly in the cell becomes one paragraph.
					hasBlock := false
					for inner := holder.FirstChild; inner != nil; inner = inner.NextSibling {
						if inner.Type == nethtml.ElementNode && blockAtoms[inner.DataAtom] {
							hasBlock = true
						}
					}
					if hasBlock {
						for inner := holder.FirstChild; inner != nil; inner = inner.NextSibling {
							sub.node(inner, 0)
						}
					} else {
						holder.Data, holder.DataAtom = "p", atom.P
						sub.paragraph(holder, block{Kind: blockParagraph})
					}
					out := cell{Header: c.DataAtom == atom.Th, Colspan: max(span, 1), Align: styleOf(c)["text-align"]}
					texts := 0
					for _, inner := range sub.out {
						if inner.Kind == blockAsset {
							if out.Asset == nil { // one stamp/signature per cell (the editor allows one)
								out.Asset = inner.Asset
							}
							continue
						}
						if inner.Kind == blockImage {
							continue // images are not drawn in cells (the editor does not offer them there)
						}
						if texts > 0 {
							out.Runs = append(out.Runs, run{Break: true})
						}
						texts++
						if out.Align == "" {
							out.Align = inner.Align
						}
						out.Runs = append(out.Runs, inner.Runs...)
					}
					row = append(row, out)
				}
				if len(row) > 0 {
					b.Rows = append(b.Rows, row)
				}
			}
		}
	}
	rows(node)
	if len(b.Rows) > 0 {
		p.out = append(p.out, b)
	}
}

// templatePlaceholders lists the placeholder keys used by a sanitized body.
func templatePlaceholders(sanitized string) []string {
	keys := []string{}
	seen := map[string]bool{}
	var visit func(blocks []block)
	addRuns := func(runs []run) {
		for _, r := range runs {
			if r.Placeholder != "" && !seen[r.Placeholder] {
				seen[r.Placeholder] = true
				keys = append(keys, r.Placeholder)
			}
		}
	}
	visit = func(blocks []block) {
		for _, b := range blocks {
			addRuns(b.Runs)
			for _, row := range b.Rows {
				for _, c := range row {
					addRuns(c.Runs)
				}
			}
		}
	}
	visit(parseBlocks(sanitized))
	return keys
}
