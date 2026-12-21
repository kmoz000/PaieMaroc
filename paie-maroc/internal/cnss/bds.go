// Package cnss implements the fixed-width CNSS e-BDS exchange contract.
package cnss

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

const recordLength = 260

// monthlyCeiling is the CNSS monthly ceiling (salaire plafonné) of a period,
// AAAAMM or AAAA-MM, from the payroll rules of that month.
func monthlyCeiling(period string) int64 {
	period = strings.TrimSpace(period)
	if len(period) == 6 && digits(period) {
		period = period[:4] + "-" + period[4:]
	}
	rules, _ := payroll.RulesFor(period)
	return rules.CNSS.MonthlyCeilingCentimes
}

// Declaration is the payroll data added to a CNSS pre-established employee.
type Declaration struct {
	CNSS                    string
	FullName                string
	CIN                     string
	Days                    int
	GrossCentimes           int64
	CappedGrossCentimes     int64
	Situation               string
	FamilyAllowanceReversal int64
	// EmployeeID (matricule) names the employee in the warnings.
	EmployeeID string
	// problem: the payroll line cannot be declared (CNSS number shared by
	// several employees, payroll not calculable…): left out with a warning.
	problem string
}

// Warning is an employee line left out of the declaration so that the rest
// is still declared ("warn, never block"); same fields as exporter.Warning.
type Warning struct {
	EmployeeID string `json:"employeeId,omitempty"`
	Employee   string `json:"employee,omitempty"`
	Field      string `json:"field"`
	Message    string `json:"message"`
	Action     string `json:"action"`
}

// Actions of the warnings.
const (
	ActionExcludedB02 = "ligne B02 non déclarée, totaux B03 et B06 recalculés"
	ActionExcludedB04 = "ligne B04 non déclarée, totaux B05 et B06 recalculés"
)

// maxWarnings bounds the list (one problem per row on 100 000 rows).
const maxWarnings = 500

func addWarning(list []Warning, warning Warning) []Warning {
	switch {
	case len(list) < maxWarnings:
		return append(list, warning)
	case len(list) == maxWarnings:
		return append(list, Warning{Field: "avertissements", Message: "d'autres avertissements ont été omis", Action: "liste tronquée"})
	}
	return list
}

// DataSource permits disk-backed lookups and entrant iteration for very large files.
type DataSource interface {
	Existing(cnss string) (Declaration, bool, error)
	WalkEntrants(yield func(Declaration) error) error
}

// Totals are returned after a complete, successful stream.
type Totals struct {
	ExistingCount  int64
	EntrantCount   int64
	EmployeeCount  int64
	Days           int64
	GrossCentimes  int64
	CappedCentimes int64
	Checksums      int64
	// Warnings: employee lines left out (the file stays valid without them).
	Warnings []Warning
	// Excluded counts the lines left out (B02 and B04).
	Excluded int64
	// PreEstablished: the préétabli employees not declared from the payroll
	// (left out, or declared with the situation chosen for them). The screen
	// offers a situation code for each.
	PreEstablished []PreEstablishedLine
	// MissingPreEstablished counts the préétabli employees without a B02
	// line (no situation chosen): the file no longer matches its A03 and
	// Damancom will probably refuse it (MissingPreEstablishedWarning).
	MissingPreEstablished int
}

// PreEstablishedLine is an A02 employee that the payroll could not declare.
type PreEstablishedLine struct {
	CNSS       string `json:"cnss"`
	Name       string `json:"name"`
	EmployeeID string `json:"employeeId,omitempty"`
	Reason     string `json:"reason"`
	// Situation: the code chosen by the user ("" = none: the line is left
	// out of the file and Damancom will probably refuse it).
	Situation string `json:"situation"`
}

// SituationCodes are the e-BDS situation codes of a B02 line declared with
// 0 jour and 0 salaire (préétabli employee without pay this month).
var SituationCodes = []struct{ Code, Label string }{
	{"SO", "Sortant (sortie de l'entreprise)"},
	{"DE", "Décédé"},
	{"IT", "Maternité"},
	{"IL", "Maladie"},
	{"AT", "Accident de travail"},
	{"CS", "Congé sans solde"},
	{"MS", "Maintenu sans salaire"},
	{"MP", "Maladie professionnelle"},
}

// ValidSituationCode reports whether code may be chosen for an A02 line.
func ValidSituationCode(code string) bool {
	for _, item := range SituationCodes {
		if item.Code == code {
			return true
		}
	}
	return false
}

// MissingPreEstablishedWarning is the first warning when préétabli employees
// have no B02 line: the file no longer matches its A03.
func MissingPreEstablishedWarning(count int) Warning {
	return Warning{
		Field:   "préétabli CNSS",
		Message: fmt.Sprintf("fichier probablement refusé par Damancom : %d salarié(s) du préétabli sans ligne ; choisissez leur situation", count),
		Action:  "choisissez la situation (SO, CS…) de chacun puis régénérez",
	}
}

type sectionTotals struct {
	count     int64
	cnss      int64
	days      int64
	gross     int64
	capped    int64
	checksum  int64
	children  int64
	afPay     int64
	afDeduct  int64
	afNet     int64
	afReverse int64
}

// Generate transforms a CNSS pre-established A00-A03 stream into B00-B06.
// It uses constant memory apart from the caller-provided DataSource.
func Generate(preEstablished io.Reader, output io.Writer, source DataSource) (Totals, error) {
	return generate(preEstablished, output, source, "", nil)
}

// GenerateForPeriod also requires the YYYYMM period embedded in A01/A02/A03
// to match the active payroll period selected by the user.
func GenerateForPeriod(preEstablished io.Reader, output io.Writer, source DataSource, expectedPeriod string) (Totals, error) {
	return generate(preEstablished, output, source, expectedPeriod, nil)
}

// GenerateWithSituations is GenerateForPeriod where a préétabli employee the
// payroll cannot declare is written with the situation chosen for its CNSS
// number (0 jour, 0 salaire) instead of being left out.
func GenerateWithSituations(preEstablished io.Reader, output io.Writer, source DataSource, expectedPeriod string, situations map[string]string) (Totals, error) {
	return generate(preEstablished, output, source, expectedPeriod, situations)
}

func generate(preEstablished io.Reader, output io.Writer, source DataSource, expectedPeriod string, situations map[string]string) (Totals, error) {
	if source == nil {
		return Totals{}, errors.New("source de paie absente")
	}
	if expectedPeriod != "" && (len(expectedPeriod) != 6 || !digits(expectedPeriod)) {
		return Totals{}, errors.New("la période e-BDS attendue doit respecter AAAAMM")
	}
	scanner := bufio.NewScanner(preEstablished)
	scanner.Buffer(make([]byte, 4*1024), recordLength+2)
	writer := bufio.NewWriterSize(output, 64*1024)

	var existing sectionTotals
	// read: the A02 lines of the préétabli (checked against A03); omitted:
	// those left out; B03 carries read minus omitted (the B02 lines written).
	var read, omitted preEstablishedTotals
	warnings := []Warning{}
	var excluded int64
	preLines := []PreEstablishedLine{}
	missing := 0
	var affiliate string
	var period string
	var lastCNSS string
	seen := map[string]bool{"A00": false, "A01": false, "A03": false}

	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if len(line) != recordLength {
			return Totals{}, fmt.Errorf("ligne %d: longueur %d, attendu %d", lineNumber(seen, existing.count), len(line), recordLength)
		}
		if !isASCII(line) {
			return Totals{}, errors.New("le préétabli doit contenir uniquement des caractères ASCII")
		}

		switch line[:3] {
		case "A00":
			if seen["A00"] {
				return Totals{}, errors.New("plusieurs enregistrements A00")
			}
			seen["A00"] = true
			converted := "B00" + line[3:17] + "B0" + line[19:]
			if err := writeRecord(writer, converted); err != nil {
				return Totals{}, err
			}
		case "A01":
			if !seen["A00"] || seen["A01"] {
				return Totals{}, errors.New("ordre ou doublon A01 invalide")
			}
			seen["A01"] = true
			affiliate = line[3:10]
			period = line[10:16]
			if !digits(affiliate) || !digits(period) {
				return Totals{}, errors.New("l'affilié et la période A01 doivent être numériques")
			}
			if expectedPeriod != "" && period != expectedPeriod {
				return Totals{}, fmt.Errorf("le préétabli concerne %s, pas la période active %s", period, expectedPeriod)
			}
			if !validCheckNumber(affiliate) {
				return Totals{}, errors.New("la clé du numéro d'affilié A01 est invalide")
			}
			if err := writeRecord(writer, "B01"+line[3:]); err != nil {
				return Totals{}, err
			}
		case "A02":
			if !seen["A01"] || seen["A03"] {
				return Totals{}, errors.New("ordre A02 invalide")
			}
			if line[3:10] != affiliate || line[10:16] != period {
				return Totals{}, errors.New("affilié ou période incohérent dans A02")
			}
			cnssNumber := line[16:25]
			if !digits(cnssNumber) {
				return Totals{}, errors.New("le numéro CNSS A02 doit contenir 9 chiffres")
			}
			if !digits(line[85:105]) {
				return Totals{}, errors.New("les allocations familiales A02 doivent être numériques")
			}
			if lastCNSS != "" && cnssNumber < lastCNSS {
				return Totals{}, errors.New("les A02 ne sont pas triés par numéro CNSS")
			}
			lastCNSS = cnssNumber
			read.add(line)
			declaration, found, err := source.Existing(cnssNumber)
			if err != nil {
				return Totals{}, fmt.Errorf("recherche salarié %s: %w", cnssNumber, err)
			}
			// A line that cannot be declared is left out: the other employees
			// are declared and B03/B06 count only what was written.
			problem := ""
			switch {
			case !found:
				// Not declared with 0 jour / 0 salaire: the e-BDS only allows
				// that with a situation code (SO, CS…), and choosing one is a
				// declaration the employer has to make.
				problem = "salarié du préétabli absent de la paie de la période : déclarez-le sur Damancom avec sa situation (SO sortant, CS congé sans solde…) ou ajoutez-le à la paie"
			case declaration.problem != "":
				problem = declaration.problem
			}
			var record string
			var row sectionTotals
			if problem == "" {
				record, row, err = existingRecord(line, declaration)
				if err != nil {
					problem = err.Error()
				}
			}
			name := strings.TrimSpace(line[25:85])
			if found && strings.TrimSpace(declaration.FullName) != "" {
				name = strings.TrimSpace(declaration.FullName)
			}
			if problem != "" {
				// The situation chosen by the user: 0 jour, 0 salaire and the code.
				pre := PreEstablishedLine{CNSS: cnssNumber, Name: name, EmployeeID: declaration.EmployeeID, Reason: problem}
				if code := situations[cnssNumber]; ValidSituationCode(code) {
					situated := Declaration{EmployeeID: declaration.EmployeeID, FullName: declaration.FullName, Situation: code}
					if situatedRecord, situatedRow, situatedErr := existingRecord(line, situated); situatedErr == nil {
						pre.Situation = code
						preLines = append(preLines, pre)
						if err := writeRecord(writer, situatedRecord); err != nil {
							return Totals{}, err
						}
						addTotals(&existing, situatedRow)
						continue
					}
				}
				preLines = append(preLines, pre)
				missing++
				field := problemField(problem)
				if !found {
					field = "préétabli CNSS"
				}
				warnings = addWarning(warnings, Warning{
					EmployeeID: declaration.EmployeeID, Employee: name + " · CNSS " + cnssNumber,
					Field: field, Message: problem, Action: ActionExcludedB02,
				})
				omitted.add(line)
				excluded++
				continue
			}
			if err := writeRecord(writer, record); err != nil {
				return Totals{}, err
			}
			addTotals(&existing, row)
		case "A03":
			if !seen["A01"] || seen["A03"] {
				return Totals{}, errors.New("ordre ou doublon A03 invalide")
			}
			seen["A03"] = true
			if line[3:10] != affiliate || line[10:16] != period {
				return Totals{}, errors.New("affilié ou période incohérent dans A03")
			}
			if !digits(line[16:79]) {
				return Totals{}, errors.New("les totaux A03 doivent être numériques")
			}
			if parseNumeric(line[16:22]) != read.count {
				return Totals{}, errors.New("le nombre A03 ne correspond pas aux lignes A02")
			}
			if parseNumeric(line[64:79]) != read.cnss {
				return Totals{}, errors.New("le total des immatriculations A03 est incohérent")
			}
			// Sums of the A02 lines written (equal to the A03 totals when the
			// préétabli is consistent): B03 always adds up to its B02 lines.
			existing.children = read.children - omitted.children
			existing.afPay = read.afPay - omitted.afPay
			existing.afDeduct = read.afDeduct - omitted.afDeduct
			existing.afNet = read.afNet - omitted.afNet
			record, err := existingSummary(line, existing)
			if err != nil {
				return Totals{}, err
			}
			if err := writeRecord(writer, record); err != nil {
				return Totals{}, err
			}
		default:
			return Totals{}, fmt.Errorf("type préétabli inconnu: %q", line[:3])
		}
	}
	if err := scanner.Err(); err != nil {
		return Totals{}, fmt.Errorf("lecture du préétabli: %w", err)
	}
	if !seen["A00"] || !seen["A01"] || !seen["A03"] {
		return Totals{}, errors.New("préétabli incomplet: A00, A01 et A03 sont obligatoires")
	}

	var entrants sectionTotals
	err := source.WalkEntrants(func(declaration Declaration) error {
		problem := declaration.problem
		var record string
		var row sectionTotals
		if problem == "" {
			var err error
			record, row, err = entrantRecord(affiliate, period, declaration)
			if err != nil {
				problem = err.Error()
			}
		}
		if problem != "" {
			who := strings.TrimSpace(declaration.FullName)
			if number := strings.TrimSpace(declaration.CNSS); number != "" && number != "000000000" {
				who = strings.TrimSpace(who + " · CNSS " + number)
			}
			warnings = addWarning(warnings, Warning{
				EmployeeID: declaration.EmployeeID, Employee: who,
				Field: problemField(problem), Message: problem, Action: ActionExcludedB04,
			})
			excluded++
			return nil
		}
		if err := writeRecord(writer, record); err != nil {
			return err
		}
		addTotals(&entrants, row)
		return nil
	})
	if err != nil {
		return Totals{}, fmt.Errorf("salariés entrants: %w", err)
	}
	if entrants.count == 0 {
		empty := "B04" + affiliate + period + strings.Repeat(" ", 9+60+8) + strings.Repeat("0", 2+13+9+19) + strings.Repeat(" ", 124)
		if err := writeRecord(writer, empty); err != nil {
			return Totals{}, err
		}
	}
	entrantSummary, err := summaryRecord("B05", affiliate, period, entrants)
	if err != nil {
		return Totals{}, err
	}
	if err := writeRecord(writer, entrantSummary); err != nil {
		return Totals{}, err
	}
	global := mergeTotals(existing, entrants)
	globalSummary, err := summaryRecord("B06", affiliate, period, global)
	if err != nil {
		return Totals{}, err
	}
	if err := writeRecord(writer, globalSummary); err != nil {
		return Totals{}, err
	}
	if err := writer.Flush(); err != nil {
		return Totals{}, fmt.Errorf("finalisation BDS: %w", err)
	}
	// Nothing declarable: no file (as every export), the warnings say why.
	if global.count == 0 && excluded > 0 {
		return Totals{Warnings: warnings, Excluded: excluded, PreEstablished: preLines, MissingPreEstablished: missing},
			fmt.Errorf("aucun salarié déclarable : %s", warnings[0].Message)
	}

	return Totals{
		ExistingCount:  existing.count,
		EntrantCount:   entrants.count,
		EmployeeCount:  global.count,
		Days:           global.days,
		GrossCentimes:  global.gross,
		CappedCentimes: global.capped,
		Checksums:      global.checksum,
		Warnings:       warnings,
		Excluded:       excluded,
		PreEstablished: preLines,
		// The caller shows MissingPreEstablishedWarning first when > 0.
		MissingPreEstablished: missing,
	}, nil
}

// problemField names the field of a left-out line for the warning list.
func problemField(problem string) string {
	switch {
	case strings.Contains(problem, "largeur"):
		return "grossCentimes"
	case strings.Contains(problem, "CNSS"):
		return "cnss"
	case strings.Contains(problem, "CIN") || strings.Contains(problem, "nom"):
		return "lastName"
	case strings.Contains(problem, "jour"):
		return "daysWorked"
	case strings.Contains(problem, "situation"):
		return "situation"
	default:
		return "grossCentimes"
	}
}

// preEstablishedTotals sums the A02 fields that A03 totals.
type preEstablishedTotals struct {
	count, cnss, children, afPay, afDeduct, afNet int64
}

func (totals *preEstablishedTotals) add(a02 string) {
	totals.count++
	totals.cnss += parseNumeric(a02[16:25])
	totals.children += parseNumeric(a02[85:87])
	totals.afPay += parseNumeric(a02[87:93])
	totals.afDeduct += parseNumeric(a02[93:99])
	totals.afNet += parseNumeric(a02[99:105])
}

func existingRecord(preEstablished string, declaration Declaration) (string, sectionTotals, error) {
	declaration.CNSS = preEstablished[16:25]
	if err := validateDeclaration(declaration, false, monthlyCeiling(preEstablished[10:16])); err != nil {
		return "", sectionTotals{}, err
	}
	afReverse := declaration.FamilyAllowanceReversal
	afNet := parseNumeric(preEstablished[99:105])
	if declaration.Situation == "SO" || declaration.Situation == "DE" {
		afReverse = afNet
	}
	if afReverse > afNet {
		return "", sectionTotals{}, errors.New("l'AF à reverser dépasse l'AF nette du préétabli")
	}
	cnssNumber := parseNumeric(declaration.CNSS)
	checksum := cnssNumber + afReverse + int64(declaration.Days) + declaration.GrossCentimes + declaration.CappedGrossCentimes + situationRank(declaration.Situation)
	if err := validateWidths(map[string]numericField{
		"AF à reverser": {afReverse, 6}, "jours": {int64(declaration.Days), 2},
		"salaire réel": {declaration.GrossCentimes, 13}, "salaire plafonné": {declaration.CappedGrossCentimes, 9},
		"somme de contrôle": {checksum, 19},
	}); err != nil {
		return "", sectionTotals{}, err
	}
	record := "B02" + preEstablished[3:105] +
		numeric(afReverse, 6) +
		numeric(int64(declaration.Days), 2) +
		numeric(declaration.GrossCentimes, 13) +
		numeric(declaration.CappedGrossCentimes, 9) +
		fixed(declaration.Situation, 2) +
		numeric(checksum, 19) +
		strings.Repeat(" ", 104)
	return record, sectionTotals{
		count: 1, cnss: cnssNumber, days: int64(declaration.Days), gross: declaration.GrossCentimes,
		capped: declaration.CappedGrossCentimes, checksum: checksum, afReverse: afReverse,
	}, nil
}

func existingSummary(preEstablished string, totals sectionTotals) (string, error) {
	if err := validateSummaryWidths(totals, true); err != nil {
		return "", err
	}
	// Affiliate and period as in A03; the count, children, family allowance
	// and immatriculation totals are those of the B02 lines written (equal
	// to A03 when no line was left out).
	record := "B03" + preEstablished[3:16] +
		numeric(totals.count, 6) +
		numeric(totals.children, 6) +
		numeric(totals.afPay, 12) +
		numeric(totals.afDeduct, 12) +
		numeric(totals.afNet, 12) +
		numeric(totals.cnss, 15) +
		numeric(totals.afReverse, 12) +
		numeric(totals.days, 6) +
		numeric(totals.gross, 15) +
		numeric(totals.capped, 13) +
		numeric(totals.checksum, 19) +
		strings.Repeat(" ", 116)
	if len(record) != recordLength {
		return "", errors.New("erreur interne de longueur B03")
	}
	return record, nil
}

func entrantRecord(affiliate, period string, declaration Declaration) (string, sectionTotals, error) {
	if declaration.CNSS == "" {
		declaration.CNSS = "000000000"
	}
	if err := validateDeclaration(declaration, true, monthlyCeiling(period)); err != nil {
		return "", sectionTotals{}, err
	}
	if !isASCII(latin(declaration.FullName)) || !isASCII(latin(declaration.CIN)) {
		return "", sectionTotals{}, errors.New("nom ou CIN sans équivalent en lettres latines (le fichier e-BDS est en ASCII) : saisissez-les en lettres latines")
	}
	cnssNumber := parseNumeric(declaration.CNSS)
	checksum := cnssNumber + int64(declaration.Days) + declaration.GrossCentimes + declaration.CappedGrossCentimes
	if err := validateWidths(map[string]numericField{
		"jours entrant": {int64(declaration.Days), 2}, "salaire réel entrant": {declaration.GrossCentimes, 13},
		"salaire plafonné entrant": {declaration.CappedGrossCentimes, 9}, "somme de contrôle entrant": {checksum, 19},
	}); err != nil {
		return "", sectionTotals{}, err
	}
	record := "B04" + affiliate + period +
		numericText(declaration.CNSS, 9) +
		fixed(latin(declaration.FullName), 60) +
		fixed(latin(declaration.CIN), 8) +
		numeric(int64(declaration.Days), 2) +
		numeric(declaration.GrossCentimes, 13) +
		numeric(declaration.CappedGrossCentimes, 9) +
		numeric(checksum, 19) +
		strings.Repeat(" ", 124)
	return record, sectionTotals{
		count: 1, cnss: cnssNumber, days: int64(declaration.Days), gross: declaration.GrossCentimes,
		capped: declaration.CappedGrossCentimes, checksum: checksum,
	}, nil
}

func summaryRecord(kind, affiliate, period string, totals sectionTotals) (string, error) {
	if err := validateSummaryWidths(totals, false); err != nil {
		return "", err
	}
	return kind + affiliate + period +
		numeric(totals.count, 6) +
		numeric(totals.cnss, 15) +
		numeric(totals.days, 6) +
		numeric(totals.gross, 15) +
		numeric(totals.capped, 13) +
		numeric(totals.checksum, 19) +
		strings.Repeat(" ", 170), nil
}

type numericField struct {
	value int64
	width int
}

func validateSummaryWidths(totals sectionTotals, existing bool) error {
	fields := map[string]numericField{
		"nombre de salariés": {totals.count, 6}, "total immatriculations": {totals.cnss, 15},
		"total jours": {totals.days, 6}, "total salaires réels": {totals.gross, 15},
		"total salaires plafonnés": {totals.capped, 13}, "total contrôles": {totals.checksum, 19},
	}
	if existing {
		fields["total AF à reverser"] = numericField{totals.afReverse, 12}
	}
	return validateWidths(fields)
}

func validateWidths(fields map[string]numericField) error {
	for name, field := range fields {
		if field.value < 0 || len(strconv.FormatInt(field.value, 10)) > field.width {
			return fmt.Errorf("%s dépasse la largeur CNSS de %d chiffres", name, field.width)
		}
	}
	return nil
}

func validateDeclaration(declaration Declaration, entrant bool, ceiling int64) error {
	validSituation := map[string]bool{"": true, "SO": true, "DE": true, "IT": true, "IL": true, "AT": true, "CS": true, "MS": true, "MP": true}
	if !entrant && !validSituation[declaration.Situation] {
		return fmt.Errorf("code situation invalide: %q", declaration.Situation)
	}
	if entrant && declaration.Situation != "" {
		return errors.New("un entrant B04 ne porte pas de code situation")
	}
	if declaration.Days < 0 || declaration.Days > 26 {
		return errors.New("le nombre de jours doit être compris entre 0 et 26")
	}
	if declaration.GrossCentimes < 0 || declaration.CappedGrossCentimes < 0 {
		return errors.New("les salaires ne peuvent pas être négatifs")
	}
	if declaration.CappedGrossCentimes > declaration.GrossCentimes {
		return errors.New("le salaire plafonné dépasse le salaire réel")
	}
	if declaration.CNSS != "999999999" && declaration.CappedGrossCentimes > ceiling {
		return fmt.Errorf("le salaire plafonné dépasse le plafond CNSS de %d,%02d MAD", ceiling/100, ceiling%100)
	}
	if declaration.Situation == "CS" || declaration.Situation == "MS" {
		if declaration.Days != 0 || declaration.GrossCentimes != 0 || declaration.CappedGrossCentimes != 0 {
			return errors.New("CS et MS exigent zéro jour et zéro salaire")
		}
	}
	if declaration.Situation == "" && declaration.CNSS != "999999999" {
		if declaration.Days == 0 || declaration.GrossCentimes == 0 || declaration.CappedGrossCentimes == 0 {
			return errors.New("une situation normale exige jours et salaires renseignés")
		}
	}
	if entrant {
		if declaration.CNSS == "000000000" && (strings.TrimSpace(declaration.FullName) == "" || strings.TrimSpace(declaration.CIN) == "") {
			return errors.New("un entrant sans numéro CNSS exige le nom complet et le CIN")
		}
		if declaration.CNSS == "999999999" && declaration.Days != 0 {
			return errors.New("la main-d'œuvre occasionnelle est déclarée sans jours")
		}
		if declaration.CNSS != "000000000" && declaration.CNSS != "999999999" && !validCNSS(declaration.CNSS) {
			return errors.New("numéro CNSS entrant invalide (9 chiffres)")
		}
	}
	return nil
}

// validCNSS: 9 digits (no check digit is enforced; see mavalid.CNSSNumber).
func validCNSS(value string) bool {
	if len(value) != 9 {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// validCheckNumber checks the key of an affiliate or immatriculation number
// (shared with the employee save-time check).
func validCheckNumber(value string) bool {
	return payroll.ValidCheckNumber(value)
}

func situationRank(situation string) int64 {
	ranks := map[string]int64{"": 0, "SO": 1, "DE": 2, "IT": 3, "IL": 4, "AT": 5, "CS": 6, "MS": 7, "MP": 8}
	return ranks[situation]
}

func addTotals(total *sectionTotals, row sectionTotals) {
	total.count += row.count
	total.cnss += row.cnss
	total.days += row.days
	total.gross += row.gross
	total.capped += row.capped
	total.checksum += row.checksum
	total.afReverse += row.afReverse
}

func mergeTotals(first, second sectionTotals) sectionTotals {
	addTotals(&first, second)
	return first
}

func writeRecord(writer *bufio.Writer, record string) error {
	if len(record) != recordLength {
		return fmt.Errorf("erreur interne: enregistrement %s de %d caractères", record[:3], len(record))
	}
	if !isASCII(record) {
		return fmt.Errorf("enregistrement %s contient un caractère non ASCII", record[:3])
	}
	if _, err := writer.WriteString(record + "\n"); err != nil {
		return fmt.Errorf("écriture %s: %w", record[:3], err)
	}
	return nil
}

func numeric(value int64, width int) string {
	text := strconv.FormatInt(value, 10)
	if len(text) > width {
		return strings.Repeat("9", width)
	}
	return strings.Repeat("0", width-len(text)) + text
}

func numericText(value string, width int) string {
	if len(value) > width {
		value = value[len(value)-width:]
	}
	return strings.Repeat("0", width-len(value)) + value
}

// latin writes accented Latin letters without their accent (Saïd → Said);
// other scripts are left as they are (and refused by the ASCII check).
func latin(value string) string {
	var builder strings.Builder
	for _, r := range norm.NFD.String(value) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		builder.WriteRune(r)
	}
	return builder.String()
}

func fixed(value string, width int) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	if len(value) > width {
		value = value[:width]
	}
	return value + strings.Repeat(" ", width-len(value))
}

func parseNumeric(value string) int64 {
	number, _ := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	return number
}

func isASCII(value string) bool {
	for _, character := range value {
		if character < 9 || character > 126 || (character > 13 && character < 32) {
			return false
		}
	}
	return true
}

func digits(value string) bool {
	if value == "" {
		return false
	}
	for _, character := range value {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

func lineNumber(seen map[string]bool, details int64) int64 {
	line := details + 1
	if seen["A00"] {
		line++
	}
	if seen["A01"] {
		line++
	}
	return line
}
