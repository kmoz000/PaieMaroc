package hrdocs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// TemplateHash fingerprints the content of a template (every field, in its
// JSON form): two postes holding the same template get the same hash.
func TemplateHash(template Template) string {
	raw, _ := json.Marshal(template)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
