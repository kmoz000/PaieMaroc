// Package mavalid normalises and validates Moroccan identifiers and payroll
// inputs (ICE, IF, RC, taxe professionnelle, CNSS, CIN, RIB, téléphone…).
//
// It is the Go side of the moroccan-data-formats skill
// (.claude/skills/moroccan-data-formats/SKILL.md); frontend/src/ma-validation.ts
// is the TypeScript mirror and both run the vectors in testdata/vectors.json.
//
// Every validator takes the raw input, returns the normalised value and a
// French error. An empty input is valid and returns "": callers decide which
// fields are mandatory. The package is a leaf: it imports nothing from the app.
package mavalid

import (
	"errors"
	"fmt"
	"math/big"
	"net/mail"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Lengths and limits shared with the UI (maxLength attributes).
const (
	ICELength           = 15
	IFMaxLength         = 10
	TaxeProMaxLength    = 10
	RCMaxLength         = 40
	CNSSAffiliateLength = 7
	CNSSNumberLength    = 9
	RIBLength           = 24
	PostalCodeLength    = 5
	EmailMaxLength      = 254
	CIMRMaxLength       = 20
	MutuelleMaxLength   = 30
	NameMaxLength       = 80
	AddressMaxLength    = 200
	// MinWorkingAge is the minimum hiring age (Code du travail, art. 143).
	MinWorkingAge = 15
)

// Error messages reused by callers and asserted by tests (keep in sync with
// ma-validation.ts).
const (
	MsgICELength      = "L'ICE comporte exactement 15 chiffres."
	MsgICEKey         = "La clé de l'ICE (2 derniers chiffres) est incorrecte : vérifiez le numéro sur l'attestation ICE."
	MsgIF             = "L'identifiant fiscal (IF) ne contient que des chiffres (10 au maximum)."
	MsgRC             = "Le n° de RC contient des chiffres, éventuellement avec le tribunal (lettres, chiffres, espaces, . / -, 40 caractères maximum)."
	MsgTaxePro        = "Le n° de taxe professionnelle (patente) ne contient que des chiffres (10 au maximum)."
	MsgCNSSAffiliate  = "Le n° d'affiliation CNSS comporte exactement 7 chiffres."
	MsgCNSSLength     = "Le numéro CNSS doit contenir exactement 9 chiffres, ou rester vide pour un nouvel entrant."
	MsgCNSSKey        = "La clé du numéro CNSS est invalide (dernier chiffre) : vérifiez le numéro sur la carte d'immatriculation."
	MsgCIN            = "Le CIN doit contenir 1 à 2 lettres puis 3 à 8 chiffres."
	MsgRIBLength      = "Le RIB marocain doit contenir exactement 24 chiffres."
	MsgRIBKey         = "La clé du RIB (2 derniers chiffres) est incorrecte : le virement serait rejeté par la banque."
	MsgPhone          = "Téléphone invalide : 10 chiffres commençant par 05, 06, 07 ou 08 (ou +212…, ou +indicatif étranger)."
	MsgEmail          = "Adresse e-mail invalide."
	MsgPostalCode     = "Le code postal comporte 5 chiffres."
	MsgCIMR           = "Le n° CIMR ne contient que des lettres et des chiffres (20 au maximum)."
	MsgMutuelle       = "Le n° de mutuelle ne contient que des lettres, chiffres, tirets ou barres (30 au maximum)."
	MsgControlChars   = "Caractères de contrôle interdits."
	MsgPassport       = "Le n° de passeport contient 5 à 20 lettres ou chiffres, dont au moins un chiffre."
	MsgResidenceCard  = "Le n° de carte de séjour contient 4 à 20 lettres ou chiffres, dont au moins un chiffre."
	msgTooLongPattern = "%d caractères maximum."
)

var (
	allDigits  = regexp.MustCompile(`^[0-9]+$`)
	cinPattern = regexp.MustCompile(`^[A-Z]{1,2}[0-9]{3,8}$`)
	rcPattern  = regexp.MustCompile(`^[\p{L}0-9 '’./:°-]+$`)
	// Moroccan national form after normalisation: 0 + 9 digits, 5–8 first.
	phoneMA      = regexp.MustCompile(`^0[5-8][0-9]{8}$`)
	phoneForeign = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)
	cimrPattern  = regexp.MustCompile(`^[A-Z0-9]{1,20}$`)
	mutPattern   = regexp.MustCompile(`^[A-Z0-9][A-Z0-9/-]{0,29}$`)
	passportPat  = regexp.MustCompile(`^[A-Z0-9]{5,20}$`)
	residencePat = regexp.MustCompile(`^[A-Z0-9]{4,20}$`)
	anyDigit     = regexp.MustCompile(`[0-9]`)
)

// Compact removes the separators people type or paste in identifiers:
// whitespace (including non-breaking spaces), dashes and dots.
func Compact(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '-' || r == '.' || r == ' ' {
			return -1
		}
		return r
	}, value)
}

func digitsOf(value string, length int, lengthMsg string) (string, error) {
	compact := Compact(value)
	if compact == "" {
		return "", nil
	}
	if !allDigits.MatchString(compact) || len(compact) != length {
		return compact, errors.New(lengthMsg)
	}
	return compact, nil
}

// mod97 returns the number formed by digits modulo 97.
func mod97(digits string) int64 {
	n, _ := new(big.Int).SetString(digits, 10)
	return new(big.Int).Mod(n, big.NewInt(97)).Int64()
}

// ICE validates an Identifiant Commun de l'Entreprise: 15 digits (9 entreprise
// + 4 établissement + 2 clé) whose value is divisible by 97.
func ICE(value string) (string, error) {
	compact, err := digitsOf(value, ICELength, MsgICELength)
	if err != nil || compact == "" {
		return compact, err
	}
	if mod97(compact) != 0 {
		return compact, errors.New(MsgICEKey)
	}
	return compact, nil
}

// ICEKey returns the 2-digit key of an ICE from its first 13 digits.
func ICEKey(first13 string) (string, error) {
	if len(first13) != 13 || !allDigits.MatchString(first13) {
		return "", errors.New("ICE : 13 chiffres attendus")
	}
	return fmt.Sprintf("%02d", 97-mod97(first13+"00")), nil
}

func digitsUpTo(value string, maxLength int, message string) (string, error) {
	compact := Compact(value)
	if compact == "" {
		return "", nil
	}
	if !allDigits.MatchString(compact) || len(compact) > maxLength {
		return compact, errors.New(message)
	}
	return compact, nil
}

// IF validates an identifiant fiscal: digits only, at most 10.
func IF(value string) (string, error) { return digitsUpTo(value, IFMaxLength, MsgIF) }

// TaxePro validates a n° de taxe professionnelle (ex-patente): digits, at most 10.
func TaxePro(value string) (string, error) { return digitsUpTo(value, TaxeProMaxLength, MsgTaxePro) }

// RC validates a registre de commerce reference: the number, optionally with
// the tribunal ("512347", "512347 Casablanca", "RC 4521"): letters, digits,
// spaces and . / - ' ° :, at least one digit, 40 characters at most.
func RC(value string) (string, error) {
	normalized := strings.Join(strings.Fields(value), " ")
	if normalized == "" {
		return "", nil
	}
	if utf8.RuneCountInString(normalized) > RCMaxLength || !rcPattern.MatchString(normalized) ||
		strings.IndexFunc(normalized, unicode.IsDigit) < 0 {
		return normalized, errors.New(MsgRC)
	}
	return normalized, nil
}

// CheckDigit reports whether the last digit of value is the CNSS key of the
// preceding digits: weights 1, 2, 1, 2…, key = (10 − sum mod 10) mod 10.
func CheckDigit(value string) bool {
	if len(value) < 2 || !allDigits.MatchString(value) {
		return false
	}
	sum := 0
	for index := 0; index < len(value)-1; index++ {
		sum += int(value[index]-'0') * (1 + index%2)
	}
	return (10-sum%10)%10 == int(value[len(value)-1]-'0')
}

// CNSSAffiliate validates an employer affiliation number: 7 digits (the width
// of the e-BDS affiliate field). Its key is not enforced (unconfirmed).
func CNSSAffiliate(value string) (string, error) {
	return digitsOf(value, CNSSAffiliateLength, MsgCNSSAffiliate)
}

// CNSSNumber validates an employee immatriculation: 9 digits with a valid key;
// 999999999 (main-d'œuvre occasionnelle) is accepted.
func CNSSNumber(value string) (string, error) {
	compact, err := digitsOf(value, CNSSNumberLength, MsgCNSSLength)
	if err != nil || compact == "" {
		return compact, err
	}
	if compact != "999999999" && !CheckDigit(compact) {
		return compact, errors.New(MsgCNSSKey)
	}
	return compact, nil
}

// CIN validates a carte nationale (CNIE) number: 1–2 letters then 3–8 digits,
// upper-cased with spaces and dashes removed.
func CIN(value string) (string, error) {
	compact := strings.ToUpper(Compact(value))
	if compact == "" {
		return "", nil
	}
	if !cinPattern.MatchString(compact) {
		return compact, errors.New(MsgCIN)
	}
	return compact, nil
}

// Passport validates a foreign passport number. ICAO 9303 gives 9 characters
// in the machine-readable zone, but national formats vary: 5–20 letters and
// digits with at least one digit (à confirmer). Upper-cased, separators removed.
func Passport(value string) (string, error) {
	compact := strings.ToUpper(Compact(value))
	if compact == "" {
		return "", nil
	}
	if !passportPat.MatchString(compact) || !anyDigit.MatchString(compact) {
		return compact, errors.New(MsgPassport)
	}
	return compact, nil
}

// ResidenceCard validates the number of a Moroccan carte de séjour (carte
// d'immatriculation des étrangers, DGSN). The format is not published (à
// confirmer): 4–20 letters and digits with at least one digit.
func ResidenceCard(value string) (string, error) {
	compact := strings.ToUpper(Compact(value))
	if compact == "" {
		return "", nil
	}
	if !residencePat.MatchString(compact) || !anyDigit.MatchString(compact) {
		return compact, errors.New(MsgResidenceCard)
	}
	return compact, nil
}

// RIBKey returns the 2-digit key of a Moroccan RIB from its first 22 digits
// (code banque 3 + code ville 3 + numéro de compte 16): 97 − (n × 100 mod 97).
func RIBKey(first22 string) (string, error) {
	if len(first22) != 22 {
		return "", fmt.Errorf("RIB: 22 chiffres attendus, %d reçus", len(first22))
	}
	if !allDigits.MatchString(first22) {
		return "", errors.New("RIB non numérique")
	}
	return fmt.Sprintf("%02d", 97-mod97(first22+"00")), nil
}

// RIB validates a 24-digit Moroccan RIB and its key.
func RIB(value string) (string, error) {
	compact, err := digitsOf(value, RIBLength, MsgRIBLength)
	if err != nil || compact == "" {
		return compact, err
	}
	// Compare the key itself (01–97), not "whole number mod 97 = 0", which
	// would also accept 00 where the key is 97.
	if key, _ := RIBKey(compact[:22]); key != compact[22:] {
		return compact, errors.New(MsgRIBKey)
	}
	return compact, nil
}

// Phone normalises a phone number: separators removed, 00 → +, +212 0… →
// +212…; Moroccan numbers are returned in the national form 0XXXXXXXXX.
func Phone(value string) (string, error) {
	compact := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || strings.ContainsRune("-.()/ ", r) {
			return -1
		}
		return r
	}, value)
	if compact == "" {
		return "", nil
	}
	if strings.HasPrefix(compact, "00") {
		compact = "+" + compact[2:]
	}
	if strings.HasPrefix(compact, "+212") {
		national := strings.TrimPrefix(compact[4:], "0")
		compact = "0" + national
	}
	if phoneMA.MatchString(compact) || (phoneForeign.MatchString(compact) && !strings.HasPrefix(compact, "+212")) {
		return compact, nil
	}
	return compact, errors.New(MsgPhone)
}

// Email validates an e-mail address (trimmed, at most 254 characters).
func Email(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", nil
	}
	address, err := mail.ParseAddress(trimmed)
	if err != nil || address.Address != trimmed || len(trimmed) > EmailMaxLength ||
		!strings.Contains(trimmed[strings.LastIndex(trimmed, "@"):], ".") {
		return trimmed, errors.New(MsgEmail)
	}
	return trimmed, nil
}

// PostalCode validates a Moroccan code postal: 5 digits.
func PostalCode(value string) (string, error) {
	return digitsOf(value, PostalCodeLength, MsgPostalCode)
}

// CIMRNumber validates a CIMR matricule (format not published: letters and
// digits, at most 20).
func CIMRNumber(value string) (string, error) {
	compact := strings.ToUpper(Compact(value))
	if compact == "" {
		return "", nil
	}
	if !cimrPattern.MatchString(compact) {
		return compact, errors.New(MsgCIMR)
	}
	return compact, nil
}

// MutuelleNumber validates an adhérent number of a mutuelle (insurer specific:
// letters, digits, - and /, at most 30).
func MutuelleNumber(value string) (string, error) {
	normalized := strings.ToUpper(strings.Join(strings.Fields(value), ""))
	if normalized == "" {
		return "", nil
	}
	if !mutPattern.MatchString(normalized) {
		return normalized, errors.New(MsgMutuelle)
	}
	return normalized, nil
}

// Text trims value and checks its length (in characters) and the absence of
// control characters.
func Text(value string, maxLength int) (string, error) {
	trimmed := strings.TrimSpace(value)
	if strings.IndexFunc(trimmed, unicode.IsControl) >= 0 {
		return trimmed, errors.New(MsgControlChars)
	}
	if utf8.RuneCountInString(trimmed) > maxLength {
		return trimmed, fmt.Errorf(msgTooLongPattern, maxLength)
	}
	return trimmed, nil
}
