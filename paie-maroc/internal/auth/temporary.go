package auth

import (
	"crypto/rand"
	"errors"
	"math/big"
	"strings"
	"unicode/utf8"
)

// Temporary credentials for cross-site user administration: the main
// administrator's instance generates the password, shows it once to that
// administrator and sends only its Argon2id hash to the target site. The
// account must then choose its own password at the next login.

// temporaryAlphabet avoids look-alike characters (0/O, 1/l/I) for dictation.
const temporaryAlphabet = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// GenerateTemporaryPassword returns a random 16-character password (about 93 bits).
func GenerateTemporaryPassword() (string, error) {
	var out strings.Builder
	limit := big.NewInt(int64(len(temporaryAlphabet)))
	for i := 0; i < 16; i++ {
		if i > 0 && i%4 == 0 {
			out.WriteByte('-')
		}
		n, err := rand.Int(rand.Reader, limit)
		if err != nil {
			return "", err
		}
		out.WriteByte(temporaryAlphabet[n.Int64()])
	}
	return out.String(), nil
}

// ValidHash reports whether a hash received from another instance has the
// exact self-describing Argon2id form (bounded parameters) this build verifies.
func ValidHash(encoded string) bool {
	_, _, _, err := parseHash(encoded)
	return err == nil
}

// ValidateProfile checks the non-secret part of an account (remote commands
// carry no password).
func ValidateProfile(username, displayName, role string) (string, string, error) {
	username = NormalizeUsername(username)
	displayName = strings.TrimSpace(displayName)
	if !usernamePattern.MatchString(username) {
		return "", "", errors.New("l’identifiant doit contenir 3 à 50 caractères: lettres minuscules, chiffres, point, tiret ou soulignement")
	}
	if length := utf8.RuneCountInString(displayName); length < 2 || length > 100 {
		return "", "", errors.New("le nom affiché doit contenir entre 2 et 100 caractères")
	}
	if role != RoleAdmin && role != RoleManager {
		return "", "", errors.New("rôle utilisateur invalide")
	}
	return username, displayName, nil
}
