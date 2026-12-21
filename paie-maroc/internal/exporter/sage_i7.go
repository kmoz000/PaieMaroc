package exporter

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/unicode/norm"
)

const FormatSage100 Format = "sage100"

// sageLabelMax is the length of EC_Intitule (libellé écriture) in Sage 100 Comptabilité.
const sageLabelMax = 35

// SageAccount is one general account (and optional tiers) of the payroll OD.
type SageAccount struct {
	Account string `json:"account"`
	Tiers   string `json:"tiers"`
}

// SageConfig maps the payroll OD (CGNC Maroc) onto the Sage 100 i7 chart of accounts.
// Every zero value falls back to DefaultSageConfig.
type SageConfig struct {
	JournalCode     string      `json:"journalCode"`
	AccountLength   int         `json:"accountLength"` // pad accounts with trailing zeros (Sage "longueur des comptes"); 0 = as typed
	DecimalComma    bool        `json:"decimalComma"`
	IncludeHeader   bool        `json:"includeHeader"`
	UTF8            bool        `json:"utf8"` // default ANSI (Windows-1252), recommended by Sage for imports
	NetPerEmployee  bool        `json:"netPerEmployee"`
	Gross           SageAccount `json:"gross"`
	EmployerSocial  SageAccount `json:"employerSocial"`
	NetPay          SageAccount `json:"netPay"`
	Advances        SageAccount `json:"advances"`
	CNSS            SageAccount `json:"cnss"`
	AMO             SageAccount `json:"amo"`
	CIMR            SageAccount `json:"cimr"`
	Mutuelle        SageAccount `json:"mutuelle"`
	IncomeTax       SageAccount `json:"incomeTax"`
	OtherDeductions SageAccount `json:"otherDeductions"`

	// SectionByCostCenter uses the employee's centre de coût as the analytic
	// section (the site when the employee has none).
	SectionByCostCenter bool `json:"sectionByCostCenter"`
}

// DefaultSageConfig returns the CGNC accounts used by Moroccan payroll ODs.
func DefaultSageConfig() SageConfig {
	return SageConfig{
		JournalCode:     "OD",
		AccountLength:   8, // Sage 100 Maroc default « longueur des comptes »; the defaults are already 8 digits (CGNC + 00)
		DecimalComma:    true,
		Gross:           SageAccount{Account: "61710000"}, // Rémunérations du personnel
		EmployerSocial:  SageAccount{Account: "61740000"}, // Charges sociales
		NetPay:          SageAccount{Account: "44320000"}, // Rémunérations dues au personnel
		Advances:        SageAccount{Account: "34310000"}, // Avances et acomptes au personnel
		CNSS:            SageAccount{Account: "44410000"}, // CNSS (AF, TFP inclus)
		AMO:             SageAccount{Account: "44450000"}, // AMO
		CIMR:            SageAccount{Account: "44430000"}, // Caisses de retraite
		Mutuelle:        SageAccount{Account: "44480000"}, // Mutuelles
		IncomeTax:       SageAccount{Account: "44525000"}, // État, IR retenu à la source
		OtherDeductions: SageAccount{Account: "44870000"}, // Créditeurs divers (prêts, oppositions)
	}
}

func (config SageConfig) withDefaults() SageConfig {
	d := DefaultSageConfig()
	if strings.TrimSpace(config.JournalCode) == "" {
		config.JournalCode = d.JournalCode
	}
	pick := func(value *SageAccount, fallback SageAccount) {
		if strings.TrimSpace(value.Account) == "" {
			value.Account = fallback.Account
		}
	}
	pick(&config.Gross, d.Gross)
	pick(&config.EmployerSocial, d.EmployerSocial)
	pick(&config.NetPay, d.NetPay)
	pick(&config.Advances, d.Advances)
	pick(&config.CNSS, d.CNSS)
	pick(&config.AMO, d.AMO)
	pick(&config.CIMR, d.CIMR)
	pick(&config.Mutuelle, d.Mutuelle)
	pick(&config.IncomeTax, d.IncomeTax)
	pick(&config.OtherDeductions, d.OtherDeductions)
	return config
}

func (config SageConfig) account(value string) string {
	value = strings.TrimSpace(value)
	if config.AccountLength > 0 && len(value) < config.AccountLength {
		value += strings.Repeat("0", config.AccountLength-len(value))
	}
	return value
}

// PeriodEndDate returns the last day of an AAAA-MM period.
func PeriodEndDate(period string, fallback time.Time) time.Time {
	if t, err := time.Parse("2006-01", strings.TrimSpace(period)); err == nil {
		return t.AddDate(0, 1, -1)
	}
	return fallback
}

func truncateRunes(value string, limit int) string {
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	return string([]rune(value)[:limit])
}

// generateSage100 produces a balanced Moroccan CGNC OD de Paie file for the
// Sage 100 Comptabilité i7 "format paramétrable" import (délimité « ; »).
// Columns: Journal;Date(JJMMAA);Pièce;Compte;Tiers;Section;Libellé;Sens;Montant;Débit;Crédit.
// sageDefaultWarnings names the accounts left blank in the settings, which the
// export replaces by the CGNC default.
func sageDefaultWarnings(config SageConfig) []Warning {
	warnings := []Warning{}
	if strings.TrimSpace(config.JournalCode) == "" {
		warnings = append(warnings, Warning{Field: "journalCode", Message: "code journal non renseigné : « OD » utilisé", Action: ActionDefault})
	}
	d := DefaultSageConfig()
	for _, item := range []struct {
		label   string
		value   SageAccount
		account string
	}{
		{"Salaires bruts", config.Gross, d.Gross.Account},
		{"Charges patronales", config.EmployerSocial, d.EmployerSocial.Account},
		{"Net à payer", config.NetPay, d.NetPay.Account},
		{"Avances", config.Advances, d.Advances.Account},
		{"CNSS", config.CNSS, d.CNSS.Account},
		{"AMO", config.AMO, d.AMO.Account},
		{"CIMR", config.CIMR, d.CIMR.Account},
		{"Mutuelle", config.Mutuelle, d.Mutuelle.Account},
		{"IR", config.IncomeTax, d.IncomeTax.Account},
		{"Retenues diverses", config.OtherDeductions, d.OtherDeductions.Account},
	} {
		if strings.TrimSpace(item.value.Account) == "" {
			warnings = append(warnings, Warning{Field: "compte " + item.label, Message: "compte non renseigné dans Paramètres › Comptabilité Sage : compte CGNC " + item.account + " utilisé", Action: ActionDefault})
		}
	}
	return warnings
}

func generateSage100(request Request) (File, error) {
	warnings := sageDefaultWarnings(request.Sage)
	config := request.Sage.withDefaults()
	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)
	writer.Comma = ';'
	writer.UseCRLF = true

	if config.IncludeHeader {
		if err := writer.Write([]string{
			"Journal", "Date", "Piece", "Compte", "Tiers", "Section", "Libelle", "Sens", "Montant", "Debit", "Credit",
		}); err != nil {
			return File{}, fmt.Errorf("écriture entête Sage 100: %w", err)
		}
	}

	entryDate := PeriodEndDate(request.Period, request.ExecutionAt)
	dateStr := entryDate.Format("020106")
	pieceRef := "PAIE" + strings.ReplaceAll(request.Period, "-", "")
	monthLabel := entryDate.Format("01/06")
	amount := func(centimes int64) string {
		value := fmt.Sprintf("%.2f", float64(centimes)/100.0)
		if config.DecimalComma {
			value = strings.Replace(value, ".", ",", 1)
		}
		return value
	}

	type siteTotals struct {
		site                                                  string
		gross, employerSocial, netPay, advances               int64
		cnss, amo, cimr, mutuelle, incomeTax, otherDeductions int64
	}
	bySite := map[string]*siteTotals{}
	siteOrder := []string{}
	type employeeNet struct {
		id, name, site string
		net            int64
	}
	nets := []employeeNet{}
	for _, row := range request.Payroll.Rows {
		site := strings.TrimSpace(row.Employee.SiteID)
		if site == "" {
			site = "SIEGE"
		}
		if center := strings.TrimSpace(row.Employee.CostCenter); config.SectionByCostCenter && center != "" {
			site = center
		}
		agg, ok := bySite[site]
		if !ok {
			agg = &siteTotals{site: site}
			bySite[site] = agg
			siteOrder = append(siteOrder, site)
		}
		agg.gross += row.Employee.GrossCentimes
		agg.employerSocial += row.EmployerCost - row.Employee.GrossCentimes
		agg.netPay += row.NetPay
		agg.advances += row.Employee.AdvanceCentimes
		agg.cnss += row.EmployeeCNSS + row.EmployerCNSS + row.FamilyAllowance + row.TrainingTax
		agg.amo += row.EmployeeAMO + row.EmployerAMO
		agg.cimr += row.EmployeeCIMR + row.EmployerCIMR
		agg.mutuelle += row.MutuelleEmployee + row.MutuelleEmployer
		agg.incomeTax += row.IncomeTax
		agg.otherDeductions += row.OtherDeductions
		nets = append(nets, employeeNet{
			id:   row.Employee.ID,
			name: strings.TrimSpace(row.Employee.LastName + " " + row.Employee.FirstName),
			site: site, net: row.NetPay,
		})
	}

	var totalDebit, totalCredit int64
	lines := 0
	writeLine := func(target SageAccount, tiers, site, label string, debit, credit int64) error {
		if debit == 0 && credit == 0 {
			return nil
		}
		if tiers == "" {
			tiers = strings.TrimSpace(target.Tiers)
		}
		totalDebit += debit
		totalCredit += credit
		lines++
		sens, value := "D", debit
		if credit > 0 {
			sens, value = "C", credit
		}
		debitText, creditText := "", ""
		if debit > 0 {
			debitText = amount(debit)
		}
		if credit > 0 {
			creditText = amount(credit)
		}
		return writer.Write([]string{
			config.JournalCode, dateStr, pieceRef, config.account(target.Account), safeSpreadsheetCell(tiers), safeSpreadsheetCell(site),
			safeSpreadsheetCell(truncateRunes(label, sageLabelMax)), sens, amount(value), debitText, creditText,
		})
	}

	for _, site := range siteOrder {
		t := bySite[site]
		entries := []struct {
			target        SageAccount
			label         string
			debit, credit int64
		}{
			{config.Gross, "Salaires bruts", t.gross, 0},
			{config.EmployerSocial, "Charges patronales", t.employerSocial, 0},
			{config.Advances, "Avances récupérées", 0, t.advances},
			{config.CNSS, "CNSS AF TFP", 0, t.cnss},
			{config.AMO, "AMO", 0, t.amo},
			{config.CIMR, "CIMR", 0, t.cimr},
			{config.Mutuelle, "Mutuelle", 0, t.mutuelle},
			{config.IncomeTax, "IR retenu à la source", 0, t.incomeTax},
			{config.OtherDeductions, "Retenues diverses", 0, t.otherDeductions},
		}
		if !config.NetPerEmployee {
			entries = append(entries, struct {
				target        SageAccount
				label         string
				debit, credit int64
			}{config.NetPay, "Net à payer", 0, t.netPay})
		}
		for _, line := range entries {
			label := fmt.Sprintf("%s %s %s", line.label, monthLabel, site)
			if err := writeLine(line.target, "", site, label, line.debit, line.credit); err != nil {
				return File{}, err
			}
		}
		if config.NetPerEmployee {
			for _, n := range nets {
				if n.site != site {
					continue
				}
				name := n.name
				if !config.UTF8 && strings.TrimSpace(string(toWindows1252([]byte(name)))) == "" {
					name = n.id // e.g. a name written only in Arabic script
				}
				if err := writeLine(config.NetPay, n.id, site, "Net "+monthLabel+" "+name, 0, n.net); err != nil {
					return File{}, err
				}
			}
		}
	}

	writer.Flush()
	if err := writer.Error(); err != nil {
		return File{}, fmt.Errorf("finalisation Sage 100: %w", err)
	}
	// A batch with rows but no written line (every montant à zéro) must fail
	// loudly rather than return an empty file: that silent empty export is what
	// "doesn't respond with anything" looks like to the user.
	if lines == 0 {
		return File{}, fmt.Errorf("aucune écriture Sage générée pour %s : tous les montants sont à zéro (salaires nuls, jours travaillés à 0, ou période non calculée). Vérifiez les salaires et le pointage avant d'exporter", request.Period)
	}
	if totalDebit != totalCredit {
		return File{}, fmt.Errorf("écriture Sage 100 déséquilibrée: débit=%d crédit=%d", totalDebit, totalCredit)
	}

	content := buf.Bytes()
	mediaType := "text/plain; charset=utf-8"
	if !config.UTF8 {
		content = toWindows1252(content)
		mediaType = "text/plain; charset=windows-1252"
	}

	return File{
		Name:          fmt.Sprintf("SAGE100_I7_PAIE_%s.txt", strings.ReplaceAll(request.Period, "-", "")),
		MediaType:     mediaType,
		Content:       content,
		RecordCount:   lines,
		TotalCentimes: totalDebit,
		Contract:      "Sage 100 Comptabilité i7 — OD Paie CGNC Maroc, format paramétrable « ; » (JJMMAA)",
		Warnings:      warnings,
	}, nil
}

func formatAmountMAD(centimes int64) string {
	return fmt.Sprintf("%.2f", float64(centimes)/100.0)
}

// toWindows1252 encodes UTF-8 text for Sage's ANSI import. A character outside
// Windows-1252 falls back to its base letter (ğ→g, ș→s); one with no Latin base
// (Arabic script, ł…) is dropped instead of aborting the whole OD.
func toWindows1252(content []byte) []byte {
	out := make([]byte, 0, len(content))
	for _, r := range string(content) {
		if b, ok := charmap.Windows1252.EncodeRune(r); ok {
			out = append(out, b)
			continue
		}
		for _, base := range norm.NFD.String(string(r)) {
			if b, ok := charmap.Windows1252.EncodeRune(base); ok {
				out = append(out, b)
			}
		}
	}
	return out
}
