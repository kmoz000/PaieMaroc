package relaysync

import (
	"crypto/hmac"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
)

const (
	tokenPrefix   = "paie1."
	tokenPrefixV2 = "paie2."
)

// JoinToken is the decoded join token shown once to the admin.
type JoinToken struct {
	RelayURL    string `json:"u"`
	Room        string `json:"r"`
	TokenID     string `json:"t"`
	RelaySecret string `json:"s"`
	MACSecret   string `json:"m"`
	// Kind is the installation kind of a v2 token (clone or branch); v2
	// tokens start with "paie2.".
	Kind string `json:"k,omitempty"`
}

// V2 reports whether the token is for a v2 room.
func (token JoinToken) V2() bool { return token.Kind != "" }

// TokenGrant is sealed with the content key and stored by the relay.
type TokenGrant struct {
	MACSecret string `json:"m"`
	Role      string `json:"role"`
	Sites     string `json:"sites"`
	// Kind is the v2 installation kind, sealed so the relay cannot change it.
	Kind string `json:"kind,omitempty"`
}

// NewJoinToken creates the secrets of a token.
func NewJoinToken(relayURL, room string) JoinToken {
	return JoinToken{
		RelayURL:    relayURL,
		Room:        room,
		TokenID:     B64(randomBytes(16)),
		RelaySecret: B64(randomBytes(32)),
		MACSecret:   B64(randomBytes(32)),
	}
}

// String encodes the token for display.
func (token JoinToken) String() string {
	raw, _ := json.Marshal(token)
	if token.V2() {
		return tokenPrefixV2 + B64(raw)
	}
	return tokenPrefix + B64(raw)
}

// ParseJoinToken decodes a pasted token.
func ParseJoinToken(text string) (JoinToken, error) {
	text = strings.Join(strings.Fields(text), "")
	invalid := errors.New("jeton d'invitation invalide")
	prefix := tokenPrefix
	if strings.HasPrefix(text, tokenPrefixV2) {
		prefix = tokenPrefixV2
	}
	if !strings.HasPrefix(text, prefix) || len(text) > 2048 {
		return JoinToken{}, invalid
	}
	raw, err := UnB64(strings.TrimPrefix(text, prefix))
	if err != nil {
		return JoinToken{}, invalid
	}
	var token JoinToken
	if err := json.Unmarshal(raw, &token); err != nil {
		return JoinToken{}, invalid
	}
	relaySecret, err1 := UnB64(token.RelaySecret)
	macSecret, err2 := UnB64(token.MACSecret)
	tokenID, err3 := UnB64(token.TokenID)
	if err1 != nil || err2 != nil || err3 != nil || len(relaySecret) != 32 || len(macSecret) != 32 || len(tokenID) != 16 ||
		len(token.Room) != 32 {
		return JoinToken{}, invalid
	}
	if parsed, err := url.Parse(token.RelayURL); err != nil || parsed.Host == "" {
		return JoinToken{}, invalid
	}
	if (prefix == tokenPrefixV2) != (token.Kind == InstallClone || token.Kind == InstallBranch) || (prefix == tokenPrefix && token.Kind != "") {
		return JoinToken{}, invalid
	}
	return token, nil
}

// SecretHash is what the relay stores for the relay half of the token.
func (token JoinToken) SecretHash() string {
	secret, _ := UnB64(token.RelaySecret)
	return HexSHA256(secret)
}

// SealGrant encrypts the client half of a token with the content key.
func SealGrant(key []byte, room, tokenID string, grant TokenGrant) (string, error) {
	raw, err := json.Marshal(grant)
	if err != nil {
		return "", err
	}
	sealed, err := Seal(key, raw, tokenAAD(room, tokenID))
	if err != nil {
		return "", err
	}
	return B64(sealed), nil
}

// OpenGrant decrypts a sealed token grant.
func OpenGrant(key []byte, room, tokenID, sealed string) (TokenGrant, error) {
	raw, err := UnB64(sealed)
	if err != nil {
		return TokenGrant{}, err
	}
	plain, err := Open(key, raw, tokenAAD(room, tokenID))
	if err != nil {
		return TokenGrant{}, errors.New("relaysync: invitation illisible")
	}
	var grant TokenGrant
	err = json.Unmarshal(plain, &grant)
	return grant, err
}

// CheckJoinMAC verifies the joiner's proof of the client half of the token.
func CheckJoinMAC(macSecretB64, room, tokenID, kid, keysHash, joinMAC string) bool {
	secret, err := UnB64(macSecretB64)
	if err != nil {
		return false
	}
	got, err := UnB64(joinMAC)
	if err != nil {
		return false
	}
	return hmac.Equal(got, JoinMAC(secret, room, tokenID, kid, keysHash))
}
