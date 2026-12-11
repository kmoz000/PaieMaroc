package hrdocs

import (
	"bytes"
	"errors"
	"fmt"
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
	SalaryReference string           `json:"salaryReference"`
}

// Document is a rendered printable HTML page.
type Document struct {
	Title string `json:"title"`
	HTML  string `json:"html"`
}

var titles = map[string]string{
	KindAttestationTravail: "Attestation de travail",
	KindAttestationSalaire: "Attestation de salaire",
	KindCertificatTravail:  "Certificat de travail",
	KindSoldeToutCompte:    "Reçu pour solde de tout compte",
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

var page = template.Must(template.New("doc").Funcs(template.FuncMap{
	"date": frDate, "mad": mad, "civ": civility, "upper": strings.ToUpper,
}).Parse(`<!doctype html><html lang="fr"><head><meta charset="utf-8"><title>{{.Title}}</title>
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
{{with .R}}{{$e := .Employee}}
{{if eq .Kind "attestation_travail"}}
<p>Nous soussignés, <strong>{{$.C.Name}}</strong>, attestons que {{civ $e.Gender}} <strong>{{upper $e.LastName}} {{$e.FirstName}}</strong>, titulaire de la CIN n° <strong>{{$e.CIN}}</strong>{{if $e.CNSS}}, immatriculé(e) à la CNSS sous le n° <strong>{{$e.CNSS}}</strong>{{end}}, est employé(e) au sein de notre société depuis le <strong>{{date $e.HireDate}}</strong> en qualité de <strong>{{if $e.JobTitle}}{{$e.JobTitle}}{{else}}salarié(e){{end}}</strong>{{if $e.ContractType}} dans le cadre d'un contrat {{$e.ContractType}}{{end}}.</p>
<p>La présente attestation est délivrée à l'intéressé(e), sur sa demande, pour servir et valoir ce que de droit.</p>
{{else if eq .Kind "attestation_salaire"}}
<p>Nous soussignés, <strong>{{$.C.Name}}</strong>, attestons que {{civ $e.Gender}} <strong>{{upper $e.LastName}} {{$e.FirstName}}</strong>, CIN n° <strong>{{$e.CIN}}</strong>, employé(e) depuis le <strong>{{date $e.HireDate}}</strong> en qualité de <strong>{{if $e.JobTitle}}{{$e.JobTitle}}{{else}}salarié(e){{end}}</strong>, perçoit une rémunération mensuelle {{if .SalaryReference}}({{.SalaryReference}}) {{end}}de :</p>
<table><tr><th>Salaire brut mensuel</th><td class="n">{{mad .MonthlyGross}}</td></tr><tr><th>Salaire net mensuel</th><td class="n">{{mad .MonthlyNet}}</td></tr></table>
<p>La présente attestation est délivrée à l'intéressé(e), sur sa demande, pour servir et valoir ce que de droit.</p>
{{else if eq .Kind "certificat_travail"}}
<p>Conformément à l'article 72 du Code du travail, nous soussignés, <strong>{{$.C.Name}}</strong>, certifions avoir employé {{civ $e.Gender}} <strong>{{upper $e.LastName}} {{$e.FirstName}}</strong>, CIN n° <strong>{{$e.CIN}}</strong>{{if $e.CNSS}}, CNSS n° <strong>{{$e.CNSS}}</strong>{{end}}, du <strong>{{date $e.HireDate}}</strong> au <strong>{{date .ExitDate}}</strong>, en qualité de <strong>{{if $e.JobTitle}}{{$e.JobTitle}}{{else}}salarié(e){{end}}</strong>.</p>
<p>{{civ $e.Gender}} {{upper $e.LastName}} nous quitte libre de tout engagement envers notre société.</p>
{{else if eq .Kind "solde_tout_compte"}}{{$s := .STCResult}}
<p>Je soussigné(e) {{civ $e.Gender}} <strong>{{upper $e.LastName}} {{$e.FirstName}}</strong>, CIN n° <strong>{{$e.CIN}}</strong>, employé(e) du <strong>{{date $e.HireDate}}</strong> au <strong>{{date .ExitDate}}</strong> (ancienneté : {{$s.SeniorityYears}} an(s) et {{$s.SeniorityMonths}} mois), reconnais avoir reçu de <strong>{{$.C.Name}}</strong> la somme de <strong>{{mad $s.Total}}</strong> pour solde de tout compte, détaillée comme suit (article 73 du Code du travail) :</p>
<table><tr><th>Élément</th><th>Montant</th></tr>
<tr><td>Salaire du dernier mois (prorata)</td><td class="n">{{mad $s.LastSalary}}</td></tr>
{{if $s.LeaveIndemnity}}<tr><td>Indemnité compensatrice de congés payés</td><td class="n">{{mad $s.LeaveIndemnity}}</td></tr>{{end}}
{{if $s.NoticeIndemnity}}<tr><td>Indemnité compensatrice de préavis</td><td class="n">{{mad $s.NoticeIndemnity}}</td></tr>{{end}}
{{if $s.SeveranceIndemnity}}<tr><td>Indemnité de licenciement (art. 53 — {{printf "%.0f" $s.SeveranceHours}} h)</td><td class="n">{{mad $s.SeveranceIndemnity}}</td></tr>{{end}}
{{if $s.Other}}<tr><td>Autres sommes dues</td><td class="n">{{mad $s.Other}}</td></tr>{{end}}
{{if $s.Advances}}<tr><td>Avances à déduire</td><td class="n">-{{mad $s.Advances}}</td></tr>{{end}}
<tr class="total"><td>Total brut à percevoir</td><td class="n">{{mad $s.Total}}</td></tr></table>
<p>Le présent reçu peut être dénoncé dans les soixante jours suivant sa signature. Montants bruts, sous réserve des retenues légales (CNSS, AMO, IR) applicables.</p>
{{end}}
<p>Fait à {{if $.C.City}}{{$.C.City}}{{else}}…………{{end}}, le {{date .IssueDate}}.</p>
<div class="sign">{{if eq .Kind "solde_tout_compte"}}<div>Signature du salarié<br><small>(précédée de la mention « Pour solde de tout compte »)</small></div>{{else}}<div></div>{{end}}
<div>Pour {{$.C.Name}}<br>{{.SignatoryName}}{{if .SignatoryTitle}}, {{.SignatoryTitle}}{{end}}<br><small>Signature et cachet</small></div></div>
{{end}}
<div class="foot">{{.C.Name}}{{if .C.ICE}} · ICE {{.C.ICE}}{{end}}{{if .C.AffiliateCNSS}} · CNSS {{.C.AffiliateCNSS}}{{end}}</div>
</body></html>`))

// Render produces the printable HTML document.
func Render(request Request) (Document, error) {
	title, ok := titles[request.Kind]
	if !ok {
		return Document{}, fmt.Errorf("type de document inconnu: %q", request.Kind)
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
	switch request.Kind {
	case KindCertificatTravail, KindSoldeToutCompte:
		if strings.TrimSpace(request.ExitDate) == "" {
			return Document{}, errors.New("la date de sortie est obligatoire")
		}
	}
	if request.Kind == KindSoldeToutCompte {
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
	}
	var buf bytes.Buffer
	if err := page.Execute(&buf, map[string]any{"Title": title, "C": request.Company, "R": request}); err != nil {
		return Document{}, fmt.Errorf("rendu du document: %w", err)
	}
	return Document{Title: title, HTML: buf.String()}, nil
}
