// Package deviceid derives the stable, readable identifier of this machine
// used to authorise it in a sync group (no invitation token to copy).
//
// The operating system's machine id (Windows MachineGuid, macOS
// IOPlatformUUID, Linux /etc/machine-id) never leaves the poste: it is
// hashed with an application salt, so the published id cannot be linked to
// the machine by other software. It survives a reinstall of the app. When
// the OS gives none, a random id is kept in the data folder.
package deviceid

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// salt makes the id specific to this application.
const salt = "RadexPaieRH-device-id-v1"

// alphabet is Crockford's base32 (no I, L, O, U).
const alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// dataChars is the number of hash characters (55 bits), plus one check.
const dataChars = 11

// Length is the number of characters of an id (without separators).
const Length = dataChars + 1

// machineID is the OS machine id (per platform; tests replace it).
var machineID = osMachineID

// Derive returns the id of a raw machine id (salted hash, check character).
func Derive(raw string) string {
	mac := hmac.New(sha256.New, []byte(salt))
	mac.Write([]byte(strings.ToLower(strings.TrimSpace(raw))))
	sum := mac.Sum(nil)
	var out strings.Builder
	var acc uint64
	bits := 0
	for _, b := range sum {
		acc = acc<<8 | uint64(b)
		bits += 8
		for bits >= 5 && out.Len() < dataChars {
			bits -= 5
			out.WriteByte(alphabet[(acc>>bits)&31])
		}
		if out.Len() == dataChars {
			break
		}
	}
	data := out.String()
	return data + string(alphabet[check(data)])
}

// check is a Luhn mod 32 check character: catches any single wrong
// character and any swap of two neighbours.
func check(data string) int {
	sum := 0
	factor := 2
	for i := len(data) - 1; i >= 0; i-- {
		value := strings.IndexByte(alphabet, data[i])
		addend := factor * value
		addend = addend/32 + addend%32
		sum += addend
		if factor == 2 {
			factor = 1
		} else {
			factor = 2
		}
	}
	return (32 - sum%32) % 32
}

// Format shows an id in groups of 4 (XXXX-XXXX-XXXX).
func Format(id string) string {
	var parts []string
	for len(id) > 4 {
		parts = append(parts, id[:4])
		id = id[4:]
	}
	return strings.Join(append(parts, id), "-")
}

var errInvalid = errors.New("identifiant de poste invalide : 12 caractères (chiffres et lettres), vérifiez la saisie")

// Parse normalises a typed id (spaces, dashes, lower case, I/L read as 1 and
// O as 0) and checks its check character.
func Parse(text string) (string, error) {
	var out strings.Builder
	for _, r := range strings.ToUpper(text) {
		switch {
		case r == ' ' || r == '-' || r == '.' || r == '\t':
			continue
		case r == 'I' || r == 'L':
			r = '1'
		case r == 'O':
			r = '0'
		}
		if !strings.ContainsRune(alphabet, r) {
			return "", errInvalid
		}
		out.WriteRune(r)
	}
	id := out.String()
	if len(id) != Length || alphabet[check(id[:dataChars])] != id[dataChars] {
		return "", errInvalid
	}
	return id, nil
}

// Current returns this machine's id. dataDir keeps a random fallback when
// the OS gives no machine id.
func Current(dataDir string) (string, error) {
	if raw, err := machineID(); err == nil && strings.TrimSpace(raw) != "" {
		return Derive(raw), nil
	}
	path := filepath.Join(dataDir, "device-id")
	if raw, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(raw)) != "" {
		return Derive(string(raw)), nil
	}
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	raw := strings.ToLower(strings.TrimRight(strings.NewReplacer().Replace(string(hexOf(random))), "\n"))
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		return "", err
	}
	return Derive(raw), nil
}

func hexOf(data []byte) []byte {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, len(data)*2)
	for _, b := range data {
		out = append(out, digits[b>>4], digits[b&15])
	}
	return out
}
