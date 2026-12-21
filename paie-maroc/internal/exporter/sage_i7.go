package exporter

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strconv"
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
	// Suspense (compte d'attente) receives the difference of an OD that does
	// not balance, so the file is still importable; the export warns with the amount.
	Suspense SageAccount `json:"suspense"`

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
		AMO:             SageAccount{Account: "44410000"}, // AMO, paid to the CNSS (Organismes sociaux)
		CIMR:            SageAccount{Account: "44430000"}, // Caisses de retraite
		Mutuelle:        SageAccount{Account: "44480000"}, // Mutuelles
		IncomeTax:       SageAccount{Account: "44525000"}, // État, IR retenu à la source
		OtherDeductions: SageAccount{Account: "44870000"}, // Créditeurs divers (prêts, oppositions)
		Suspense:        SageAccount{Account: "47100000"}, // Compte d'attente
	}
}

// LegacyAMOAccount is the AMO default up to v0.5.29 (4445). Settings saved by
// those versions with the AMO account left blank keep it (see store).
const LegacyAMOAccount = "44450000"

func (config SageConfig) withDefaults() SageConfig {
	d := DefaultSageConfig()
	if strings.TrimSpace(config.JournalCode) == "" {
		config.JournalCode = d.JournalCode
	}
	roles := config.accountRoles(&d)
	// The CGNC defaults are 8 digits (« 617100 » + « 00 »); a blank account,
	// or one still at its default (a key absent from older settings is loaded
	// with it), is written at the chart's length: AccountLength, or with 0
	// (« tel que saisi ») the length of the accounts typed in the settings.
	defaults := map[string]bool{LegacyAMOAccount: true}
	for _, role := range roles {
		defaults[role.fallback.Account] = true
	}
	length := config.AccountLength
	if length <= 0 {
		for _, role := range roles {
			typed := strings.TrimSpace(role.value.Account)
			if typed == "" || defaults[typed] {
				continue
			}
			if length == 0 {
				length = len(typed)
			} else if length != len(typed) {
				length = -1 // mixed lengths: keep the defaults as they are
			}
		}
	}
	for _, role := range roles {
		value := strings.TrimSpace(role.value.Account)
		if value == "" {
			value = role.fallback.Account
		}
		if defaults[value] {
			value = fitDefaultAccount(value, length)
		}
		role.value.Account = value
	}
	return config
}

type sageRole struct {
	value    *SageAccount
	fallback SageAccount
}

// accountRoles pairs each account of config with its default in d.
func (config *SageConfig) accountRoles(d *SageConfig) []sageRole {
	return []sageRole{
		{&config.Gross, d.Gross}, {&config.EmployerSocial, d.EmployerSocial}, {&config.NetPay, d.NetPay},
		{&config.Advances, d.Advances}, {&config.CNSS, d.CNSS}, {&config.AMO, d.AMO}, {&config.CIMR, d.CIMR},
		{&config.Mutuelle, d.Mutuelle}, {&config.IncomeTax, d.IncomeTax}, {&config.OtherDeductions, d.OtherDeductions},
		{&config.Suspense, d.Suspense},
	}
}

// fitDefaultAccount shortens an 8-digit CGNC default to length when only
// zeros are dropped (47100000 → 471000 for 6); longer lengths are padded by
// account().
func fitDefaultAccount(value string, length int) string {
	if length <= 0 || length >= len(value) || strings.Trim(value[length:], "0") != "" {
		return value
	}
	return value[:length]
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
	d := config.withDefaults() // the defaults at the chart's length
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
		// owed: negative nets (the employee owes the company), posted as a
		// debit on the advances account (3431) instead of the net account.
		owed int64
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
		if row.NetPay < 0 {
			agg.owed -= row.NetPay
		} else {
			agg.netPay += row.NetPay
		}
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
	var siteDebit, siteCredit int64
	lines := 0
	writeLine := func(target SageAccount, tiers, site, label string, debit, credit int64) error {
		// A negative amount is posted on the other side (never a negative or
		// empty Montant, which Sage rejects).
		if debit < 0 {
			debit, credit = 0, credit-debit
		}
		if credit < 0 {
			debit, credit = debit-credit, 0
		}
		if debit > 0 && credit > 0 {
			if debit >= credit {
				debit, credit = debit-credit, 0
			} else {
				debit, credit = 0, credit-debit
			}
		}
		if debit == 0 && credit == 0 {
			return nil
		}
		siteDebit += debit
		siteCredit += credit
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
		siteDebit, siteCredit = 0, 0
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
		if !config.NetPerEmployee {
			if err := writeLine(config.Advances, "", site, fmt.Sprintf("Dû salariés %s %s", monthLabel, site), t.owed, 0); err != nil {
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
				if n.net < 0 {
					// The employee owes the company: debit of the advances account.
					if err := writeLine(config.Advances, n.id, site, "Dû "+monthLabel+" "+name, -n.net, 0); err != nil {
						return File{}, err
					}
					continue
				}
				if err := writeLine(config.NetPay, n.id, site, "Net "+monthLabel+" "+name, 0, n.net); err != nil {
					return File{}, err
				}
			}
		}
		// Every section must balance for Sage: a difference goes to the
		// compte d'attente, with a warning giving the amount.
		if gap := siteDebit - siteCredit; gap != 0 {
			debit, credit := int64(0), gap
			if gap < 0 {
				debit, credit = -gap, 0
			}
			warnings = AppendWarnings(warnings, Warning{
				Field: "compte d'attente",
				Message: fmt.Sprintf("OD déséquilibrée de %s MAD pour %s (débit %s, crédit %s)",
					frenchMAD(abs64(gap)), site, frenchMAD(siteDebit), frenchMAD(siteCredit)),
				Action: "écart passé au compte d'attente " + config.account(config.Suspense.Account),
			})
			if err := writeLine(config.Suspense, "", site, fmt.Sprintf("Écart paie %s %s", monthLabel, site), debit, credit); err != nil {
				return File{}, err
			}
		}
	}

	writer.Flush()
	if err := writer.Error(); err != nil {
		return File{}, fmt.Errorf("finalisation Sage 100: %w", err)
	}
	// Every montant à zéro: the file is still valid for the Sage import (no
	// écriture, only the header when it is enabled) and the warning says why
	// it is empty, so the click never ends in silence.
	if lines == 0 {
		warnings = AppendWarnings(warnings, Warning{
			Field:   "montants",
			Message: "aucun montant pour cette période (salaires nuls, jours travaillés à 0, ou période non calculée)",
			Action:  "fichier sans écriture",
		})
	}
	if totalDebit != totalCredit {
		// Unreachable: each section is balanced above.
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

func abs64(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}

// frenchMAD writes centimes as « 1 234,56 » for the warnings.
func frenchMAD(centimes int64) string {
	sign := ""
	if centimes < 0 {
		sign, centimes = "-", -centimes
	}
	units := strconv.FormatInt(centimes/100, 10)
	for i := len(units) - 3; i > 0; i -= 3 {
		units = units[:i] + " " + units[i:]
	}
	return fmt.Sprintf("%s%s,%02d", sign, units, centimes%100)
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
