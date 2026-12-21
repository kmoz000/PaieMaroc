package exporter

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strings"
	"time"
)

// The Sage 100 Comptabilité i7 configuration kit (Paramètres › Société &
// comptabilité): the chart of the accounts the payroll OD uses, built from the
// current account mapping, and the guide to create the « format paramétrable »
// by hand. No .ema file is produced: its layout is Sage's own and no verified
// sample exists.

// SageKitChartName and SageKitGuideName are the files of the kit.
const (
	SageKitChartName = "PLAN_COMPTABLE_PAIE.csv"
	SageKitGuideName = "GUIDE_FORMAT_PARAMETRABLE.txt"
	SageKitZipName   = "Kit_configuration_Sage100_i7.zip"
)

// SageChartLine is one account of the kit chart.
type SageChartLine struct {
	Account string
	Label   string
	Sens    string // D, C or D/C when one account takes both
	Tiers   string
}

// SageChart lists the accounts of the payroll OD in the order of the écriture
// (after the Sage account length), with the CGNC label of their role. An
// account mapped to several roles appears once, with the labels joined.
func SageChart(config SageConfig) []SageChartLine {
	config = config.withDefaults()
	roles := []struct {
		target SageAccount
		label  string
		sens   string
		net    bool
	}{
		{config.Gross, "Rémunérations du personnel", "D", false},
		{config.EmployerSocial, "Charges sociales", "D", false},
		{config.Advances, "Avances et acomptes au personnel", "D/C", false},
		{config.CNSS, "Caisse nationale de sécurité sociale", "C", false},
		{config.AMO, "Assurance maladie obligatoire (AMO)", "C", false},
		{config.CIMR, "Caisses de retraite (CIMR)", "C", false},
		{config.Mutuelle, "Mutuelles", "C", false},
		{config.IncomeTax, "État, IR retenu à la source", "C", false},
		{config.OtherDeductions, "Créditeurs divers, retenues salaires", "C", false},
		{config.NetPay, "Rémunérations dues au personnel", "C", true},
		{config.Suspense, "Compte d'attente (écart de paie)", "D/C", false},
	}
	lines := []SageChartLine{}
	index := map[string]int{}
	for _, role := range roles {
		account := config.account(role.target.Account)
		tiers := strings.TrimSpace(role.target.Tiers)
		if role.net && config.NetPerEmployee && tiers == "" {
			tiers = "matricule du salarié"
		}
		if i, ok := index[account]; ok {
			line := &lines[i]
			line.Label += " / " + role.label
			if line.Sens != role.sens {
				line.Sens = "D/C"
			}
			if line.Tiers == "" {
				line.Tiers = tiers
			}
			continue
		}
		index[account] = len(lines)
		lines = append(lines, SageChartLine{Account: account, Label: role.label, Sens: role.sens, Tiers: tiers})
	}
	return lines
}

// SageChartCSV is PLAN_COMPTABLE_PAIE.csv: « ; », CRLF, ANSI (Windows-1252).
func SageChartCSV(config SageConfig) []byte {
	var b strings.Builder
	b.WriteString("Compte;Intitule;Sens;Compte tiers\r\n")
	for _, line := range SageChart(config) {
		fmt.Fprintf(&b, "%s;%s;%s;%s\r\n", line.Account, strings.ReplaceAll(line.Label, ";", ","), line.Sens, strings.ReplaceAll(line.Tiers, ";", ","))
	}
	return toWindows1252([]byte(b.String()))
}

// SageFormatGuide is the guide to create the format paramétrable matching the
// OD file produced with this configuration (UTF-8 with BOM, CRLF).
func SageFormatGuide(config SageConfig) []byte {
	config = config.withDefaults()
	yes := func(v bool, y, n string) string {
		if v {
			return y
		}
		return n
	}
	length := "telle que saisie (aucun complément)"
	if config.AccountLength > 0 {
		length = fmt.Sprintf("%d caractères (complétés à droite par des zéros, ex. %s)", config.AccountLength, config.account("617100"))
	}
	decimal := yes(config.DecimalComma, "virgule (1234,56)", "point (1234.56)")
	lines := []string{
		"RADEX PAIE & RH — FORMAT PARAMÉTRABLE SAGE 100 COMPTABILITÉ i7",
		"Écriture de paie (OD) : fichier SAGE100_I7_PAIE_AAAAMM.txt",
		"",
		"Ce guide décrit le format d'import à créer une fois dans Sage pour lire le fichier produit par",
		"Radex avec la configuration comptable actuelle. Les intitulés d'écran suivent Sage 100",
		"Comptabilité i7 et peuvent varier selon la version ; les points non vérifiés sur une installation",
		"Sage sont signalés « (à vérifier) ». Aucun fichier .ema n'est fourni : Sage le crée à l'étape 3.",
		"",
		"1. CARACTÉRISTIQUES DU FICHIER",
		"   Type de fichier ........ Délimité (et non Longueur fixe)",
		"   Séparateur de champs ... point-virgule ;",
		"   Délimiteur de texte .... aucun",
		"   Fin de ligne ........... CRLF (Windows)",
		"   Encodage ............... " + yes(config.UTF8, "UTF-8 (option Radex « UTF-8 » activée)", "ANSI / Windows-1252"),
		"   Ligne d'en-tête ........ " + yes(config.IncludeHeader, "OUI : ignorer la première ligne", "non"),
		"   Code journal ........... " + config.JournalCode + " (le journal doit exister dans Sage)",
		"   Longueur des comptes ... " + length,
		"   Séparateur décimal ..... " + decimal + ", 2 décimales, sans séparateur de milliers",
		"",
		"2. NOUVEAU FORMAT (Fichier > Format import/export paramétrable… (à vérifier))",
		"   - Nouveau ; nom : RADEX_PAIE_OD",
		"   - Type d'enregistrement : Écritures comptables",
		"   - Type de fichier : Délimité ; séparateur : point-virgule ; délimiteur de texte : aucun",
		"   - Première ligne = intitulés : " + yes(config.IncludeHeader, "cochée", "non cochée"),
		"   - Jeu de caractères, si proposé : " + yes(config.UTF8, "UTF-8", "ANSI (Windows)") + " (à vérifier)",
		"",
		"3. LES 11 COLONNES, DANS CET ORDRE",
		"   Col.  Contenu Radex              Champ Sage                       Format",
		"    1    Code journal               Code journal                     Texte",
		"    2    Date d'écriture            Date                             JJMMAA (6 caractères)",
		"    3    N° de pièce                N° pièce                         Texte (PAIEAAAAMM)",
		"    4    Compte général             N° compte général                Texte",
		"    5    Compte tiers               N° compte tiers                  Texte ; vide = pas de tiers",
		"    6    Section (site)             Section analytique ou non importée",
		"    7    Libellé                    Libellé écriture                 35 caractères maximum",
		"    8    Sens                       Sens (option A)                  D = débit, C = crédit (à vérifier)",
		"    9    Montant                    Montant (option A)               Numérique, " + decimal,
		"   10    Débit                      Montant débit (option B)         Numérique ; vide = 0",
		"   11    Crédit                     Montant crédit (option B)        Numérique ; vide = 0",
		"",
		"   Montants : ne rattachez qu'UNE paire de colonnes, sinon le montant est lu deux fois.",
		"   Option B recommandée (colonnes 10 et 11). Les colonnes non importées doivent rester déclarées",
		"   à leur place (champ « Non géré » / « Ignorer » / « Zone libre » selon la version (à vérifier)).",
		"   Colonne 6 : pour l'analytique, choisissez le plan analytique dans les propriétés du champ",
		"   Section analytique (à vérifier) et créez les sections (codes des sites) avant l'import.",
		"",
		"4. ENREGISTRER : Sage crée le fichier .ema (ex. RADEX_PAIE_OD.ema), réutilisable chaque mois.",
		"",
		"5. COMPTES À CRÉER AVANT L'IMPORT (voir " + SageKitChartName + ")",
	}
	for _, line := range SageChart(config) {
		entry := fmt.Sprintf("   %-10s %-3s %s", line.Account, line.Sens, line.Label)
		if line.Tiers != "" {
			entry += " — tiers : " + line.Tiers
		}
		lines = append(lines, entry)
	}
	if config.NetPerEmployee {
		lines = append(lines, "   Net par salarié activé : une ligne de net par salarié, matricule en compte tiers",
			"   (les comptes tiers doivent exister dans Sage).")
	}
	lines = append(lines,
		"",
		"6. TESTER AVANT LE PREMIER VRAI IMPORT",
		"   Sur une copie du dossier Sage : Fichier > Import > Format paramétrable…, puis vérifiez la pièce,",
		"   la date de fin de mois et l'équilibre du journal "+config.JournalCode+" (total débit = total crédit).",
		"   En cas d'écart : saisissez une petite OD à la main, exportez-la avec le même format et comparez",
		"   le fichier exporté avec celui de Radex (date, décimales, ordre des colonnes, encodage).",
		"",
	)
	return append([]byte("\xEF\xBB\xBF"), []byte(strings.Join(lines, "\r\n"))...)
}

// SageConfigKit is the ZIP of the chart and the guide.
func SageConfigKit(config SageConfig, modified time.Time) ([]byte, error) {
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	for _, file := range []struct {
		name    string
		content []byte
	}{{SageKitChartName, SageChartCSV(config)}, {SageKitGuideName, SageFormatGuide(config)}} {
		entry, err := archive.CreateHeader(&zip.FileHeader{Name: file.name, Method: zip.Deflate, Modified: modified})
		if err != nil {
			return nil, err
		}
		if _, err := entry.Write(file.content); err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
