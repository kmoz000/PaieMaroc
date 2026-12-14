package hrdocs

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"math"
	"strings"
	"time"
)

// prepared is a request resolved against its template: placeholder values and
// the generated blocks (tables, signatures) shared by the HTML and PDF output.
type prepared struct {
	title     string
	page      PageSetup
	sanitized string
	values    map[string]string
	generated map[string][]block
	request   Request
}

var reasonLabels = map[string]string{
	ReasonResignation: "démission",
	ReasonDismissal:   "licenciement",
	ReasonEndOfCDD:    "fin de contrat à durée déterminée",
	ReasonAgreement:   "rupture d'un commun accord",
	ReasonRetirement:  "départ à la retraite",
}

func textRuns(text string, style runStyle) []run { return []run{{Text: text, Style: style}} }

func plainCell(text string, header bool, align string) cell {
	return cell{Header: header, Colspan: 1, Align: align, Runs: textRuns(text, runStyle{Bold: header})}
}

func salaryBlock(gross, net int64) block {
	rows := [][]cell{
		{plainCell("Élément", true, ""), plainCell("Montant mensuel", true, "right")},
		{plainCell("Salaire brut mensuel", false, ""), plainCell(mad(gross), false, "right")},
		{plainCell("Retenues légales (CNSS, AMO, CIMR, IR)", false, ""), plainCell(mad(-(gross - net)), false, "right")},
	}
	total := []cell{plainCell("Salaire net mensuel", false, ""), plainCell(mad(net), false, "right")}
	total[0].Runs[0].Style.Bold, total[1].Runs[0].Style.Bold = true, true
	return block{Kind: blockTable, Plain: true, Rows: append(rows, total)}
}

func stcBlock(s STCResult) block {
	rows := [][]cell{{plainCell("Élément", true, ""), plainCell("Montant", true, "right")}}
	add := func(label string, value int64, negative bool) {
		if value == 0 {
			return
		}
		if negative {
			value = -value
		}
		rows = append(rows, []cell{plainCell(label, false, ""), plainCell(mad(value), false, "right")})
	}
	rows = append(rows, []cell{plainCell("Salaire du dernier mois (prorata)", false, ""), plainCell(mad(s.LastSalary), false, "right")})
	add("Indemnité compensatrice de congés payés", s.LeaveIndemnity, false)
	add("Indemnité compensatrice de préavis", s.NoticeIndemnity, false)
	add(fmt.Sprintf("Indemnité de licenciement (art. 53 — %.0f h)", s.SeveranceHours), s.SeveranceIndemnity, false)
	add("Autres sommes dues", s.Other, false)
	add("Avances à déduire", s.Advances, true)
	total := []cell{plainCell("Total brut à percevoir", false, ""), plainCell(mad(s.Total), false, "right")}
	total[0].Runs[0].Style.Bold, total[1].Runs[0].Style.Bold = true, true
	return block{Kind: blockTable, Plain: true, Rows: append(rows, total)}
}

func signatureCell(lines ...run) cell {
	c := cell{Colspan: 1}
	for i, line := range lines {
		if i > 0 {
			c.Runs = append(c.Runs, run{Break: true})
		}
		c.Runs = append(c.Runs, line)
	}
	return c
}

func signatureBlock(request Request, employeeSigns bool) block {
	small := runStyle{Italic: true, Size: 8.5, Color: "#55607a"}
	employer := signatureCell(
		run{Text: "Pour " + request.Company.Name, Style: runStyle{Bold: true}},
		run{Text: orDots(request.SignatoryName)},
		run{Text: request.SignatoryTitle},
		run{Text: "Signature et cachet de l'entreprise", Style: small},
	)
	employee := cell{Colspan: 1}
	if employeeSigns {
		employee = signatureCell(
			run{Text: "Le salarié", Style: runStyle{Bold: true}},
			run{Text: strings.TrimSpace(strings.ToUpper(request.Employee.LastName) + " " + request.Employee.FirstName)},
			run{Text: "Signature précédée de la mention manuscrite « lu et approuvé » (salarié illettré : contreseing de l'inspecteur du travail, art. 74)", Style: small},
		)
	}
	return block{Kind: blockTable, Signature: true, Rows: [][]cell{{employee, employer}}}
}

func orDots(v string) string {
	if strings.TrimSpace(v) == "" {
		return "…………"
	}
	return v
}

// prepare validates the request and resolves every placeholder.
func prepare(request Request) (*prepared, error) {
	tmpl := request.Template
	if tmpl == nil {
		for _, builtin := range DefaultTemplates() {
			if builtin.ID == request.Kind {
				copy := builtin
				tmpl = &copy
			}
		}
	}
	if tmpl == nil {
		return nil, fmt.Errorf("type de document inconnu: %q", request.Kind)
	}
	if err := ValidateTemplate(*tmpl); err != nil {
		return nil, err
	}
	upgraded := UpgradeTemplate(*tmpl)
	if strings.TrimSpace(request.Employee.LastName) == "" {
		return nil, errors.New("salarié introuvable")
	}
	if strings.TrimSpace(request.Company.Name) == "" {
		return nil, errors.New("renseignez la raison sociale dans Paramètres société")
	}
	if strings.TrimSpace(request.IssueDate) == "" {
		request.IssueDate = time.Now().Format("2006-01-02")
	}
	sanitized := SanitizeHTML(upgraded.Body)
	used := map[string]bool{}
	for _, key := range templatePlaceholders(sanitized) {
		used[key] = true
	}
	needsExit := tmpl.NeedsExitDate || used["date_sortie"] || used["tableau_stc"] || used["stc.total"]
	if needsExit && strings.TrimSpace(request.ExitDate) == "" {
		return nil, errors.New("la date de sortie est obligatoire")
	}
	p := &prepared{title: tmpl.Title, page: upgraded.Page.Resolved(), sanitized: sanitized, values: map[string]string{}, generated: map[string][]block{}}
	p.generated["tableau_salaire"] = []block{salaryBlock(request.MonthlyGross, request.MonthlyNet)}
	p.generated["bloc_signature"] = []block{signatureBlock(request, false)}
	p.generated["bloc_signature_salarie"] = []block{signatureBlock(request, true)}
	if used["tableau_stc"] || used["stc.total"] || used["stc.motif"] {
		if request.STC == nil {
			return nil, errors.New("les éléments du solde de tout compte sont obligatoires")
		}
		input := *request.STC
		input.HireDate = request.Employee.HireDate
		input.ExitDate = request.ExitDate
		result, err := ComputeSTC(input)
		if err != nil {
			return nil, err
		}
		request.STCResult = &result
		p.generated["tableau_stc"] = []block{stcBlock(result)}
		p.values["stc.total"] = mad(result.Total)
		p.values["stc.motif"] = orDots(reasonLabels[input.Reason])
		p.values["anciennete"] = fmt.Sprintf("%d an(s) et %d mois", result.SeniorityYears, result.SeniorityMonths)
	}
	e := request.Employee
	poste := e.JobTitle
	if poste == "" {
		poste = "salarié(e)"
	}
	signatory := request.SignatoryName
	if request.SignatoryTitle != "" {
		signatory += ", " + request.SignatoryTitle
	}
	city := strings.TrimSpace(request.Company.City)
	if city == "" {
		city = "…………"
	}
	c := request.Company
	l := request.Letterhead
	for key, value := range map[string]string{
		"civilite": civility(e.Gender), "salarie.nom": strings.ToUpper(e.LastName), "salarie.prenom": e.FirstName,
		"salarie.matricule": orDots(e.ID), "salarie.cin": orDots(e.IdentityDocument()), "salarie.cnss": orDots(e.CNSS), "salarie.poste": poste,
		"salarie.departement": orDots(e.Department), "salarie.contrat": orDots(e.ContractType), "salarie.adresse": orDots(e.Address),
		"salarie.date_naissance": orDots(frDate(e.BirthDate)), "date_embauche": orDots(frDate(e.HireDate)),
		"date_sortie": orDots(frDate(request.ExitDate)), "salaire_brut": mad(request.MonthlyGross), "salaire_net": mad(request.MonthlyNet),
		"societe.nom": c.Name, "societe.adresse": orDots(c.Address), "societe.ville": orDots(c.City),
		"societe.ice": orDots(c.ICE), "societe.cnss": orDots(c.AffiliateCNSS), "societe.rc": orDots(c.RC), "societe.if": orDots(c.IF),
		"societe.forme": orDots(l.LegalForm), "societe.capital": orDots(capitalText(l.Capital)),
		"societe.telephone": orDots(l.Phone), "societe.email": orDots(l.Email),
		"date_document": frDate(request.IssueDate), "lieu_date": "Fait à " + city + ", le " + frDate(request.IssueDate),
		"signataire": orDots(signatory), "signataire.nom": orDots(request.SignatoryName), "signataire.qualite": orDots(request.SignatoryTitle),
		"anciennete": "…………", "stc.total": "…………", "stc.motif": "…………",
	} {
		if _, set := p.values[key]; !set {
			p.values[key] = value
		}
	}
	p.request = request
	return p, nil
}

// resolvedBlocks returns the body blocks with placeholders substituted and
// block placeholders (tables, signatures) expanded in place.
func (p *prepared) resolvedBlocks() []block {
	out := []block{}
	resolveRuns := func(runs []run) []run {
		resolved := make([]run, 0, len(runs))
		for _, r := range runs {
			if r.Placeholder != "" {
				resolved = append(resolved, run{Text: p.values[r.Placeholder], Style: r.Style})
				continue
			}
			resolved = append(resolved, r)
		}
		return resolved
	}
	for _, b := range parseBlocks(p.sanitized) {
		if b.Kind == blockTable {
			for i := range b.Rows {
				for j := range b.Rows[i] {
					b.Rows[i][j].Runs = resolveRuns(b.Rows[i][j].Runs)
				}
			}
			out = append(out, b)
			continue
		}
		current := b
		current.Runs = nil
		for _, r := range b.Runs {
			if generated, ok := p.generated[r.Placeholder]; ok {
				if hasText(current.Runs) {
					out = append(out, current)
				}
				out = append(out, generated...)
				current.Runs = nil
				if current.Kind == blockListItem {
					current.Number = -1
				}
				continue
			}
			current.Runs = append(current.Runs, r)
		}
		if len(current.Runs) > 0 && (hasText(current.Runs) || len(b.Runs) == len(current.Runs)) {
			current.Runs = resolveRuns(current.Runs)
			out = append(out, current)
		} else if len(b.Runs) == 0 {
			out = append(out, current)
		}
	}
	return out
}

func hasText(runs []run) bool {
	for _, r := range runs {
		if strings.TrimSpace(r.Text) != "" || r.Placeholder != "" {
			return true
		}
	}
	return false
}

// Render produces the HTML preview of a document.
func Render(request Request) (Document, error) {
	p, err := prepare(request)
	if err != nil {
		return Document{}, err
	}
	var body bytes.Buffer
	for _, b := range p.resolvedBlocks() {
		writeBlockHTML(&body, b)
	}
	var page bytes.Buffer
	page.WriteString(`<!doctype html><html lang="fr"><head><meta charset="utf-8"><title>` + html.EscapeString(p.title) + `</title><style>`)
	page.WriteString(fmt.Sprintf(`@page{size:A4;margin:%gmm %gmm %gmm %gmm}body{font-family:%s;font-size:%gpt;line-height:%g;color:#111827;margin:0}`,
		p.page.MarginTop, p.page.MarginRight, p.page.MarginBottom, p.page.MarginLeft, cssFont(p.page.FontFamily), p.page.FontSize, p.page.LineHeight))
	page.WriteString(`p{margin:0 0 6pt}h1{font-size:15pt;margin:10pt 0 14pt;letter-spacing:.5pt}h2{font-size:13pt;margin:10pt 0 4pt}h3{font-size:11.5pt;margin:8pt 0 3pt}` +
		`table{width:100%;border-collapse:collapse;margin:4pt 0 8pt}td,th{border:.2mm solid #c9cfdb;padding:1.5mm 2mm;font-size:.92em}th{background:#eef1f6;text-align:left}` +
		`table.sign td{border:0;width:50%;vertical-align:top;padding-bottom:22mm}.letterhead{border-bottom:.4mm solid #02522a;margin-bottom:8mm;padding-bottom:3mm}` +
		`.letterhead strong{font-size:14pt}.letterhead small,.foot{display:block;font-size:8pt;color:#55607a}.foot{margin-top:10mm;text-align:center;border-top:.2mm solid #c9cfdb;padding-top:2mm}` +
		`</style></head><body>`)
	letterhead := p.request.Letterhead.Sanitized()
	if frames := letterhead.Layout; frames.Active() {
		if !p.page.HideHeader {
			band := frames.headerFor(1)
			spacer := math.Max(p.page.MarginTop, band.HeightMM+2) - band.HeightMM
			page.WriteString(fmt.Sprintf(`<div style="margin-top:-%smm;margin-bottom:%smm">`, mmText(p.page.MarginTop), mmText(spacer)) +
				framesHTML(band, p.request.Company, letterhead, p.page, false) + `</div>`)
		}
		page.Write(body.Bytes())
		if !p.page.HideFooter && !letterhead.HideFooter {
			page.WriteString(`<div style="margin-top:8mm">` + framesHTML(frames.footerFor(1), p.request.Company, letterhead, p.page, true) + `</div>`)
		}
		page.WriteString(`</body></html>`)
		return Document{Title: p.title, HTML: page.String()}, nil
	}
	if !p.page.HideHeader {
		page.WriteString(letterheadHTML(p.request.Company, letterhead))
	}
	page.Write(body.Bytes())
	if !p.page.HideFooter && !letterhead.HideFooter {
		page.WriteString(`<div class="foot">` + html.EscapeString(FooterLine(p.request.Company, letterhead)) + `</div>`)
	}
	page.WriteString(`</body></html>`)
	return Document{Title: p.title, HTML: page.String()}, nil
}

func cssFont(family string) string {
	switch pdfFamily(family) {
	case "Times":
		return `'Times New Roman',Times,serif`
	case "Courier":
		return `'Courier New',Courier,monospace`
	}
	return `Arial,Helvetica,sans-serif`
}

func writeRunsHTML(buf *bytes.Buffer, runs []run) {
	merged := []run{}
	for _, r := range runs {
		if n := len(merged); n > 0 && !r.Break && !merged[n-1].Break && merged[n-1].Style == r.Style {
			merged[n-1].Text += r.Text
			continue
		}
		merged = append(merged, r)
	}
	for _, r := range merged {
		if r.Break {
			buf.WriteString("<br>")
			continue
		}
		text := html.EscapeString(r.Text)
		css := []string{}
		if r.Style.Font != "" {
			css = append(css, "font-family:"+cssFont(r.Style.Font))
		}
		if r.Style.Size > 0 {
			css = append(css, fmt.Sprintf("font-size:%gpt", r.Style.Size))
		}
		if r.Style.Color != "" {
			css = append(css, "color:"+r.Style.Color)
		}
		if r.Style.Background != "" {
			css = append(css, "background-color:"+r.Style.Background)
		}
		if len(css) > 0 {
			text = `<span style="` + strings.Join(css, ";") + `">` + text + `</span>`
		}
		wrap := func(tag string, on bool) {
			if on {
				text = "<" + tag + ">" + text + "</" + tag + ">"
			}
		}
		wrap("strong", r.Style.Bold)
		wrap("em", r.Style.Italic)
		wrap("u", r.Style.Underline)
		wrap("s", r.Style.Strike)
		buf.WriteString(text)
	}
}

func blockStyle(b block) string {
	css := []string{}
	if b.Align != "" {
		css = append(css, "text-align:"+b.Align)
	}
	if b.LineHeight > 0 {
		css = append(css, fmt.Sprintf("line-height:%g", b.LineHeight))
	}
	if b.IndentPx > 0 {
		css = append(css, fmt.Sprintf("margin-left:%gpx", b.IndentPx))
	}
	if b.Kind == blockListItem {
		css = append(css, fmt.Sprintf("margin-left:%dmm", 7*(b.Level+1)))
	}
	if len(css) == 0 {
		return ""
	}
	return ` style="` + strings.Join(css, ";") + `"`
}

func writeBlockHTML(buf *bytes.Buffer, b block) {
	switch b.Kind {
	case blockParagraph, blockHeading1, blockHeading2, blockHeading3, blockListItem:
		tag := map[blockKind]string{blockParagraph: "p", blockHeading1: "h1", blockHeading2: "h2", blockHeading3: "h3", blockListItem: "p"}[b.Kind]
		buf.WriteString("<" + tag + blockStyle(b) + ">")
		if b.Kind == blockListItem && b.Number >= 0 {
			if b.Ordered {
				buf.WriteString(fmt.Sprintf("%d. ", b.Number))
			} else {
				buf.WriteString("• ")
			}
		}
		writeRunsHTML(buf, b.Runs)
		buf.WriteString("</" + tag + ">\n")
	case blockRule:
		buf.WriteString("<hr>\n")
	case blockPageBreak:
		buf.WriteString(`<div style="break-after:page"></div>` + "\n")
	case blockImage:
		if len(b.ImageData) > 0 {
			buf.WriteString(`<p><img alt="" src="data:image/` + strings.ToLower(strings.Replace(b.ImageType, "JPG", "jpeg", 1)) + `;base64,` +
				encodeBase64(b.ImageData) + `"` + widthStyle(b.WidthPx) + `></p>`)
		}
	case blockTable:
		if b.Signature {
			buf.WriteString(`<table class="sign">`)
		} else {
			buf.WriteString("<table>")
		}
		for _, row := range b.Rows {
			buf.WriteString("<tr>")
			for _, c := range row {
				tag := "td"
				if c.Header {
					tag = "th"
				}
				attrs := ""
				if c.Colspan > 1 {
					attrs += fmt.Sprintf(` colspan="%d"`, c.Colspan)
				}
				if c.Align != "" {
					attrs += ` style="text-align:` + c.Align + `"`
				}
				buf.WriteString("<" + tag + attrs + ">")
				writeRunsHTML(buf, c.Runs)
				buf.WriteString("</" + tag + ">")
			}
			buf.WriteString("</tr>")
		}
		buf.WriteString("</table>\n")
	}
}

func widthStyle(px float64) string {
	if px <= 0 {
		return ""
	}
	return fmt.Sprintf(` style="width:%gpx"`, px)
}
