package hrdocs

import (
	"errors"
	"fmt"
	"html"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Template is an editable HR document. Body is plain text: blank lines separate
// paragraphs, **text** is bold, and {{key}} placeholders are replaced by escaped values.
type Template struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	Body          string `json:"body"`
	NeedsExitDate bool   `json:"needsExitDate"`
	Builtin       bool   `json:"builtin"`
	Modified      bool   `json:"modified"`
}

// Placeholder documents one substitution key for the editor.
type Placeholder struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Example string `json:"example"`
}

var placeholderPattern = regexp.MustCompile(`\{\{\s*([a-z_.]+)\s*\}\}`)
var boldPattern = regexp.MustCompile(`\*\*(.+?)\*\*`)
var templateIDPattern = regexp.MustCompile(`^[a-z0-9_]{3,40}$`)

// Placeholders lists every key usable in a template body.
func Placeholders() []Placeholder {
	return []Placeholder{
		{"civilite", "Civilité", "Madame"},
		{"salarie.nom", "Nom (majuscules)", "MRHAIMIMI"},
		{"salarie.prenom", "Prénom", "Majda"},
		{"salarie.matricule", "Matricule", "00085"},
		{"salarie.cin", "CIN", "JM53498"},
		{"salarie.cnss", "N° CNSS", "123453128"},
		{"salarie.poste", "Poste", "Comptable"},
		{"salarie.departement", "Département", "Finance"},
		{"salarie.contrat", "Type de contrat", "CDI"},
		{"salarie.adresse", "Adresse du salarié", "12, rue Anfa, Casablanca"},
		{"salarie.date_naissance", "Date de naissance", "3 mars 1990"},
		{"date_embauche", "Date d'embauche", "1 janvier 2019"},
		{"date_sortie", "Date de sortie", "31 décembre 2026"},
		{"anciennete", "Ancienneté", "7 an(s) et 11 mois"},
		{"salaire_brut", "Salaire brut mensuel", "6 000,00 MAD"},
		{"salaire_net", "Salaire net mensuel", "5 412,30 MAD"},
		{"societe.nom", "Raison sociale", "ATLAS HOSPITALITY SARL"},
		{"societe.adresse", "Adresse société", "45, bd Mohammed V"},
		{"societe.ville", "Ville", "Casablanca"},
		{"societe.ice", "ICE", "002345678000091"},
		{"societe.cnss", "N° affiliation CNSS", "6389408"},
		{"date_document", "Date du document", "11 décembre 2026"},
		{"signataire", "Signataire", "Karim Benali, DRH"},
		{"tableau_salaire", "Tableau brut / net", "(tableau)"},
		{"tableau_stc", "Tableau du solde de tout compte", "(tableau)"},
		{"stc.total", "Total du solde de tout compte", "26 943,34 MAD"},
	}
}

// DefaultTemplates returns the built-in documents.
func DefaultTemplates() []Template {
	return []Template{
		{ID: KindAttestationTravail, Title: "Attestation de travail", Builtin: true, Body: `Nous soussignés, **{{societe.nom}}**, attestons que {{civilite}} **{{salarie.nom}} {{salarie.prenom}}**, titulaire de la CIN n° **{{salarie.cin}}**, immatriculé(e) à la CNSS sous le n° **{{salarie.cnss}}**, est employé(e) au sein de notre société depuis le **{{date_embauche}}** en qualité de **{{salarie.poste}}** ({{salarie.contrat}}).

La présente attestation est délivrée à l'intéressé(e), sur sa demande, pour servir et valoir ce que de droit.`},
		{ID: KindAttestationSalaire, Title: "Attestation de salaire", Builtin: true, Body: `Nous soussignés, **{{societe.nom}}**, attestons que {{civilite}} **{{salarie.nom}} {{salarie.prenom}}**, CIN n° **{{salarie.cin}}**, employé(e) depuis le **{{date_embauche}}** en qualité de **{{salarie.poste}}**, perçoit la rémunération mensuelle suivante :

{{tableau_salaire}}

La présente attestation est délivrée à l'intéressé(e), sur sa demande, pour servir et valoir ce que de droit.`},
		{ID: KindCertificatTravail, Title: "Certificat de travail", Builtin: true, NeedsExitDate: true, Body: `Conformément à l'article 72 du Code du travail, nous soussignés, **{{societe.nom}}**, certifions avoir employé {{civilite}} **{{salarie.nom}} {{salarie.prenom}}**, CIN n° **{{salarie.cin}}**, CNSS n° **{{salarie.cnss}}**, du **{{date_embauche}}** au **{{date_sortie}}**, en qualité de **{{salarie.poste}}**.

{{civilite}} {{salarie.nom}} nous quitte libre de tout engagement envers notre société.`},
		{ID: KindSoldeToutCompte, Title: "Reçu pour solde de tout compte", Builtin: true, NeedsExitDate: true, Body: `Je soussigné(e) {{civilite}} **{{salarie.nom}} {{salarie.prenom}}**, CIN n° **{{salarie.cin}}**, employé(e) du **{{date_embauche}}** au **{{date_sortie}}** (ancienneté : {{anciennete}}), reconnais avoir reçu de **{{societe.nom}}** la somme de **{{stc.total}}** pour solde de tout compte, détaillée comme suit (article 73 du Code du travail) :

{{tableau_stc}}

Le présent reçu peut être dénoncé dans les soixante jours suivant sa signature. Montants bruts, sous réserve des retenues légales (CNSS, AMO, IR) applicables.`},
	}
}

// MergeTemplates overlays saved templates on the built-ins (built-ins first, then custom by title).
func MergeTemplates(saved []Template) []Template {
	byID := map[string]Template{}
	for _, t := range saved {
		byID[t.ID] = t
	}
	out := []Template{}
	for _, builtin := range DefaultTemplates() {
		if override, ok := byID[builtin.ID]; ok {
			builtin.Title, builtin.Body, builtin.Modified = override.Title, override.Body, true
			delete(byID, builtin.ID)
		}
		out = append(out, builtin)
	}
	custom := []Template{}
	for _, t := range byID {
		t.Builtin, t.Modified = false, false
		custom = append(custom, t)
	}
	sort.Slice(custom, func(i, j int) bool { return custom[i].Title < custom[j].Title })
	return append(out, custom...)
}

// ValidateTemplate checks an edited template before saving.
func ValidateTemplate(t Template) error {
	if !templateIDPattern.MatchString(t.ID) {
		return errors.New("identifiant de modèle invalide (a-z, 0-9, _ ; 3 à 40 caractères)")
	}
	if strings.TrimSpace(t.Title) == "" || utf8.RuneCountInString(t.Title) > 80 {
		return errors.New("le titre est obligatoire (80 caractères maximum)")
	}
	if strings.TrimSpace(t.Body) == "" || len(t.Body) > 20_000 {
		return errors.New("le contenu est obligatoire (20 000 caractères maximum)")
	}
	known := map[string]bool{}
	for _, p := range Placeholders() {
		known[p.Key] = true
	}
	for _, match := range placeholderPattern.FindAllStringSubmatch(t.Body, -1) {
		if !known[match[1]] {
			return fmt.Errorf("champ inconnu {{%s}}", match[1])
		}
	}
	return nil
}

// renderBody turns a template body into safe HTML using the given values.
// Values in `raw` are trusted HTML fragments produced by this package (tables).
func renderBody(body string, values map[string]string, raw map[string]string) string {
	var out strings.Builder
	for _, paragraph := range regexp.MustCompile(`\n\s*\n`).Split(strings.ReplaceAll(body, "\r\n", "\n"), -1) {
		paragraph = strings.TrimSpace(paragraph)
		if paragraph == "" {
			continue
		}
		if match := placeholderPattern.FindStringSubmatch(paragraph); match != nil && match[0] == paragraph {
			if fragment, ok := raw[match[1]]; ok {
				out.WriteString(fragment)
				continue
			}
		}
		escaped := html.EscapeString(paragraph)
		escaped = placeholderPattern.ReplaceAllStringFunc(escaped, func(token string) string {
			key := placeholderPattern.FindStringSubmatch(token)[1]
			if fragment, ok := raw[key]; ok {
				return fragment
			}
			return html.EscapeString(values[key])
		})
		escaped = boldPattern.ReplaceAllString(escaped, "<strong>$1</strong>")
		escaped = strings.ReplaceAll(escaped, "\n", "<br>")
		out.WriteString("<p>" + escaped + "</p>\n")
	}
	return out.String()
}
