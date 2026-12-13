// Package sagecheck reads a Sage 100 Comptabilité i7 payroll OD file the way the
// « format paramétrable » import does (délimité « ; », one écriture line per
// record, no quoting, ANSI) and reports every rule it breaks. It deliberately
// does not import the exporter: it checks the file, not the code that wrote it.
package sagecheck

import (
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Fields of a line, in the order of the format paramétrable.
const (
	FieldJournal = iota
	FieldDate
	FieldPiece
	FieldAccount
	FieldTiers
	FieldSection
	FieldLabel
	FieldSens
	FieldAmount
	FieldDebit
	FieldCredit
	FieldCount
)

// LabelMax is the length of the Sage « Libellé écriture » field.
const LabelMax = 35

// Options describe what the import expects.
type Options struct {
	Period       string          // AAAA-MM: every date must fall in it
	Journal      string          // expected journal code
	Accounts     map[string]bool // chart of accounts (account numbers as they must appear)
	Sections     map[string]bool // analytic sections; nil = not checked
	DecimalComma bool            // amounts use « , »
	HasHeader    bool            // first line is a header to skip
}

// Totals are debit/credit sums in centimes.
type Totals struct {
	Debit  int64 `json:"debit"`
	Credit int64 `json:"credit"`
}

// Line is one parsed record.
type Line struct {
	Number                               int
	Journal, Date, Piece, Account, Tiers string
	Section, Label, Sens                 string
	Amount, Debit, Credit                int64
}

// Report is the outcome of Check.
type Report struct {
	Lines     []Line            `json:"-"`
	Accounts  map[string]Totals `json:"accounts"`
	Sections  map[string]Totals `json:"sections"`
	Pieces    map[string]Totals `json:"pieces"`
	Total     Totals            `json:"total"`
	Errors    []string          `json:"errors"`
	Encoding  string            `json:"encoding"`
	LineCount int               `json:"lineCount"`
}

// OK reports whether the file passed every check.
func (report Report) OK() bool { return len(report.Errors) == 0 }

// Windows-1252 leaves these five bytes undefined: Sage would import garbage.
var undefinedCP1252 = map[byte]bool{0x81: true, 0x8D: true, 0x8F: true, 0x90: true, 0x9D: true}

// Check parses content and validates it against options.
func Check(content []byte, options Options) Report {
	report := Report{Accounts: map[string]Totals{}, Sections: map[string]Totals{}, Pieces: map[string]Totals{}, Encoding: "windows-1252"}
	fail := func(format string, args ...any) { report.Errors = append(report.Errors, fmt.Sprintf(format, args...)) }

	if bytes.HasPrefix(content, []byte{0xEF, 0xBB, 0xBF}) {
		fail("BOM UTF-8 présent : le fichier n'est pas en ANSI")
	}
	high := false
	for i, b := range content {
		if b >= 0x80 {
			high = true
		}
		if undefinedCP1252[b] {
			fail("octet 0x%02X (position %d) non défini en Windows-1252", b, i)
		}
		if b < 0x20 && b != '\r' && b != '\n' {
			fail("caractère de contrôle 0x%02X (position %d)", b, i)
		}
	}
	// « Ã© »-style pairs: a UTF-8 lead byte followed by a continuation byte is
	// what UTF-8 accents look like when read as ANSI.
	for i := 0; i+1 < len(content); i++ {
		if (content[i] == 0xC2 || content[i] == 0xC3) && content[i+1] >= 0x80 && content[i+1] <= 0xBF {
			fail("séquence UTF-8 (position %d) : accents mal encodés pour Sage", i)
			break
		}
	}
	if high && utf8.Valid(content) {
		// Accented letters encoded in UTF-8 are valid UTF-8; in ANSI they never are.
		fail("le fichier est encodé en UTF-8, pas en Windows-1252 (ANSI)")
		report.Encoding = "utf-8"
	}
	if bytes.IndexByte(content, '"') >= 0 {
		fail("guillemet présent : le format paramétrable ne retire pas les guillemets")
	}
	if len(content) == 0 || !bytes.HasSuffix(content, []byte("\r\n")) {
		fail("le fichier doit se terminer par CRLF")
	}
	body := strings.TrimSuffix(string(content), "\r\n")
	if strings.Contains(strings.ReplaceAll(body, "\r\n", ""), "\n") {
		fail("fin de ligne LF seule : Sage attend CRLF")
	}
	rawLines := strings.Split(body, "\r\n")
	if options.HasHeader && len(rawLines) > 0 {
		rawLines = rawLines[1:]
	}
	period, periodErr := time.Parse("2006-01", options.Period)
	if periodErr != nil {
		fail("période de contrôle invalide: %q", options.Period)
	}
	for index, raw := range rawLines {
		n := index + 1
		if options.HasHeader {
			n++
		}
		fields := strings.Split(raw, ";")
		if len(fields) != FieldCount {
			fail("ligne %d: %d champs au lieu de %d", n, len(fields), FieldCount)
			continue
		}
		line := Line{Number: n, Journal: fields[FieldJournal], Date: fields[FieldDate], Piece: fields[FieldPiece],
			Account: fields[FieldAccount], Tiers: fields[FieldTiers], Section: fields[FieldSection],
			Label: fields[FieldLabel], Sens: fields[FieldSens]}
		if line.Journal != options.Journal {
			fail("ligne %d: journal %q au lieu de %q", n, line.Journal, options.Journal)
		}
		date, err := time.Parse("020106", line.Date)
		if err != nil || len(line.Date) != 6 {
			fail("ligne %d: date %q au format JJMMAA invalide", n, line.Date)
		} else if periodErr == nil && (date.Year() != period.Year() || date.Month() != period.Month()) {
			fail("ligne %d: date %s hors de la période %s", n, line.Date, options.Period)
		}
		if line.Piece == "" || len(line.Piece) > 13 {
			fail("ligne %d: n° de pièce %q vide ou de plus de 13 caractères", n, line.Piece)
		}
		if !options.Accounts[line.Account] {
			fail("ligne %d: compte %q absent du plan comptable", n, line.Account)
		}
		if options.Sections != nil && line.Section != "" && !options.Sections[line.Section] {
			fail("ligne %d: section analytique %q inconnue", n, line.Section)
		}
		// One byte per character in Windows-1252.
		if len(line.Label) > LabelMax {
			fail("ligne %d: libellé de %d caractères (> %d)", n, len(line.Label), LabelMax)
		}
		if strings.TrimSpace(line.Label) == "" {
			fail("ligne %d: libellé vide", n)
		}
		parse := func(name, value string, required bool) int64 {
			if value == "" && !required {
				return 0
			}
			cents, err := parseAmount(value, options.DecimalComma)
			if err != nil {
				fail("ligne %d: %s %q: %v", n, name, value, err)
			}
			return cents
		}
		line.Amount = parse("montant", fields[FieldAmount], true)
		line.Debit = parse("débit", fields[FieldDebit], false)
		line.Credit = parse("crédit", fields[FieldCredit], false)
		switch {
		case line.Sens == "D" && (line.Debit != line.Amount || fields[FieldCredit] != ""):
			fail("ligne %d: sens D incohérent avec débit/crédit", n)
		case line.Sens == "C" && (line.Credit != line.Amount || fields[FieldDebit] != ""):
			fail("ligne %d: sens C incohérent avec débit/crédit", n)
		case line.Sens != "D" && line.Sens != "C":
			fail("ligne %d: sens %q (D ou C attendu)", n, line.Sens)
		}
		if line.Amount <= 0 {
			fail("ligne %d: montant nul ou négatif", n)
		}
		add := func(m map[string]Totals, key string) {
			t := m[key]
			t.Debit += line.Debit
			t.Credit += line.Credit
			m[key] = t
		}
		add(report.Accounts, line.Account)
		add(report.Sections, line.Section)
		add(report.Pieces, line.Piece)
		report.Total.Debit += line.Debit
		report.Total.Credit += line.Credit
		report.Lines = append(report.Lines, line)
	}
	report.LineCount = len(report.Lines)
	if report.LineCount == 0 {
		fail("aucune écriture")
	}
	for _, kind := range []struct {
		name string
		m    map[string]Totals
	}{{"pièce", report.Pieces}, {"section", report.Sections}} {
		keys := make([]string, 0, len(kind.m))
		for key := range kind.m {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if t := kind.m[key]; t.Debit != t.Credit {
				fail("%s %q déséquilibrée: débit %d, crédit %d (centimes)", kind.name, key, t.Debit, t.Credit)
			}
		}
	}
	if report.Total.Debit != report.Total.Credit {
		fail("fichier déséquilibré: débit %d, crédit %d (centimes)", report.Total.Debit, report.Total.Credit)
	}
	return report
}

// parseAmount reads « 1234,56 » (or « 1234.56 ») into centimes: digits, one
// decimal separator, exactly two decimals, no thousands separator, no sign.
func parseAmount(value string, decimalComma bool) (int64, error) {
	sep := "."
	if decimalComma {
		sep = ","
	}
	whole, frac, ok := strings.Cut(value, sep)
	if !ok || len(frac) != 2 || whole == "" {
		return 0, fmt.Errorf("format attendu 0%s00", sep)
	}
	for _, part := range []string{whole, frac} {
		for _, c := range part {
			if c < '0' || c > '9' {
				return 0, fmt.Errorf("caractère %q non numérique", c)
			}
		}
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, err
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	return w*100 + f, nil
}
