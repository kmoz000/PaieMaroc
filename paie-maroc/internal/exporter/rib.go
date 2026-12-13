package exporter

import (
	"fmt"
	"math/big"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/mavalid"
)

// RIBKey returns the 2-digit key of a Moroccan RIB from its first 22 digits
// (code banque 3 + code ville 3 + numéro de compte 16): 97 - (n × 100 mod 97).
// The rule lives in internal/mavalid.
func RIBKey(first22 string) (string, error) {
	return mavalid.RIBKey(first22)
}

// ValidRIB reports whether a 24-digit Moroccan RIB has a correct key.
func ValidRIB(rib string) bool {
	digits := compactDigits(rib)
	if len(digits) != 24 {
		return false
	}
	_, err := mavalid.RIB(digits)
	return err == nil
}

// MoroccanIBAN converts a 24-digit RIB to its 28-character IBAN (MAkk + RIB).
func MoroccanIBAN(rib string) (string, error) {
	digits := compactDigits(rib)
	if len(digits) != 24 {
		return "", fmt.Errorf("RIB: 24 chiffres attendus")
	}
	// ISO 13616: move "MA00" to the end, letters as numbers (M=22, A=10).
	n, _ := new(big.Int).SetString(digits+"221000", 10)
	check := 98 - new(big.Int).Mod(n, big.NewInt(97)).Int64()
	return fmt.Sprintf("MA%02d%s", check, digits), nil
}
