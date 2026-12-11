package hrdocs

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"html/template"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// Document kinds.
const (
	KindAttestationTravail = "attestation_travail"
	KindAttestationSalaire = "attestation_salaire"
	KindCertificatTravail  = "certificat_travail"
	KindSoldeToutCompte    = "solde_tout_compte"
)

// Company is the employer block printed on every document.
type Company struct {
	Name          string `json:"name"`
	Address       string `json:"address"`
	City          string `json:"city"`
	ICE           string `json:"ice"`
	IF            string `json:"if"`
	RC            string `json:"rc"`
	AffiliateCNSS string `json:"affiliateCnss"`
}

// Request carries everything a document needs.
type Request struct {
	Kind            string           `json:"kind"`
	Company         Company          `json:"company"`
	Employee        payroll.Employee `json:"employee"`
	IssueDate       string           `json:"issueDate"`
	SignatoryName   string           `json:"signatoryName"`
	SignatoryTitle  string           `json:"signatoryTitle"`
	ExitDate        string           `json:"exitDate"`
	MonthlyGross    int64            `json:"monthlyGross"`
	MonthlyNet      int64            `json:"monthlyNet"`
	STC             *STCInput        `json:"stc,omitempty"`
	STCResult       *STCResult       `json:"stcResult,omitempty"`
	Template        *Template        `json:"template,omitempty"`
	SalaryReference string           `json:"salaryReference"`
}

// Document is a rendered printable HTML page.
type Document struct {
	Title string `json:"title"`
	HTML  string `json:"html"`
}

func frDate(value string) string {
	t, err := time.Parse("2006-01-02", strings.TrimSpace(value))
	if err != nil {
		return value
	}
	months := []string{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"}
	return fmt.Sprintf("%d %s %d", t.Day(), months[t.Month()-1], t.Year())
}

func mad(centimes int64) string {
	negative := centimes < 0
	if negative {
		centimes = -centimes
	}
	whole := fmt.Sprint(centimes / 100)
	var grouped strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			grouped.WriteRune(' ')
		}
		grouped.WriteRune(r)
	}
	out := fmt.Sprintf("%s,%02d MAD", grouped.String(), centimes%100)
	if negative {
		return "-" + out
	}
	return out
}

func civility(gender string) string {
	if strings.EqualFold(strings.TrimSpace(gender), "F") {
		return "Madame"
	}
	return "Monsieur"
}

var page = template.Must(template.New("doc").Parse(`<!doctype html><html lang="fr"><head><meta charset="utf-8"><title>{{.Title}}</title>
<style>
@page{size:A4;margin:22mm 20mm}
body{font-family:Georgia,'Times New Roman',serif;color:#1b2a4a;font-size:12.5pt;line-height:1.65;margin:0}
.head{display:flex;justify-content:space-between;border-bottom:2px solid #1b2a4a;padding-bottom:10px;margin-bottom:34px}
.head h2{margin:0;font-size:16pt;letter-spacing:.5px}.head small{display:block;font-family:Arial,sans-serif;font-size:8.5pt;color:#55607a;line-height:1.5}
h1{text-align:center;font-size:19pt;letter-spacing:2px;text-transform:uppercase;margin:0 0 30px}
p{text-align:justify;margin:0 0 14px}
table{width:100%;border-collapse:collapse;font-family:Arial,sans-serif;font-size:10.5pt;margin:12px 0 20px}
td,th{border:1px solid #c9cfdb;padding:6px 9px}th{background:#eef1f6;text-align:left}td.n{text-align:right;white-space:nowrap}
tr.total td{font-weight:bold;background:#eef1f6}
.sign{margin-top:46px;display:flex;justify-content:space-between}.sign div{width:45%}
.foot{position:fixed;bottom:0;left:0;right:0;font-family:Arial,sans-serif;font-size:8pt;color:#7a8499;text-align:center}
</style></head><body>
<div class="head"><div><h2>{{.C.Name}}</h2><small>{{.C.Address}}{{if .C.City}} — {{.C.City}}{{end}}</small></div>
<div><small>{{if .C.ICE}}ICE : {{.C.ICE}}<br>{{end}}{{if .C.IF}}IF : {{.C.IF}}<br>{{end}}{{if .C.RC}}RC : {{.C.RC}}<br>{{end}}{{if .C.AffiliateCNSS}}CNSS : {{.C.AffiliateCNSS}}{{end}}</small></div></div>
<h1>{{.Title}}</h1>
{{.Body}}
<p>Fait à {{if .C.City}}{{.C.City}}{{else}}…………{{end}}, le {{.IssueDate}}.</p>
<div class="sign">{{if .EmployeeSigns}}<div>Signature du salarié<br><small>(précédée de la mention « Pour solde de tout compte »)</small></div>{{else}}<div></div>{{end}}
<div>Pour {{.C.Name}}<br>{{.Signatory}}<br><small>Signature et cachet</small></div></div>
<div class="foot">{{.C.Name}}{{if .C.ICE}} · ICE {{.C.ICE}}{{end}}{{if .C.AffiliateCNSS}} · CNSS {{.C.AffiliateCNSS}}{{end}}</div>
</body></html>`))

func salaryTable(gross, net int64) string {
	return `<table><tr><th>Salaire brut mensuel</th><td class="n">` + html.EscapeString(mad(gross)) +
		`</td></tr><tr><th>Salaire net mensuel</th><td class="n">` + html.EscapeString(mad(net)) + `</td></tr></table>`
}

func stcTable(s STCResult) string {
	var b strings.Builder
	row := func(label string, value int64, negative bool) {
		if value == 0 {
			return
		}
		amount := mad(value)
		if negative {
			amount = "-" + amount
		}
		b.WriteString(`<tr><td>` + html.EscapeString(label) + `</td><td class="n">` + html.EscapeString(amount) + `</td></tr>`)
	}
	b.WriteString(`<table><tr><th>Élément</th><th>Montant</th></tr>`)
	b.WriteString(`<tr><td>Salaire du dernier mois (prorata)</td><td class="n">` + html.EscapeString(mad(s.LastSalary)) + `</td></tr>`)
	row("Indemnité compensatrice de congés payés", s.LeaveIndemnity, false)
	row("Indemnité compensatrice de préavis", s.NoticeIndemnity, false)
	row(fmt.Sprintf("Indemnité de licenciement (art. 53 — %.0f h)", s.SeveranceHours), s.SeveranceIndemnity, false)
	row("Autres sommes dues", s.Other, false)
	row("Avances à déduire", s.Advances, true)
	b.WriteString(`<tr class="total"><td>Total brut à percevoir</td><td class="n">` + html.EscapeString(mad(s.Total)) + `</td></tr></table>`)
	return b.String()
}

// Render produces the printable HTML document from request.Template, or from the
// built-in template matching request.Kind.
func Render(request Request) (Document, error) {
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
		return Document{}, fmt.Errorf("type de document inconnu: %q", request.Kind)
	}
	if err := ValidateTemplate(*tmpl); err != nil {
		return Document{}, err
	}
	if strings.TrimSpace(request.Employee.LastName) == "" {
		return Document{}, errors.New("salarié introuvable")
	}
	if strings.TrimSpace(request.Company.Name) == "" {
		return Document{}, errors.New("renseignez la raison sociale dans Paramètres société")
	}
	if strings.TrimSpace(request.IssueDate) == "" {
		request.IssueDate = time.Now().Format("2006-01-02")
	}
	needsExit := tmpl.NeedsExitDate || strings.Contains(tmpl.Body, "{{date_sortie}}") || strings.Contains(tmpl.Body, "tableau_stc")
	if needsExit && strings.TrimSpace(request.ExitDate) == "" {
		return Document{}, errors.New("la date de sortie est obligatoire")
	}
	raw := map[string]string{"tableau_salaire": salaryTable(request.MonthlyGross, request.MonthlyNet)}
	values := map[string]string{}
	if strings.Contains(tmpl.Body, "tableau_stc") || strings.Contains(tmpl.Body, "stc.total") {
		if request.STC == nil {
			return Document{}, errors.New("les éléments du solde de tout compte sont obligatoires")
		}
		input := *request.STC
		input.HireDate = request.Employee.HireDate
		input.ExitDate = request.ExitDate
		result, err := ComputeSTC(input)
		if err != nil {
			return Document{}, err
		}
		request.STCResult = &result
		raw["tableau_stc"] = stcTable(result)
		values["stc.total"] = mad(result.Total)
		values["anciennete"] = fmt.Sprintf("%d an(s) et %d mois", result.SeniorityYears, result.SeniorityMonths)
	}
	e := request.Employee
	orDots := func(v string) string {
		if strings.TrimSpace(v) == "" {
			return "…………"
		}
		return v
	}
	poste := e.JobTitle
	if poste == "" {
		poste = "salarié(e)"
	}
	signatory := request.SignatoryName
	if request.SignatoryTitle != "" {
		signatory += ", " + request.SignatoryTitle
	}
	for key, value := range map[string]string{
		"civilite": civility(e.Gender), "salarie.nom": strings.ToUpper(e.LastName), "salarie.prenom": e.FirstName,
		"salarie.matricule": e.ID, "salarie.cin": e.CIN, "salarie.cnss": orDots(e.CNSS), "salarie.poste": poste,
		"salarie.departement": orDots(e.Department), "salarie.contrat": orDots(e.ContractType), "salarie.adresse": orDots(e.Address),
		"salarie.date_naissance": orDots(frDate(e.BirthDate)), "date_embauche": orDots(frDate(e.HireDate)),
		"date_sortie": orDots(frDate(request.ExitDate)), "salaire_brut": mad(request.MonthlyGross), "salaire_net": mad(request.MonthlyNet),
		"societe.nom": request.Company.Name, "societe.adresse": orDots(request.Company.Address), "societe.ville": orDots(request.Company.City),
		"societe.ice": orDots(request.Company.ICE), "societe.cnss": orDots(request.Company.AffiliateCNSS),
		"date_document": frDate(request.IssueDate), "signataire": signatory,
	} {
		if _, set := values[key]; !set {
			values[key] = value
		}
	}
	if _, ok := values["anciennete"]; !ok {
		values["anciennete"] = "…………"
	}
	var buf bytes.Buffer
	err := page.Execute(&buf, map[string]any{
		"Title": tmpl.Title, "C": request.Company, "Body": template.HTML(renderBody(tmpl.Body, values, raw)),
		"IssueDate": frDate(request.IssueDate), "Signatory": signatory,
		"EmployeeSigns": strings.Contains(tmpl.Body, "tableau_stc"),
	})
	if err != nil {
		return Document{}, fmt.Errorf("rendu du document: %w", err)
	}
	return Document{Title: tmpl.Title, HTML: buf.String()}, nil
}
