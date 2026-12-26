// Package exporter produces deterministic, locally generated payroll files.
package exporter

import (
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// Format identifies an export contract.
type Format string

const (
	FormatSIMT500     Format = "simt500"
	FormatCSV         Format = "csv"
	FormatISO20022    Format = "iso20022"
	FormatCNSSControl Format = "cnss-control"
)

// Company contains the ordering party data required by payment exports.
type Company struct {
	Name          string `json:"name"`
	AffiliateCNSS string `json:"affiliateCnss"`
	RIB           string `json:"rib"`
	Participant   string `json:"participant"`
}

// Request is a fully specified, reproducible export operation.
type Request struct {
	Format      Format              `json:"format"`
	Company     Company             `json:"company"`
	Payroll     payroll.BatchResult `json:"payroll"`
	Period      string              `json:"period"`
	ExecutionAt time.Time           `json:"executionAt"`
	BatchNumber int                 `json:"batchNumber"`
	Sage        SageConfig          `json:"sage"`
	// StartDay / EndDay (1-31) restrict a bank transfer file to part of the pay
	// month (dayslice.go); 0/0 = the whole month.
	StartDay int `json:"startDay,omitempty"`
	EndDay   int `json:"endDay,omitempty"`
}

// File is the generated artifact and its control metadata.
type File struct {
	Name          string `json:"name"`
	MediaType     string `json:"mediaType"`
	Content       []byte `json:"content"`
	RecordCount   int    `json:"recordCount"`
	TotalCentimes int64  `json:"totalCentimes"`
	Contract      string `json:"contract"`
	// Warnings lists what was left out or blanked so the file could be
	// written anyway ("warn, never block").
	Warnings []Warning `json:"warnings"`
}

// Generate validates common data and dispatches to the selected format. Rows
// that would make the file invalid are left out and reported in
// File.Warnings; an error means no file can be written at all.
func Generate(request Request) (File, error) {
	file, err := generate(request)
	if file.Warnings == nil {
		file.Warnings = []Warning{}
	}
	return file, err
}

func generate(request Request) (File, error) {
	if err := ValidateDaySlice(request.Format, request.Period, request.StartDay, request.EndDay); err != nil {
		return File{}, err
	}
	if request.Format == FormatSIMT500 || request.Format == FormatISO20022 {
		request = transferRowsOnly(request)
	}
	if request.partialSlice() && len(request.Payroll.Rows) > 0 {
		var err error
		if request, err = applyDaySlice(request); err != nil {
			return File{}, err
		}
	}
	request, warnings, err := prepareRequest(request)
	if err != nil {
		return File{Warnings: warnings}, err
	}

	var file File
	switch request.Format {
	case FormatSIMT500:
		file, err = generateSIMT500(request)
	case FormatCSV:
		file, err = generateCSV(request)
	case FormatISO20022:
		file, err = generateISO20022(request)
	case FormatCNSSControl:
		file, err = generateCNSSControl(request)
	case FormatSage100:
		file, err = generateSage100(request)
	case FormatLivrePaie:
		file, err = generateLivrePaie(request)
	default:
		return File{}, fmt.Errorf("format d'export non pris en charge: %q", request.Format)
	}
	if err != nil {
		return File{Warnings: warnings}, err
	}
	file.Warnings = AppendWarnings(warnings, file.Warnings...)
	return file, nil
}

// transferRowsOnly keeps, in a bank transfer file, the employees paid by
// transfer with something to pay: cash (Espèces) and cheque employees are paid
// outside the file, and a zero net (advance = net) has nothing to transfer.
// The control total is the sum of the rows kept.
func transferRowsOnly(request Request) Request {
	rows := make([]payroll.Result, 0, len(request.Payroll.Rows))
	var total int64
	for _, row := range request.Payroll.Rows {
		if row.NetPay != 0 && row.Employee.PaidByTransfer() {
			rows = append(rows, row)
			total += row.NetPay
		}
	}
	if len(rows) == len(request.Payroll.Rows) {
		return request
	}
	request.Payroll.Rows = rows
	request.Payroll.NetTotalCentimes = total
	return request
}

// prepareRequest checks what no file can do without (a period, a date, a lot
// number, and for a bank transfer the ordering account) and leaves out, with a
// warning, every row that would make the file invalid: a transfer without a
// valid RIB, a negative or (bank) zero net, a SIMT beneficiary name with no
// Latin letter. The control total is recomputed from the rows kept. Data that
// is only incomplete (CSV row of a transfer employee without RIB) is written
// with a blank cell and a warning.
func prepareRequest(request Request) (Request, []Warning, error) {
	warnings := []Warning{}
	if request.Period == "" {
		return request, nil, errors.New("la période de paie est obligatoire")
	}
	if request.ExecutionAt.IsZero() {
		return request, nil, errors.New("la date d'exécution est obligatoire")
	}
	if request.BatchNumber < 0 || request.BatchNumber > 9999 {
		return request, nil, errors.New("le numéro de lot doit être compris entre 0 et 9999")
	}
	// The Sage OD is still a valid file without any écriture (warning
	// « aucun montant pour cette période »), so it never stops here.
	if len(request.Payroll.Rows) == 0 && request.Format != FormatSage100 {
		if request.Format == FormatSIMT500 || request.Format == FormatISO20022 {
			return request, nil, errors.New("aucun salarié payé par virement dans cette sélection (espèces et chèques ne figurent pas dans un fichier de virement)")
		}
		return request, nil, errors.New("aucun salarié à exporter")
	}
	// The batch total must match its rows: a mismatch is a calculation bug,
	// not missing data.
	var total int64
	for _, row := range request.Payroll.Rows {
		total += row.NetPay
	}
	if total != request.Payroll.NetTotalCentimes {
		return request, nil, fmt.Errorf("total de contrôle incohérent: lignes=%d, lot=%d", total, request.Payroll.NetTotalCentimes)
	}

	bankTransfer := request.Format == FormatSIMT500 || request.Format == FormatISO20022
	if bankTransfer {
		// The ordering account is in every line of the file: nothing can be
		// written without it.
		if len(compactDigits(request.Company.RIB)) != 24 {
			return request, nil, errors.New("le RIB de l'entreprise doit contenir 24 chiffres (Paramètres société, ou RIB du site)")
		}
		if !ValidRIB(request.Company.RIB) {
			return request, nil, errors.New("la clé du RIB de l'entreprise est incorrecte (2 derniers chiffres)")
		}
	}
	kept := make([]payroll.Result, 0, len(request.Payroll.Rows))
	for _, row := range request.Payroll.Rows {
		employee := row.Employee
		rib := compactDigits(employee.RIB)
		switch {
		case bankTransfer && len(rib) != 24:
			warnings = AppendWarnings(warnings, employeeWarning(employee, "rib", "RIB manquant ou incomplet (24 chiffres) : saisissez le RIB ou choisissez Espèces / Chèque", ActionExcluded))
			continue
		case bankTransfer && !ValidRIB(rib):
			warnings = AppendWarnings(warnings, employeeWarning(employee, "rib", "clé RIB incorrecte : la banque rejetterait le virement", ActionExcluded))
			continue
		case bankTransfer && row.NetPay <= 0:
			warnings = AppendWarnings(warnings, employeeWarning(employee, "netPay", "net à payer nul ou négatif : rien à virer", ActionExcluded))
			continue
		case request.Format == FormatSage100 && row.NetPay < 0:
			// Posted like any other row; the amount the employee owes is a
			// debit on the advances account (3431), the OD stays balanced.
			warnings = AppendWarnings(warnings, employeeWarning(employee, "netPay",
				"net à payer négatif (retenues supérieures au net) : le solde dû par le salarié est porté au débit du compte d'avances au personnel", ActionKept))
		case request.Format == FormatCSV && row.NetPay < 0:
			warnings = AppendWarnings(warnings, employeeWarning(employee, "netPay", "net à payer négatif (avance supérieure au net)", ActionExcluded))
			continue
		case request.Format == FormatSIMT500:
			if _, err := simtBeneficiaryName(employee); err != nil {
				warnings = AppendWarnings(warnings, employeeWarning(employee, "lastName", "nom sans lettre latine : la banque exige un nom en caractères latins", ActionExcluded))
				continue
			}
		case request.Format == FormatCSV && employee.PaidByTransfer() && len(rib) != 24:
			warnings = AppendWarnings(warnings, employeeWarning(employee, "rib", "RIB manquant ou incomplet (24 chiffres)", ActionBlank))
		}
		kept = append(kept, row)
	}
	if len(kept) == 0 && request.Format != FormatSage100 {
		return request, warnings, fmt.Errorf("aucune ligne exportable : %s", summarize(warnings))
	}
	if len(kept) != len(request.Payroll.Rows) {
		request.Payroll = withRows(request.Payroll, kept)
	}
	return request, warnings, nil
}

func generateSIMT500(request Request) (File, error) {
	issuerRIB := compactDigits(request.Company.RIB)
	participant := leftPadDigits(request.Company.Participant, 3)
	if participant == "000" {
		participant = issuerRIB[:3]
	}
	date := request.ExecutionAt.Format("20060102")
	sliceLabel, sliceRef := request.sliceTag()
	timeValue := request.ExecutionAt.Format("150405")

	header := strings.Join([]string{
		"10",
		"00000",
		"000000",
		leftPadDigits(strconv.Itoa(request.BatchNumber), 4),
		participant,
		date,
		timeValue,
		"MAD2",
		"32",
		strings.Repeat(" ", 460),
	}, "")

	lines := []string{header}
	for index, row := range request.Payroll.Rows {
		beneficiaryRIB := compactDigits(row.Employee.RIB)
		beneficiaryName, err := simtBeneficiaryName(row.Employee)
		if err != nil {
			return File{}, err
		}
		reference := fmt.Sprintf("%s%s-%04d", request.Period, sliceRef, index+1)
		line := strings.Join([]string{
			"04",
			"020",
			issuerRIB[:3],
			beneficiaryRIB[:3],
			issuerRIB[3:6],
			beneficiaryRIB[3:6],
			strings.Repeat(" ", 26),
			"MAD2",
			leftPadDigits(strconv.FormatInt(row.NetPay, 10), 16),
			strings.Repeat(" ", 37),
			"00",
			strings.Repeat(" ", 34),
			"1",
			fixedText(request.Company.Name, 35),
			fixedText(beneficiaryName, 35),
			issuerRIB,
			beneficiaryRIB,
			"00000000",
			fixedText("SALAIRE "+request.Period+sliceLabel, 35),
			fixedText("PAIE "+request.Period+sliceLabel, 35),
			strings.Repeat(" ", 140),
			fixedText(reference, 24),
			"MA",
			"N",
		}, "")
		if len(line) != 500 {
			return File{}, fmt.Errorf("erreur interne: ligne SIMT de %d caractères", len(line))
		}
		lines = append(lines, line)
	}

	footer := "11" +
		leftPadDigits(strconv.Itoa(len(request.Payroll.Rows)), 5) +
		leftPadDigits(strconv.FormatInt(request.Payroll.NetTotalCentimes, 10), 20) +
		strings.Repeat(" ", 473)
	lines = append(lines, footer)

	content := []byte(strings.Join(lines, "\r\n") + "\r\n")
	return File{
		Name:          "PAIE_SIMT500_" + request.Period + sliceRef + ".txt",
		MediaType:     "text/plain; charset=us-ascii",
		Content:       content,
		RecordCount:   len(request.Payroll.Rows),
		TotalCentimes: request.Payroll.NetTotalCentimes,
		Contract:      "SIMT500 — enregistrements fixes de 500 caractères",
	}, nil
}

func generateCSV(request Request) (File, error) {
	var buffer bytes.Buffer
	buffer.WriteString("\xEF\xBB\xBF")
	writer := csv.NewWriter(&buffer)
	writer.Comma = ';'
	writer.UseCRLF = true
	if err := writer.Write([]string{"Matricule", "Bénéficiaire", "RIB", "Montant MAD", "Motif"}); err != nil {
		return File{}, fmt.Errorf("écriture entête CSV: %w", err)
	}
	for _, row := range request.Payroll.Rows {
		record := []string{
			safeSpreadsheetCell(row.Employee.ID),
			safeSpreadsheetCell(row.Employee.FirstName + " " + row.Employee.LastName),
			completeRIB(row.Employee.RIB),
			formatMAD(row.NetPay),
			"SALAIRE " + request.Period,
		}
		if err := writer.Write(record); err != nil {
			return File{}, fmt.Errorf("écriture ligne CSV: %w", err)
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return File{}, fmt.Errorf("finalisation CSV: %w", err)
	}

	return File{
		Name:          "PAIE_CSV_" + request.Period + ".csv",
		MediaType:     "text/csv; charset=utf-8",
		Content:       buffer.Bytes(),
		RecordCount:   len(request.Payroll.Rows),
		TotalCentimes: request.Payroll.NetTotalCentimes,
		Contract:      "CSV universel UTF-8, séparateur point-virgule",
	}, nil
}

type isoDocument struct {
	XMLName                xml.Name                  `xml:"Document"`
	Xmlns                  string                    `xml:"xmlns,attr"`
	CustomerCreditTransfer isoCustomerCreditTransfer `xml:"CstmrCdtTrfInitn"`
}

type isoCustomerCreditTransfer struct {
	GroupHeader isoGroupHeader `xml:"GrpHdr"`
	PaymentInfo isoPaymentInfo `xml:"PmtInf"`
}

type isoGroupHeader struct {
	MessageID       string  `xml:"MsgId"`
	CreatedAt       string  `xml:"CreDtTm"`
	Transactions    int     `xml:"NbOfTxs"`
	ControlSum      string  `xml:"CtrlSum"`
	InitiatingParty isoName `xml:"InitgPty"`
}

type isoPaymentInfo struct {
	PaymentInfoID string        `xml:"PmtInfId"`
	PaymentMethod string        `xml:"PmtMtd"`
	BatchBooking  bool          `xml:"BtchBookg"`
	Transactions  int           `xml:"NbOfTxs"`
	ControlSum    string        `xml:"CtrlSum"`
	ExecutionDate string        `xml:"ReqdExctnDt"`
	Debtor        isoName       `xml:"Dbtr"`
	DebtorAccount isoAccount    `xml:"DbtrAcct"`
	DebtorAgent   isoAgent      `xml:"DbtrAgt"`
	ChargeBearer  string        `xml:"ChrgBr"`
	Transfers     []isoTransfer `xml:"CdtTrfTxInf"`
}

// isoAgent identifies the bank; Moroccan banks are identified by the RIB bank code
// when no BIC is configured (FinInstnId/Othr/Id).
type isoAgent struct {
	Institution isoInstitution `xml:"FinInstnId"`
}
type isoInstitution struct {
	Other isoGenericID `xml:"Othr"`
}

type isoName struct {
	Name string `xml:"Nm"`
}
type isoAccount struct {
	ID isoAccountID `xml:"Id"`
}
type isoAccountID struct {
	IBAN  string        `xml:"IBAN,omitempty"`
	Other *isoGenericID `xml:"Othr,omitempty"`
}
type isoGenericID struct {
	ID string `xml:"Id"`
}
type isoAmount struct {
	Currency string `xml:"Ccy,attr"`
	Value    string `xml:",chardata"`
}
type isoTransfer struct {
	PaymentID       isoPaymentID `xml:"PmtId"`
	Amount          isoAmount    `xml:"Amt>InstdAmt"`
	CreditorAgent   isoAgent     `xml:"CdtrAgt"`
	Creditor        isoName      `xml:"Cdtr"`
	CreditorAccount isoAccount   `xml:"CdtrAcct"`
	Remittance      string       `xml:"RmtInf>Ustrd"`
}
type isoPaymentID struct {
	EndToEndID string `xml:"EndToEndId"`
}

func generateISO20022(request Request) (File, error) {
	total := formatMAD(request.Payroll.NetTotalCentimes)
	sliceLabel, sliceRef := request.sliceTag()
	document := isoDocument{
		Xmlns: "urn:iso:std:iso:20022:tech:xsd:pain.001.001.03",
		CustomerCreditTransfer: isoCustomerCreditTransfer{
			GroupHeader: isoGroupHeader{
				MessageID:       "PAIE-" + request.Period + sliceRef + "-" + strconv.Itoa(request.BatchNumber),
				CreatedAt:       request.ExecutionAt.Format("2006-01-02T15:04:05"),
				Transactions:    len(request.Payroll.Rows),
				ControlSum:      total,
				InitiatingParty: isoName{Name: truncateRunes(request.Company.Name, 70)},
			},
			PaymentInfo: isoPaymentInfo{
				PaymentInfoID: "LOT-" + request.Period + sliceRef,
				PaymentMethod: "TRF",
				BatchBooking:  true,
				Transactions:  len(request.Payroll.Rows),
				ControlSum:    total,
				ExecutionDate: request.ExecutionAt.Format("2006-01-02"),
				Debtor:        isoName{Name: truncateRunes(request.Company.Name, 70)},
				DebtorAccount: account(request.Company.RIB),
				DebtorAgent:   bankAgent(request.Company.RIB),
				ChargeBearer:  "SLEV",
				Transfers:     []isoTransfer{},
			},
		},
	}
	for index, row := range request.Payroll.Rows {
		document.CustomerCreditTransfer.PaymentInfo.Transfers = append(
			document.CustomerCreditTransfer.PaymentInfo.Transfers,
			isoTransfer{
				PaymentID:       isoPaymentID{EndToEndID: fmt.Sprintf("%s%s-%04d", request.Period, sliceRef, index+1)},
				Amount:          isoAmount{Currency: "MAD", Value: formatMAD(row.NetPay)},
				CreditorAgent:   bankAgent(row.Employee.RIB),
				Creditor:        isoName{Name: truncateRunes(row.Employee.FirstName+" "+row.Employee.LastName, 70)},
				CreditorAccount: account(row.Employee.RIB),
				Remittance:      "SALAIRE " + request.Period + sliceLabel,
			},
		)
	}

	encoded, err := xml.MarshalIndent(document, "", "  ")
	if err != nil {
		return File{}, fmt.Errorf("encodage ISO 20022: %w", err)
	}
	content := append([]byte(xml.Header), encoded...)
	content = append(content, '\n')
	return File{
		Name:          "PAIE_ISO20022_" + request.Period + sliceRef + ".xml",
		MediaType:     "application/xml; charset=utf-8",
		Content:       content,
		RecordCount:   len(request.Payroll.Rows),
		TotalCentimes: request.Payroll.NetTotalCentimes,
		Contract:      "ISO 20022 pain.001.001.03 — validation bancaire requise",
	}, nil
}

func generateCNSSControl(request Request) (File, error) {
	var buffer bytes.Buffer
	writer := csv.NewWriter(&buffer)
	writer.Comma = ';'
	writer.UseCRLF = true
	if err := writer.Write([]string{
		"AFFILIE", "PERIODE", "MATRICULE_CNSS", "NOM", "PRENOM", "CIN", "JOURS", "SALAIRE_BRUT_MAD", "SITUATION",
	}); err != nil {
		return File{}, fmt.Errorf("écriture entête CNSS: %w", err)
	}
	warnings := []Warning{}
	if compactDigits(request.Company.AffiliateCNSS) == "" {
		warnings = AppendWarnings(warnings, Warning{Field: "affiliateCnss", Message: "numéro d'affiliation CNSS de l'entreprise manquant (Paramètres société)", Action: ActionBlank})
	}
	for _, row := range request.Payroll.Rows {
		if compactDigits(row.Employee.CNSS) == "" {
			warnings = AppendWarnings(warnings, employeeWarning(row.Employee, "cnss", "numéro d'immatriculation CNSS manquant", ActionBlank))
		}
		record := []string{
			compactDigits(request.Company.AffiliateCNSS),
			request.Period,
			compactDigits(row.Employee.CNSS),
			safeSpreadsheetCell(row.Employee.LastName),
			safeSpreadsheetCell(row.Employee.FirstName),
			safeSpreadsheetCell(row.Employee.CIN),
			strconv.Itoa(payroll.CNSSDeclaredDays(row.Employee, row.TaxableGross)), // whole days, at most 26 (same as the BDS)
			formatMAD(row.TaxableGross),
			"ACTIF",
		}
		if err := writer.Write(record); err != nil {
			return File{}, fmt.Errorf("écriture ligne CNSS: %w", err)
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return File{}, fmt.Errorf("finalisation contrôle CNSS: %w", err)
	}
	return File{
		Name:          "CONTROLE_CNSS_" + request.Period + ".txt",
		MediaType:     "text/plain; charset=utf-8",
		Content:       buffer.Bytes(),
		RecordCount:   len(request.Payroll.Rows),
		TotalCentimes: request.Payroll.GrossTotalCentimes,
		Contract:      "Fichier de rapprochement CNSS — ne remplace pas le préétabli Damancom",
		Warnings:      warnings,
	}, nil
}

// account emits the Moroccan IBAN (MA + check digits + RIB) for a valid RIB,
// otherwise the bare RIB as a proprietary identifier.
func account(rib string) isoAccount {
	if ValidRIB(rib) {
		if iban, err := MoroccanIBAN(rib); err == nil {
			return isoAccount{ID: isoAccountID{IBAN: iban}}
		}
	}
	return isoAccount{ID: isoAccountID{Other: &isoGenericID{ID: compactDigits(rib)}}}
}

func bankAgent(rib string) isoAgent {
	digits := compactDigits(rib)
	code := "NOTPROVIDED"
	if len(digits) >= 3 {
		code = digits[:3]
	}
	return isoAgent{Institution: isoInstitution{Other: isoGenericID{ID: code}}}
}

func fixedText(value string, width int) string {
	ascii := asciiText(value)
	if len(ascii) > width {
		return ascii[:width]
	}
	return ascii + strings.Repeat(" ", width-len(ascii))
}

// asciiAccents / asciiLigatures are built once (strings.Replacer is safe for
// concurrent use): asciiText runs for every text field of every bank record.
var (
	asciiAccents = strings.NewReplacer(
		"À", "A", "Â", "A", "Ä", "A", "Ç", "C", "É", "E", "È", "E", "Ê", "E", "Ë", "E",
		"Î", "I", "Ï", "I", "Ô", "O", "Ö", "O", "Ù", "U", "Û", "U", "Ü", "U",
		"à", "A", "â", "A", "ä", "A", "ç", "C", "é", "E", "è", "E", "ê", "E", "ë", "E",
		"î", "I", "ï", "I", "ô", "O", "ö", "O", "ù", "U", "û", "U", "ü", "U",
	)
	asciiLigatures = strings.NewReplacer("Œ", "OE", "Æ", "AE", "ß", "SS", "Ø", "O", "Ł", "L", "Đ", "D")
)

func asciiText(value string) string {
	value = strings.ToUpper(asciiAccents.Replace(strings.TrimSpace(value)))
	value = asciiLigatures.Replace(value)
	var builder strings.Builder
	for _, character := range value {
		if character >= 32 && character <= 126 && !unicode.IsControl(character) {
			builder.WriteRune(character)
			continue
		}
		// Latin letters with diacritics keep their base letter (Ñ→N, Ğ→G).
		base := []rune(norm.NFD.String(string(character)))
		if len(base) > 0 && base[0] >= 'A' && base[0] <= 'Z' {
			builder.WriteRune(base[0])
			continue
		}
		builder.WriteByte(' ')
	}
	return builder.String()
}

// simtBeneficiaryName is the beneficiary name of a SIMT500 detail line. Banks need
// it in Latin characters: a name that transliterates to nothing is refused.
func simtBeneficiaryName(employee payroll.Employee) (string, error) {
	name := employee.FirstName + " " + employee.LastName
	if strings.TrimSpace(asciiText(name)) == "" {
		return "", fmt.Errorf("nom du bénéficiaire %s non représentable en caractères latins : saisissez le nom en lettres latines pour le virement", employee.ID)
	}
	return name, nil
}

// completeRIB is the 24-digit RIB, or "" when it is missing or incomplete (a
// partial RIB is never written into a transfer list).
func completeRIB(rib string) string {
	if digits := compactDigits(rib); len(digits) == 24 {
		return digits
	}
	return ""
}

func leftPadDigits(value string, width int) string {
	digits := compactDigits(value)
	if len(digits) > width {
		return digits[len(digits)-width:]
	}
	return strings.Repeat("0", width-len(digits)) + digits
}

func compactDigits(value string) string {
	var builder strings.Builder
	for _, character := range value {
		if character >= '0' && character <= '9' {
			builder.WriteRune(character)
		}
	}
	return builder.String()
}

func formatMAD(centimes int64) string {
	return fmt.Sprintf("%d.%02d", centimes/100, centimes%100)
}

func safeSpreadsheetCell(value string) string {
	trimmed := strings.TrimLeft(value, " \t\r\n")
	if trimmed == "" {
		return value
	}
	if strings.ContainsRune("=+-@", rune(trimmed[0])) {
		return "'" + value
	}
	return value
}
