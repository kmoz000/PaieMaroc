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

// Template formats. The original format (empty) is plain text: blank lines
// separate paragraphs, **text** is bold and {{key}} placeholders are replaced.
// FormatHTML is the rich-text subset produced by the template editor.
const FormatHTML = "html"

// Template is an editable HR document.
type Template struct {
	ID            string    `json:"id"`
	Title         string    `json:"title"`
	Body          string    `json:"body"`
	Format        string    `json:"format"`
	Page          PageSetup `json:"page"`
	NeedsExitDate bool      `json:"needsExitDate"`
	Builtin       bool      `json:"builtin"`
	Modified      bool      `json:"modified"`
}

// PageSetup is the "Mise en page" of a template. Zero values mean defaults
// (A4 portrait, 20 mm margins, letterhead and footer shown, Arial 11 pt, 1.35).
type PageSetup struct {
	MarginTop    float64 `json:"marginTop"`
	MarginRight  float64 `json:"marginRight"`
	MarginBottom float64 `json:"marginBottom"`
	MarginLeft   float64 `json:"marginLeft"`
	Landscape    bool    `json:"landscape"`
	HideHeader   bool    `json:"hideHeader"`
	HideFooter   bool    `json:"hideFooter"`
	FontFamily   string  `json:"fontFamily"`
	FontSize     float64 `json:"fontSize"`
	LineHeight   float64 `json:"lineHeight"`
}

// Resolved returns the page setup with defaults applied.
func (p PageSetup) Resolved() PageSetup {
	def := func(v *float64, d float64) {
		if *v <= 0 {
			*v = d
		}
	}
	def(&p.MarginTop, 20)
	def(&p.MarginRight, 20)
	def(&p.MarginBottom, 20)
	def(&p.MarginLeft, 20)
	def(&p.FontSize, defaultFontSize)
	def(&p.LineHeight, defaultLineScale)
	if normalizeFontName(p.FontFamily) == "" {
		p.FontFamily = "Arial"
	} else {
		p.FontFamily = normalizeFontName(p.FontFamily)
	}
	return p
}

func (p PageSetup) validate() error {
	for _, margin := range []float64{p.MarginTop, p.MarginRight, p.MarginBottom, p.MarginLeft} {
		if margin != 0 && (margin < 5 || margin > 50) {
			return errors.New("les marges doivent être comprises entre 5 et 50 mm")
		}
	}
	if p.FontSize != 0 && (p.FontSize < 8 || p.FontSize > 16) {
		return errors.New("la taille du texte doit être comprise entre 8 et 16 pt")
	}
	if p.LineHeight != 0 && (p.LineHeight < 1 || p.LineHeight > 2.5) {
		return errors.New("l'interligne doit être compris entre 1 et 2,5")
	}
	if p.FontFamily != "" && normalizeFontName(p.FontFamily) == "" {
		return fmt.Errorf("police non disponible : %s", p.FontFamily)
	}
	return nil
}

// Placeholder documents one substitution key for the editor.
type Placeholder struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Example  string `json:"example"`
	Category string `json:"category"`
	Block    bool   `json:"block"` // replaced by a table or block, keep it on its own line
}

var placeholderPattern = regexp.MustCompile(`\{\{\s*([a-z_.]+)\s*\}\}`)
var boldPattern = regexp.MustCompile(`\*\*(.+?)\*\*`)
var templateIDPattern = regexp.MustCompile(`^[a-z0-9_]{3,40}$`)

// Placeholder categories, in editor order.
const (
	CategoryEmployee = "Salarié"
	CategoryCompany  = "Société"
	CategoryContract = "Contrat"
	CategoryPay      = "Paie"
	CategorySTC      = "STC"
	CategoryStage    = "Stage"
	CategoryDocument = "Document"
)

// Placeholders lists every key usable in a template body.
func Placeholders() []Placeholder {
	p := func(category, key, label, example string) Placeholder {
		return Placeholder{Key: key, Label: label, Example: example, Category: category}
	}
	blockP := func(category, key, label string) Placeholder {
		return Placeholder{Key: key, Label: label, Example: "(" + strings.ToLower(label) + ")", Category: category, Block: true}
	}
	return []Placeholder{
		p(CategoryEmployee, "civilite", "Civilité", "Madame"),
		p(CategoryEmployee, "salarie.nom", "Nom (majuscules)", "MRHAIMIMI"),
		p(CategoryEmployee, "salarie.prenom", "Prénom", "Majda"),
		p(CategoryEmployee, "salarie.matricule", "Matricule", "00085"),
		p(CategoryEmployee, "salarie.cin", "CIN", "JM53498"),
		p(CategoryEmployee, "salarie.cnss", "N° CNSS", "123453128"),
		p(CategoryEmployee, "salarie.adresse", "Adresse du salarié", "12, rue Anfa, Casablanca"),
		p(CategoryEmployee, "salarie.date_naissance", "Date de naissance", "3 mars 1990"),
		p(CategoryContract, "salarie.poste", "Poste", "Comptable"),
		p(CategoryContract, "salarie.departement", "Département", "Finance"),
		p(CategoryContract, "salarie.contrat", "Type de contrat", "CDI"),
		p(CategoryContract, "date_embauche", "Date d'embauche", "1 janvier 2019"),
		p(CategoryContract, "date_sortie", "Date de sortie", "31 décembre 2026"),
		p(CategoryContract, "anciennete", "Ancienneté", "7 an(s) et 11 mois"),
		p(CategoryPay, "salaire_brut", "Salaire brut mensuel", "6 000,00 MAD"),
		p(CategoryPay, "salaire_net", "Salaire net mensuel", "5 412,30 MAD"),
		blockP(CategoryPay, "tableau_salaire", "Tableau brut / net"),
		p(CategoryCompany, "societe.nom", "Raison sociale", "ATLAS HOSPITALITY SARL"),
		p(CategoryCompany, "societe.forme", "Forme juridique", "SARL"),
		p(CategoryCompany, "societe.capital", "Capital social", "100 000,00 MAD"),
		p(CategoryCompany, "societe.adresse", "Adresse société", "45, bd Mohammed V"),
		p(CategoryCompany, "societe.ville", "Ville", "Casablanca"),
		p(CategoryCompany, "societe.ice", "ICE", "002345678000091"),
		p(CategoryCompany, "societe.rc", "RC", "123456"),
		p(CategoryCompany, "societe.if", "Identifiant fiscal", "45678912"),
		p(CategoryCompany, "societe.cnss", "N° affiliation CNSS", "6389408"),
		p(CategoryCompany, "societe.telephone", "Téléphone", "05 22 00 00 00"),
		p(CategoryCompany, "societe.email", "E-mail", "rh@atlas.ma"),
		p(CategorySTC, "stc.total", "Total du solde de tout compte", "26 943,34 MAD"),
		p(CategorySTC, "stc.motif", "Motif de la rupture", "licenciement"),
		blockP(CategorySTC, "tableau_stc", "Tableau du solde de tout compte"),
		blockP(CategorySTC, "bloc_signature_salarie", "Signatures salarié et employeur"),
		p(CategoryStage, "stage.mission", "Mission / poste du stage", "Développement web"),
		p(CategoryStage, "stage.etablissement", "Établissement de formation", "ENSA Agadir"),
		p(CategoryStage, "stage.diplome", "Diplôme préparé ou obtenu", "Master en informatique"),
		p(CategoryStage, "stage.debut", "Date de début du stage", "1 février 2026"),
		p(CategoryStage, "stage.fin", "Date de fin du stage", "31 juillet 2026"),
		p(CategoryStage, "stage.duree", "Durée du stage", "6 mois"),
		p(CategoryStage, "stage.tuteur", "Tuteur / encadrant", "Karim Benali"),
		p(CategoryStage, "stage.appreciation", "Appréciation / recommandation", "a fait preuve de rigueur et d'autonomie"),
		p(CategoryDocument, "date_document", "Date du document", "11 décembre 2026"),
		p(CategoryDocument, "lieu_date", "Lieu et date", "Fait à Casablanca, le 11 décembre 2026"),
		p(CategoryDocument, "signataire", "Signataire (nom, qualité)", "Karim Benali, DRH"),
		p(CategoryDocument, "signataire.nom", "Nom du signataire", "Karim Benali"),
		p(CategoryDocument, "signataire.qualite", "Qualité du signataire", "Directeur des ressources humaines"),
		blockP(CategoryDocument, "bloc_signature", "Bloc signature et cachet"),
	}
}

func isBlockPlaceholder(key string) bool {
	switch key {
	case "tableau_salaire", "tableau_stc", "bloc_signature", "bloc_signature_salarie":
		return true
	}
	return false
}

const (
	alignCenter  = `<h1 style="text-align:center">`
	justified    = `<p style="text-align:justify">`
	rightAligned = `<p style="text-align:right">`
)

func ph(key string) string { return `<span data-placeholder="` + key + `">{{` + key + `}}</span>` }

func companyIntro(verb string) string {
	return justified + `Nous soussignés, <strong>` + ph("societe.nom") + `</strong>, ` + ph("societe.forme") +
		`, dont le siège est situé ` + ph("societe.adresse") + `, ` + ph("societe.ville") +
		`, affiliée à la Caisse nationale de sécurité sociale sous le n° ` + ph("societe.cnss") +
		`, représentée par ` + ph("signataire.nom") + `, ` + ph("signataire.qualite") + `, ` + verb + ` que :</p>`
}

func employeeIdentity() string {
	return `<ul>` +
		`<li><p>Nom et prénom : <strong>` + ph("civilite") + ` ` + ph("salarie.nom") + ` ` + ph("salarie.prenom") + `</strong></p></li>` +
		`<li><p>Carte d'identité nationale n° : <strong>` + ph("salarie.cin") + `</strong></p></li>` +
		`<li><p>Immatriculation CNSS n° : <strong>` + ph("salarie.cnss") + `</strong></p></li>` +
		`<li><p>Matricule : ` + ph("salarie.matricule") + `</p></li>` +
		`</ul>`
}

// stagiaireIdentity is the identity block for a talent/stagiaire: name and CIN
// only (unlike employeeIdentity it never prints a CNSS number or a matricule,
// which a stagiaire usually has none of).
func stagiaireIdentity() string {
	return `<ul>` +
		`<li><p>Nom et prénom : <strong>` + ph("civilite") + ` ` + ph("salarie.nom") + ` ` + ph("salarie.prenom") + `</strong></p></li>` +
		`<li><p>Carte d'identité nationale n° : <strong>` + ph("salarie.cin") + `</strong></p></li>` +
		`</ul>`
}

const closingPurpose = justified + `La présente attestation est délivrée à l'intéressé(e), sur sa demande, pour servir et valoir ce que de droit.</p>`

func closing(signatureKey string) string {
	return `<p></p>` + rightAligned + ph("lieu_date") + `</p><p></p>` + `<p>` + ph(signatureKey) + `</p>`
}

// DefaultTemplates returns the built-in documents (rich text, Moroccan wording).
func DefaultTemplates() []Template {
	return []Template{
		{ID: KindAttestationTravail, Title: "Attestation de travail", Builtin: true, Format: FormatHTML,
			Body: alignCenter + `ATTESTATION DE TRAVAIL</h1>` +
				companyIntro("attestons") + employeeIdentity() +
				justified + `est employé(e) au sein de notre société depuis le <strong>` + ph("date_embauche") +
				`</strong>, en qualité de <strong>` + ph("salarie.poste") + `</strong> (contrat : ` + ph("salarie.contrat") +
				`), et fait toujours partie de notre personnel à la date de la présente attestation.</p>` +
				closingPurpose + closing("bloc_signature")},
		{ID: KindAttestationSalaire, Title: "Attestation de salaire", Builtin: true, Format: FormatHTML,
			Body: alignCenter + `ATTESTATION DE SALAIRE</h1>` +
				companyIntro("attestons") + employeeIdentity() +
				justified + `employé(e) au sein de notre société depuis le <strong>` + ph("date_embauche") +
				`</strong> en qualité de <strong>` + ph("salarie.poste") + `</strong>, perçoit à ce jour la rémunération mensuelle suivante :</p>` +
				`<p>` + ph("tableau_salaire") + `</p>` +
				justified + `Soit un salaire mensuel net de <strong>` + ph("salaire_net") + `</strong>.</p>` +
				closingPurpose + closing("bloc_signature")},
		{ID: KindCertificatTravail, Title: "Certificat de travail", Builtin: true, NeedsExitDate: true, Format: FormatHTML,
			Body: alignCenter + `CERTIFICAT DE TRAVAIL</h1>` +
				companyIntro("certifions") + employeeIdentity() +
				justified + `a été employé(e) au sein de notre société :</p>` +
				`<ul><li><p>du <strong>` + ph("date_embauche") + `</strong> au <strong>` + ph("date_sortie") + `</strong> ;</p></li>` +
				`<li><p>en qualité de <strong>` + ph("salarie.poste") + `</strong>.</p></li></ul>` +
				justified + ph("civilite") + ` ` + ph("salarie.nom") + ` nous quitte libre de tout engagement.</p>` +
				justified + `Le présent certificat est délivré conformément à l'article 72 de la loi n° 65-99 relative au Code du travail, pour servir et valoir ce que de droit.</p>` +
				closing("bloc_signature")},
		{ID: KindSoldeToutCompte, Title: "Reçu pour solde de tout compte", Builtin: true, NeedsExitDate: true, Format: FormatHTML,
			Body: alignCenter + `REÇU POUR SOLDE DE TOUT COMPTE</h1>` +
				justified + `Je soussigné(e), <strong>` + ph("civilite") + ` ` + ph("salarie.nom") + ` ` + ph("salarie.prenom") +
				`</strong>, titulaire de la CIN n° <strong>` + ph("salarie.cin") + `</strong>, immatriculé(e) à la CNSS sous le n° ` + ph("salarie.cnss") +
				`, ayant occupé le poste de <strong>` + ph("salarie.poste") + `</strong> au sein de la société <strong>` + ph("societe.nom") +
				`</strong> du <strong>` + ph("date_embauche") + `</strong> au <strong>` + ph("date_sortie") + `</strong> (ancienneté : ` + ph("anciennete") +
				` ; motif de la rupture : ` + ph("stc.motif") + `),</p>` +
				justified + `reconnais avoir reçu de mon employeur, pour solde de tout compte, en paiement de toutes les sommes qui m'étaient dues au titre de l'exécution et de la cessation de mon contrat de travail, la somme totale de <strong>` + ph("stc.total") + `</strong>, détaillée comme suit :</p>` +
				`<p>` + ph("tableau_stc") + `</p>` +
				justified + `Montants bruts, sous réserve des retenues légales (CNSS, AMO, IR) applicables.</p>` +
				justified + `<strong>Délai de forclusion : conformément aux articles 74 et 75 de la loi n° 65-99 relative au Code du travail, le présent reçu peut être dénoncé dans les soixante (60) jours suivant la date de sa signature, soit par lettre recommandée avec accusé de réception adressée à l'employeur, soit par assignation devant le tribunal. La dénonciation n'est valable qu'à condition de préciser les divers droits dont le salarié entend se prévaloir.</strong></p>` +
				justified + `Le présent reçu est établi en deux exemplaires, dont l'un m'a été remis.</p>` +
				closing("bloc_signature_salarie")},
		{ID: KindAttestationFinStage, Title: "Attestation de fin de stage", Builtin: true, Format: FormatHTML,
			Body: alignCenter + `ATTESTATION DE FIN DE STAGE</h1>` +
				companyIntro("attestons") + stagiaireIdentity() +
				justified + `a effectué un stage au sein de notre société en qualité de <strong>` + ph("stage.mission") +
				`</strong>, du <strong>` + ph("stage.debut") + `</strong> au <strong>` + ph("stage.fin") +
				`</strong> (durée : ` + ph("stage.duree") + `), dans le cadre de sa formation à <strong>` + ph("stage.etablissement") +
				`</strong> (diplôme préparé : ` + ph("stage.diplome") + `), sous l'encadrement de <strong>` + ph("stage.tuteur") + `</strong>.</p>` +
				closingPurpose + closing("bloc_signature")},
		{ID: KindLettreRecommandation, Title: "Lettre de recommandation", Builtin: true, Format: FormatHTML,
			Body: alignCenter + `LETTRE DE RECOMMANDATION</h1>` +
				companyIntro("attestons") +
				justified + ph("civilite") + ` <strong>` + ph("salarie.nom") + ` ` + ph("salarie.prenom") +
				`</strong> a effectué un stage au sein de notre société en qualité de <strong>` + ph("stage.mission") +
				`</strong>, du <strong>` + ph("stage.debut") + `</strong> au <strong>` + ph("stage.fin") +
				`</strong> (durée : ` + ph("stage.duree") + `).</p>` +
				justified + ph("stage.appreciation") + `</p>` +
				justified + `Pour ces raisons, nous recommandons ` + ph("civilite") + ` ` + ph("salarie.nom") +
				` et appuyons sa candidature pour toute opportunité en adéquation avec son profil et ses compétences.</p>` +
				closing("bloc_signature")},
	}
}

// UpgradeTemplate converts a plain-text template to the rich-text format. The
// old renderer added the title, « Fait à … le … » and the signature block
// around the body; they become explicit so the result looks the same.
func UpgradeTemplate(t Template) Template {
	if t.Format == FormatHTML {
		return t
	}
	signature := "bloc_signature"
	if strings.Contains(t.Body, "tableau_stc") {
		signature = "bloc_signature_salarie"
	}
	t.Body = alignCenter + html.EscapeString(strings.ToUpper(t.Title)) + `</h1>` + LegacyToHTML(t.Body) + closing(signature)
	t.Format = FormatHTML
	return t
}

// MergeTemplates overlays saved templates on the built-ins (built-ins first, then custom by title).
// Saved bodies are always kept: a new default never overwrites a customised template.
func MergeTemplates(saved []Template) []Template {
	byID := map[string]Template{}
	for _, t := range saved {
		byID[t.ID] = t
	}
	out := []Template{}
	for _, builtin := range DefaultTemplates() {
		if override, ok := byID[builtin.ID]; ok {
			builtin.Title, builtin.Body, builtin.Format, builtin.Page, builtin.Modified = override.Title, override.Body, override.Format, override.Page, true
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

// TemplateIssue is one validation problem shown in the editor.
type TemplateIssue struct {
	Placeholder string `json:"placeholder,omitempty"`
	Message     string `json:"message"`
	Warning     bool   `json:"warning,omitempty"` // shown in the editor, does not block saving
}

// CheckTemplate lists every problem of a template (empty = valid).
func CheckTemplate(t Template) []TemplateIssue {
	issues := []TemplateIssue{}
	if !templateIDPattern.MatchString(t.ID) {
		issues = append(issues, TemplateIssue{Message: "identifiant de modèle invalide (a-z, 0-9, _ ; 3 à 40 caractères)"})
	}
	if strings.TrimSpace(t.Title) == "" || utf8.RuneCountInString(t.Title) > 80 {
		issues = append(issues, TemplateIssue{Message: "le titre est obligatoire (80 caractères maximum)"})
	}
	limit := 20_000
	if t.Format == FormatHTML {
		limit = maxBodyBytes
	}
	if strings.TrimSpace(t.Body) == "" || len(t.Body) > limit {
		issues = append(issues, TemplateIssue{Message: fmt.Sprintf("le contenu est obligatoire (%d caractères maximum)", limit)})
	}
	if t.Format != "" && t.Format != FormatHTML {
		issues = append(issues, TemplateIssue{Message: "format de modèle inconnu"})
	}
	if err := t.Page.validate(); err != nil {
		issues = append(issues, TemplateIssue{Message: err.Error()})
	}
	known := map[string]bool{}
	for _, p := range Placeholders() {
		known[p.Key] = true
	}
	for _, key := range templatePlaceholders(TemplateHTML(t)) {
		if !known[key] {
			issues = append(issues, TemplateIssue{Placeholder: key, Message: fmt.Sprintf("champ inconnu {{%s}}", key)})
		}
	}
	for _, b := range parseBlocks(TemplateHTML(t)) {
		for _, r := range b.Runs {
			if isBlockPlaceholder(r.Placeholder) && len(b.Runs) > 1 && hasText(b.Runs) && strings.TrimSpace(textOf(b.Runs)) != "" {
				issues = append(issues, TemplateIssue{Placeholder: r.Placeholder, Warning: true,
					Message: fmt.Sprintf("le champ {{%s}} (tableau ou bloc) devrait être seul sur sa ligne", r.Placeholder)})
			}
		}
	}
	return issues
}

func textOf(runs []run) string {
	var b strings.Builder
	for _, r := range runs {
		b.WriteString(r.Text)
	}
	return b.String()
}

// ValidateTemplate checks an edited template before saving.
func ValidateTemplate(t Template) error {
	for _, issue := range CheckTemplate(t) {
		if !issue.Warning {
			return errors.New(issue.Message)
		}
	}
	return nil
}

// NormalizeTemplate sanitizes a rich-text body before it is stored.
func NormalizeTemplate(t Template) Template {
	if t.Format == FormatHTML {
		t.Body = SanitizeHTML(t.Body)
	}
	t.Title = strings.TrimSpace(t.Title)
	return t
}
